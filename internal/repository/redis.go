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

	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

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

func (r *RedisRepository) Save(ctx context.Context, data *model.SecretData, encryptedStream io.Reader, ttl time.Duration) error {
	filePath := filepath.Join(config.GetStoragePath(), data.ID+".enc")

	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return fmt.Errorf("failed to create storage directory: %w", err)
	}

	// Create the file on disk
	file, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("failed to create file on disk: %w", err)
	}

	// Stream the encrypted data directly to the disk
	_, err = io.Copy(file, encryptedStream)
	
	// Close the file explicitly after copying
	file.Close() 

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

	// Open the encrypted file for reading
	filePath := filepath.Join(config.GetStoragePath(), id+".enc")
	file, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, fmt.Errorf("encrypted file missing on disk: %w", err)
	}

	// Return the metadata and the open file stream.
	return &data, file, nil
}

func (r *RedisRepository) Delete(ctx context.Context, id string) error {

	// Remove from Redis
	if err := r.client.Del(ctx, id).Err(); err != nil {
		return err
	}

	// Remove from Disk
	
	filePath := filepath.Join(config.GetStoragePath(), id+".enc")
	if err := os.Remove(filePath); err != nil {
		return err
	}

	return nil
}

func (r *RedisRepository) GetClient() *redis.Client {
	return r.client
}

func (r *RedisRepository) HealthCheck(ctx *gin.Context) error {
	return r.GetClient().Ping(ctx).Err()
}