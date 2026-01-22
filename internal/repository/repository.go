package repository

import (
	"context"
	"time"
)

type SecretDataRepository interface {
	SaveSecretData(ctx context.Context, key string, value interface{}, ttl time.Duration) error
	GetSecretData(ctx context.Context, key string) ([]byte, error)
}
