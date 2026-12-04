package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"go_temp_vault/internal/model"

	"github.com/redis/go-redis/v9"
)

type RedisRepository struct {
	client      *redis.Client
	storagePath string
}

// NewRedisRepository connects to Redis and stores encrypted files under storagePath.
func NewRedisRepository(address, password string, db int, storagePath string) (*RedisRepository, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     address,
		Password: password,
		DB:       db,
	})

	// Check connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, err
	}

	return &RedisRepository{client: rdb, storagePath: storagePath}, nil
}

// filePath returns the on-disk location of the encrypted file for a secret.
func (r *RedisRepository) filePath(id string) string {
	return filepath.Join(r.storagePath, id+".enc")
}

func (r *RedisRepository) Save(ctx context.Context, data *model.SecretData, encryptedStream io.Reader, ttl time.Duration) error {
	filePath := r.filePath(data.ID)

	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return fmt.Errorf("failed to create storage directory: %w", err)
	}

	// Create the file on disk
	file, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("failed to create file on disk: %w", err)
	}

	// Stream the encrypted data directly to the disk.
	// Close errors are checked too: buffered write failures can surface on Close.
	_, err = io.Copy(file, encryptedStream)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		// Rollback: delete the corrupted/incomplete file
		_ = os.Remove(filePath)
		return fmt.Errorf("failed to stream data to disk: %w", err)
	}

	// Serialize metadata and save to Redis
	jsonData, err := json.Marshal(data)
	if err != nil {
		_ = os.Remove(filePath)
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	if err := r.client.Set(ctx, data.ID, jsonData, ttl).Err(); err != nil {
		_ = os.Remove(filePath)
		return fmt.Errorf("failed to save metadata to redis: %w", err)
	}

	return nil
}

func (r *RedisRepository) Get(ctx context.Context, id string) (*model.SecretData, io.ReadCloser, error) {
	// Fetch metadata from Redis
	val, err := r.client.Get(ctx, id).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, fmt.Errorf("failed to fetch metadata from redis: %w", err)
	}

	var data model.SecretData
	if err := json.Unmarshal([]byte(val), &data); err != nil {
		return nil, nil, fmt.Errorf("failed to unmarshal metadata: %w", err)
	}

	// Burn-after-read: claim the secret before opening the file.
	// DEL is atomic in Redis, so when several requests race, exactly one of them
	// sees "1 key removed" and wins. Every other request gets ErrNotFound and never
	// opens the file. The winner's caller removes the file after streaming (Delete).
	if data.BurnAfterRead {
		removed, err := r.client.Del(ctx, id).Result()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to claim burn-after-read secret: %w", err)
		}
		if removed == 0 {
			return nil, nil, ErrNotFound
		}
	}

	// Open the encrypted file for reading
	filePath := r.filePath(id)
	file, err := os.Open(filePath)
	if err != nil {
		if data.BurnAfterRead {
			// Already claimed: nobody can read this secret again, so don't leave the file behind.
			_ = os.Remove(filePath)
		}
		if os.IsNotExist(err) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, fmt.Errorf("encrypted file missing on disk: %w", err)
	}

	// Return the metadata and the open file stream.
	return &data, file, nil
}

// Delete removes a secret's metadata from Redis and its encrypted file from disk.
// It is idempotent: a key or file that is already gone counts as success, so it is
// safe to call after a burn-after-read claim has already removed the key.
//
// Both removals are always attempted: a Redis failure must not leave the
// encrypted file on disk (the orphan cleaner pauses while Redis is unreachable).
func (r *RedisRepository) Delete(ctx context.Context, id string) error {
	var redisErr, fileErr error

	if err := r.client.Del(ctx, id).Err(); err != nil {
		redisErr = fmt.Errorf("failed to delete metadata from redis: %w", err)
	}

	if err := os.Remove(r.filePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		fileErr = fmt.Errorf("failed to delete encrypted file: %w", err)
	}

	return errors.Join(redisErr, fileErr)
}

func (r *RedisRepository) GetClient() *redis.Client {
	return r.client
}

func (r *RedisRepository) HealthCheck(ctx context.Context) error {
	return r.GetClient().Ping(ctx).Err()
}
