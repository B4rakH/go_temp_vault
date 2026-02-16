package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"go_temp_vault/internal/model"

	"github.com/redis/go-redis/v9"
)

const fileStoragePath = "./storage"

type RedisRepository struct {
	client *redis.Client
}

func NewRedisRepository(address, password string, db int) (*RedisRepository, error) {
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

	return &RedisRepository{client: rdb}, nil
}

// Save splits data: heavy content to Disk, lightweight metadata to Redis
func (r *RedisRepository) Save(ctx context.Context, data *model.SecretData, ttl time.Duration) error {
	// 1. Ensure storage directory exists
	if err := os.MkdirAll(fileStoragePath, 0755); err != nil {
		return err
	}

	// 2. Write encrypted content to disk to save RAM
	filePath := filepath.Join(fileStoragePath, data.ID+".enc")
	if err := os.WriteFile(filePath, []byte(data.Content), 0644); err != nil {
		return err
	}

	// 3. Prepare metadata (clear content field)
	dataToCache := *data
	dataToCache.Content = "" // Don't store heavy content in Redis

	jsonData, err := json.Marshal(dataToCache)
	if err != nil {
		os.Remove(filePath) // Rollback: delete file if marshaling fails
		return err
	}

	// 4. Save metadata to Redis with expiration time
	if err := r.client.Set(ctx, data.ID, jsonData, ttl).Err(); err != nil {
		os.Remove(filePath) // Rollback: delete file if Redis fails
		return err
	}

	return nil
}

// Get combines data: metadata from Redis + content from Disk
func (r *RedisRepository) Get(ctx context.Context, id string) (*model.SecretData, error) {
	// 1. Get metadata from Redis
	val, err := r.client.Get(ctx, id).Result()
	if err != nil {
		return nil, err // Returns error if not found or expired
	}

	// 2. Parse metadata
	var data model.SecretData
	if err := json.Unmarshal([]byte(val), &data); err != nil {
		return nil, err
	}

	// 3. Read encrypted content from disk
	filePath := filepath.Join(fileStoragePath, id+".enc")
	contentBytes, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("metadata found but file missing: %w", err)
	}

	// 4. Reconstruct full object
	data.Content = string(contentBytes)

	return &data, nil
}

func (r *RedisRepository) Delete(ctx context.Context, id string) error {

	// Remove from Redis
	if err := r.client.Del(ctx, id).Err(); err != nil {
		return err
	}

	// Remove from Disk
	filePath := filepath.Join(fileStoragePath, id+".enc")
	if err := os.Remove(filePath); err != nil {
		return err
	}

	return nil
}
