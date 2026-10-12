package service

import (
	"context"
	"fmt"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	crypter "go_temp_vault/internal/utils/cryption"
	"io"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type streamWrapper struct {
	io.Reader
	io.Closer
	service *SecretDataService
	dataID  string
	burn    bool
}

type SecretDataService struct {
	repo    repository.SecretDataRepository
	crypter crypter.StreamCrypter
	masterKey []byte
}

func NewSecretDataService(repo repository.SecretDataRepository,
	 crypter crypter.StreamCrypter,
	 masterKey []byte) *SecretDataService {
	
	
	return &SecretDataService{
		repo:    repo,
		crypter: crypter,
		masterKey: masterKey,
	}
}

func (self *SecretDataService) CreateSecretData(ctx context.Context, data *model.SecretData, plainStream io.Reader) (string, error) {

// 1. Generate unique identifier and timestamps
	data.ID = uuid.New().String()
	data.CreatedAt = time.Now()

	ttl, err := calculateTTL(data.Duration, data.DurationType)
	if err != nil {
		return "", err
	}
	data.ExpiresAt = data.CreatedAt.Add(ttl)

	// 2. Wrap the plain stream with the encryption stream
	encryptedStream, err := self.crypter.EncryptStream(plainStream, self.masterKey)
	if err != nil {
		return "", fmt.Errorf("failed to initialize encryption stream: %w", err)
	}

	// 3. Pass the encrypted stream to the repository to be written to disk
	if err := self.repo.Save(ctx, data, encryptedStream, ttl); err != nil {
		return "", err
	}

	return data.ID, nil
}

func (self *SecretDataService) GetSecretData(ctx context.Context, id string) (*model.SecretData, io.ReadCloser, error) {

	secretData, encryptedStream, err := self.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	decryptedReader, err := self.crypter.DecryptStream(encryptedStream, self.masterKey)
	if err != nil {
			// Close the stream and delete the file if decryption fails, to prevent orphaned encrypted files
			encryptedStream.Close()
			return nil, nil, fmt.Errorf("failed to initialize decryption stream: %w", err)
		}

	// Note: The file cannot be strictly removed here because we haven't streamed it
	// to the HTTP Client yet. Deletion will trigger precisely when the HTTP request
	// ends by the wrapper's customized Close() method.
	// Package the decrypted reader and the file closer together
	
	wrapper := &streamWrapper{
		Reader:  decryptedReader, // Read from the crypto layer
		Closer:  encryptedStream, // Close the actual file on disk
		service: self,
		dataID:  secretData.ID,
		burn:    secretData.BurnAfterRead,
	}

	return secretData, wrapper, nil
}

// ValidationError represents client-side input validation errors that result in HTTP 400 Bad Request.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

func calculateTTL(count int, durationType model.DurationType) (time.Duration, error) {
	if count <= 0 {
		return 0, &ValidationError{Message: "duration must be a positive number"}
	}

	duration := time.Duration(count)

	var ttl time.Duration
	switch durationType {
	case model.Minute:
		ttl = duration * time.Minute
	case model.Hour:
		ttl = duration * time.Hour
	case model.Day:
		ttl = duration * 24 * time.Hour
	default:
		return 0, &ValidationError{Message: "invalid duration unit (must be minute, hour, or day)"}
	}

	// Validate TTL bounds
	minTTL := time.Duration(config.MinTTLMinutes) * time.Minute
	maxTTL := time.Duration(config.MaxTTLDays) * 24 * time.Hour

	if ttl < minTTL {
		return 0, &ValidationError{
			Message: fmt.Sprintf("secret lifetime must be at least %d minute(s)", config.MinTTLMinutes),
		}
	}
	if ttl > maxTTL {
		return 0, &ValidationError{
			Message: fmt.Sprintf("secret lifetime must not exceed %d days", config.MaxTTLDays),
		}
	}

	return ttl, nil
}

// Close overrides the default Close method to inject Burn-After-Read logic.
func (sw *streamWrapper) Close() error {
	// Close the actual file descriptor first
	err := sw.Closer.Close()

	// If BurnAfterRead is true, delete it from Redis and Disk
	if sw.burn {
		if deleteErr := sw.service.repo.Delete(context.Background(), sw.dataID); deleteErr != nil {
			log.Printf("failed to burn data %s after reading: %v", sw.dataID, deleteErr)
		} else {
			log.Printf("[SECURE-WIPE] Successfully detected Burn-After-Read rule. Deleted secret %s from Memory AND Physical Disk!", sw.dataID)
		}
	}
	return err
}

func (self *SecretDataService) HealthCheck(ctx *gin.Context) error {
	return self.repo.HealthCheck(ctx)
}
