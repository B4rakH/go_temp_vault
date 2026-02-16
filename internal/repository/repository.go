package repository

import (
	"context"
	"go_temp_vault/internal/model"
	"time"
)

type SecretDataRepository interface {
	SaveSecretData(ctx context.Context, data *model.SecretData, ttl time.Duration) error
	GetSecretData(ctx context.Context, id string) (*model.SecretData, error)
}
