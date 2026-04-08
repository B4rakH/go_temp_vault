package repository

import (
	"context"
	"go_temp_vault/internal/model"
	"io"
	"time"

	"github.com/gin-gonic/gin"
)

type SecretDataRepository interface {
	Save(ctx context.Context, data *model.SecretData, encryptedStream io.Reader, ttl time.Duration) error
	Get(ctx context.Context, id string) (*model.SecretData, io.ReadCloser, error)
	Delete(ctx context.Context, id string) error
	HealthCheck(ctx *gin.Context) error
}
