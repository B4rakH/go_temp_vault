package worker

import (
	"context"
	"go_temp_vault/internal/config"
	"log"
	"os"
	"path/filepath"

	"github.com/redis/go-redis/v9"
)

// StartExpirationListener listens for Redis key expiration events
// and deletes the corresponding encrypted file from the disk.
func StartExpirationListener(rdb *redis.Client) {
	// Subscribe to expiration events on database 0
	pubsub := rdb.Subscribe(context.Background(), "__keyevent@0__:expired")

	// Run the listener in a background goroutine
	go func() {
		defer pubsub.Close()
		log.Println("Expiration worker is active and listening...")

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