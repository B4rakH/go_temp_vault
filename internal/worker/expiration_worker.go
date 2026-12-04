package worker

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"go_temp_vault/internal/utils/validation"

	"github.com/redis/go-redis/v9"
)

// StartExpirationListener listens for Redis key expiration events
// and deletes the corresponding encrypted file from storagePath.
func StartExpirationListener(rdb *redis.Client, storagePath string) {
	// Subscribe to expiration events on the same database the client uses.
	// Deriving it from the client keeps the worker in sync with REDIS_DB.
	channel := expiredEventChannel(rdb.Options().DB)
	pubsub := rdb.Subscribe(context.Background(), channel)

	// Run the listener in a background goroutine
	go func() {
		defer pubsub.Close()
		log.Printf("Expiration worker is active and listening on %s", channel)

		ch := pubsub.Channel()
		for msg := range ch {
			// msg.Payload contains the expired key, which is the secret ID
			removeExpiredFile(storagePath, msg.Payload)
		}
	}()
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
		log.Printf("Deleted expired file from disk: %s", expiredID)
	} else if !os.IsNotExist(err) {
		log.Printf("Failed to delete file %s: %v", expiredID, err)
	}
}
