package service

import (
	"context"
	"fmt"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	crypter "go_temp_vault/internal/utils/cryption"
	"io"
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

func calculateTTL(count int, durationType model.DurationType) (time.Duration, error) {

	duration := time.Duration(count)

	switch durationType {
		case model.Minute:
			return time.Duration(duration) * time.Minute, nil
		case model.Hour:
			return time.Duration(duration) * time.Hour, nil
		case model.Day:
			return time.Duration(duration) * 24 * time.Hour, nil
		default:
			return 0, fmt.Errorf("invalid duration unit")
		}
}

// Close overrides the default Close method to inject Burn-After-Read logic.
func (sw *streamWrapper) Close() error {
	// Close the actual file descriptor first
	err := sw.Closer.Close()

	// If BurnAfterRead is true, delete it from Redis and Disk
	if sw.burn {
		if deleteErr := sw.service.repo.Delete(context.Background(), sw.dataID); deleteErr != nil {
			fmt.Printf("failed to burn data %s after reading: %v\n", sw.dataID, deleteErr)
		} else {
			fmt.Printf("\n[SECURE-WIPE] Successfully detected Burn-After-Read rule. Deleted secret %s from Memory AND Physical Disk!\n", sw.dataID)
		}
	}
	return err
}

func (self *SecretDataService) HealthCheck(ctx *gin.Context) error {
	return self.repo.HealthCheck(ctx)
}
