package worker

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go_temp_vault/internal/utils/validation"

	"github.com/redis/go-redis/v9"
)

const (
	// DefaultOrphanCleanInterval is the frequency at which the cleaner audits disk storage.
	DefaultOrphanCleanInterval = 5 * time.Minute

	// DefaultMinOrphanFileAge protects in-flight uploads and newly created files
	// from being considered orphaned before their metadata is saved to Redis.
	DefaultMinOrphanFileAge = 10 * time.Minute

	// defaultPipelineBatchSize limits the number of EXISTS queries grouped in a
	// single Redis Pipeline to balance network efficiency and Redis command latency.
	defaultPipelineBatchSize = 100
)

// OrphanCleaner audits the disk storage directory and removes encrypted (.enc) files
// that no longer have a corresponding metadata key in Redis. This prevents disk leaks
// caused by:
//   - Redis keys expiring while the server was down or disconnected
//   - Keyspace notifications dropped due to network partitions
//   - Partial failures where file writing succeeded but Redis SET failed
type OrphanCleaner struct {
	rdb         *redis.Client
	storagePath string
	interval    time.Duration
	minFileAge  time.Duration
	batchSize   int
}

// NewOrphanCleaner creates an OrphanCleaner instance with production-safe defaults.
func NewOrphanCleaner(rdb *redis.Client, storagePath string) *OrphanCleaner {
	return &OrphanCleaner{
		rdb:         rdb,
		storagePath: storagePath,
		interval:    DefaultOrphanCleanInterval,
		minFileAge:  DefaultMinOrphanFileAge,
		batchSize:   defaultPipelineBatchSize,
	}
}

// WithInterval overrides the periodic audit interval (useful for configuration or testing).
func (c *OrphanCleaner) WithInterval(d time.Duration) *OrphanCleaner {
	c.interval = d
	return c
}

// WithMinFileAge overrides the minimum file age safety threshold.
func (c *OrphanCleaner) WithMinFileAge(d time.Duration) *OrphanCleaner {
	c.minFileAge = d
	return c
}

// WithBatchSize overrides the Redis pipeline batch size.
func (c *OrphanCleaner) WithBatchSize(size int) *OrphanCleaner {
	if size > 0 {
		c.batchSize = size
	}
	return c
}

// Start launches the cleaner loop in a background goroutine.
// It executes an initial audit immediately, then runs periodically on every ticker interval.
// The goroutine exits cleanly when ctx is canceled.
func (c *OrphanCleaner) Start(ctx context.Context) {
	go func() {
		log.Printf("[OrphanCleaner] Active. Interval=%v, MinAge=%v, BatchSize=%d", c.interval, c.minFileAge, c.batchSize)

		// Run an initial audit on startup
		if deleted, err := c.CleanOnce(ctx); err != nil {
			log.Printf("[OrphanCleaner] Initial cleanup error: %v", err)
		} else if deleted > 0 {
			log.Printf("[OrphanCleaner] Initial cleanup removed %d orphan file(s)", deleted)
		}

		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				log.Println("[OrphanCleaner] Stopped gracefully")
				return
			case <-ticker.C:
				if deleted, err := c.CleanOnce(ctx); err != nil {
					log.Printf("[OrphanCleaner] Cleanup cycle error: %v", err)
				} else if deleted > 0 {
					log.Printf("[OrphanCleaner] Cleanup cycle removed %d orphan file(s)", deleted)
				}
			}
		}
	}()
}

// StartOrphanCleaner is a convenience helper that initializes and starts an OrphanCleaner.
func StartOrphanCleaner(ctx context.Context, rdb *redis.Client, storagePath string) *OrphanCleaner {
	cleaner := NewOrphanCleaner(rdb, storagePath)
	cleaner.Start(ctx)
	return cleaner
}

type orphanCandidate struct {
	id       string
	filePath string
}

// CleanOnce performs a single pass over storagePath.
// Returns the number of orphan files deleted and any non-fatal scan error.
func (c *OrphanCleaner) CleanOnce(ctx context.Context) (int, error) {
	entries, err := os.ReadDir(c.storagePath)
	if err != nil {
		if os.IsNotExist(err) {
			// Directory does not exist yet (no uploads yet), nothing to clean
			return 0, nil
		}
		return 0, fmt.Errorf("failed to read storage directory %q: %w", c.storagePath, err)
	}

	now := time.Now()
	var candidates []orphanCandidate

	// 1. Filter files on disk
	for _, entry := range entries {
		// Stop scanning if context was canceled during heavy listing
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}

		if entry.IsDir() {
			continue
		}

		fileName := entry.Name()
		if !strings.HasSuffix(fileName, ".enc") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			// File might have been concurrently deleted by read-and-burn, skip safely
			continue
		}

		// Protect actively uploading or newly created files
		if now.Sub(info.ModTime()) < c.minFileAge {
			continue
		}

		secretID := strings.TrimSuffix(fileName, ".enc")
		// Only touch files this service created; anything else in the dir is left alone.
		if !validation.IsValidID(secretID) {
			continue
		}

		candidates = append(candidates, orphanCandidate{
			id:       secretID,
			filePath: filepath.Join(c.storagePath, fileName),
		})
	}

	// If no older files exist, exit immediately without contacting Redis (zero overhead)
	if len(candidates) == 0 {
		return 0, nil
	}

	// 2. Query Redis in batched pipelines to minimize round-trips and CPU load
	deletedCount := 0
	for i := 0; i < len(candidates); i += c.batchSize {
		if ctx.Err() != nil {
			return deletedCount, ctx.Err()
		}

		end := i + c.batchSize
		if end > len(candidates) {
			end = len(candidates)
		}
		batch := candidates[i:end]

		pipe := c.rdb.Pipeline()
		existsCmds := make([]*redis.IntCmd, len(batch))
		for j, cand := range batch {
			existsCmds[j] = pipe.Exists(ctx, cand.id)
		}

		_, err := pipe.Exec(ctx)
		if err != nil && err != redis.Nil {
			// If Redis is unreachable or returning errors, DO NOT delete files (fail-safe)
			log.Printf("[OrphanCleaner] Redis pipeline check failed: %v", err)
			continue
		}

		for j, cmd := range existsCmds {
			existsCount, cmdErr := cmd.Result()
			if cmdErr != nil {
				continue // Skip file safely if individual command failed
			}

			// Key count 0 means secret no longer exists in Redis -> it is an orphan
			if existsCount == 0 {
				cand := batch[j]
				if removeErr := os.Remove(cand.filePath); removeErr == nil {
					deletedCount++
				} else if !os.IsNotExist(removeErr) {
					log.Printf("[OrphanCleaner] Failed to delete orphan file %s: %v", cand.filePath, removeErr)
				}
			}
		}
	}

	return deletedCount, nil
}
