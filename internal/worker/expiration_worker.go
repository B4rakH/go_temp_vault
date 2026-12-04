package worker

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"go_temp_vault/internal/utils/validation"

	"github.com/redis/go-redis/v9"
)

// StartExpirationListener listens for Redis key expiration events and deletes the
// corresponding encrypted file from storagePath. It returns once the subscription
// is active. The listener stops when ctx is cancelled; the returned channel is
// closed when it has fully stopped.
func StartExpirationListener(ctx context.Context, rdb *redis.Client, storagePath string) <-chan struct{} {
	// Subscribe to expiration events on the same database the client uses.
	// Deriving it from the client keeps the worker in sync with REDIS_DB.
	channel := expiredEventChannel(rdb.Options().DB)
	pubsub := rdb.Subscribe(ctx, channel)

	// Wait for Redis to confirm the subscription, so no event is missed after start.
	// On failure go-redis keeps reconnecting in the background, so only log it.
	if _, err := pubsub.Receive(ctx); err != nil {
		slog.Warn("expiration worker could not confirm subscription", "channel", channel, "err", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pubsub.Close()
		slog.Info("expiration worker listening", "channel", channel)

		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				slog.Info("expiration worker stopped")
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				// msg.Payload contains the expired key, which is the secret ID
				removeExpiredFile(storagePath, msg.Payload)
			}
		}
	}()
	return done
}

// expiredEventChannel returns the keyevent channel Redis publishes to
// when a key expires in the given database.
func expiredEventChannel(db int) string {
	return fmt.Sprintf("__keyevent@%d__:expired", db)
}

// removeExpiredFile deletes the encrypted file of an expired secret.
// Any key in the Redis DB can expire, so payloads that are not secret IDs are
// ignored: they must never be turned into a file path.
func removeExpiredFile(storagePath, expiredID string) {
	if !validation.IsValidID(expiredID) {
		return
	}

	filePath := filepath.Join(storagePath, expiredID+".enc")

	if err := os.Remove(filePath); err == nil {
		slog.Info("deleted expired secret file", "id", expiredID)
	} else if !os.IsNotExist(err) {
		slog.Error("failed to delete expired secret file", "id", expiredID, "err", err)
	}
}
