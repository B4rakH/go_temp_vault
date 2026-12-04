package worker

import (
	"context"
	"fmt"
	"go_temp_vault/internal/config"
	"log"
	"os"
	"path/filepath"

	"github.com/redis/go-redis/v9"
)

// StartExpirationListener listens for Redis key expiration events
// and deletes the corresponding encrypted file from the disk.
func StartExpirationListener(rdb *redis.Client) {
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
			// msg.Payload contains the expired ID
			expiredID := msg.Payload

			filePath := filepath.Join(config.GetStoragePath(), expiredID+".enc")

			// Attempt to delete the file
			if err := os.Remove(filePath); err == nil {
				log.Printf("Deleted expired file from disk: %s", expiredID)
			} else if !os.IsNotExist(err) {
				log.Printf("Failed to delete file %s: %v", expiredID, err)
			}
		}
	}()
}

// expiredEventChannel returns the keyevent channel Redis publishes to
// when a key expires in the given database.
func expiredEventChannel(db int) string {
	return fmt.Sprintf("__keyevent@%d__:expired", db)
}
