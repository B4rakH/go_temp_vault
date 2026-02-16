package repository

import (
	"context"
	"go_temp_vault/internal/model"
	"time"
)

type SecretDataRepository interface {
	Save(ctx context.Context, data *model.SecretData, ttl time.Duration) error
	Get(ctx context.Context, id string) (*model.SecretData, error)
	Delete(ctx context.Context, id string) error
}
