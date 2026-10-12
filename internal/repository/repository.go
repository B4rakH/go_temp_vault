package repository

import (
	"context"
	"errors"
	"go_temp_vault/internal/model"
	"io"
	"time"

	"github.com/gin-gonic/gin"
)

// ErrNotFound is returned when a secret is not found or has expired.
var ErrNotFound = errors.New("secret not found or has expired")

type SecretDataRepository interface {
	Save(ctx context.Context, data *model.SecretData, encryptedStream io.Reader, ttl time.Duration) error
	Get(ctx context.Context, id string) (*model.SecretData, io.ReadCloser, error)
	Delete(ctx context.Context, id string) error
	HealthCheck(ctx *gin.Context) error
}
