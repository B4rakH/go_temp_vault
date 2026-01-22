package repository

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// holds the connection client
type RedisRepository struct {
	Client *redis.Client
}

// creates a new repository instance using the client
func NewRedisRepository(client *redis.Client) *RedisRepository {
	return &RedisRepository{
		Client: client,
	}
}

// Creates and returns new client to connect to Redis server
func NewRedisClient(addr, password string, db int) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
}

// saves the key-value pair with a Time-To-Live (TTL)
func (r *RedisRepository) SaveSecretData(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	return r.Client.Set(ctx, key, value, expiration).Err()
}

func (r *RedisRepository) GetSecretData(ctx context.Context, key string) ([]byte, error) {
	return r.Client.GetDel(ctx, key).Bytes()
}
