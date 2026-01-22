package repository

import (
	"context"
	"time"
)

type SecretRepository interface {
	SaveSecret(ctx context.Context, key string, value interface{}, ttl time.Duration) error
	GetSecret(ctx context.Context, key string) ([]byte, error)
}
