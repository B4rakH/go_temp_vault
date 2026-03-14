package service

import (
	"context"
	"errors"
	"fmt"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/utils/cryption"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

// Obtain key from .env
var encryptionKey = loadMasterKey()

func loadMasterKey() string {
	if err := godotenv.Load(); err != nil {
		panic(fmt.Sprintf("failed to load .env: %v", err))
	}

	masterKey := os.Getenv("MASTER_KEY")
	if masterKey == "" {
		panic("MASTER_KEY is not set")
	}

	return masterKey
}

type SecretDataService struct {
	repo    repository.SecretDataRepository
	crypter cryption.Crypter
	masterKey []byte
}

func NewSecretDataService(repo repository.SecretDataRepository,
	 crypter cryption.Crypter,
	 masterKey []byte) *SecretDataService {
	
	
	return &SecretDataService{
		repo:    repo,
		crypter: crypter,
		masterKey: masterKey,
	}
}

func (self *SecretDataService) CreateSecretData(ctx context.Context, secretData *model.SecretData) (string, error) {

	secretData.ID = uuid.New().String()
	secretData.CreatedAt = time.Now()

	// Calculate expiration time based on duration and duration type
	ttl, err := calculateTTL(secretData.Duration, secretData.DurationType)

	if err != nil {
		return "", err
	}

	secretData.ExpiresAt = secretData.CreatedAt.Add(ttl)

	encryptedData, err := self.crypter.Encrypt(secretData.Content, self.masterKey)
	if err != nil {
		return "", err
	}

	secretData.Content = encryptedData

	// Save secret data in the redis repository
	if err := self.repo.Save(ctx, secretData, ttl); err != nil {
		return "", err
	}

	return secretData.ID, nil
}

func (self *SecretDataService) GetSecretData(ctx context.Context, id string) (*model.GetSecretDataResponse, error) {

	secretData, err := self.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	decryptedContent, err := self.crypter.Decrypt(secretData.Content, self.masterKey)
	if err != nil {
		return nil, err
	}

	secretData.Content = decryptedContent

	response := secretData.ToGetSecretDataResponse()

	if secretData.BurnAfterRead {
		// Delete from redis and disk after reading
		if err := self.repo.Delete(ctx, id); err != nil {
			return nil, fmt.Errorf("failed to delete after read: %w", err)
		}
	}

	return response, nil
}

func calculateTTL(count int, durationType model.DurationType) (time.Duration, error) {

	duration := time.Duration(count)

	switch durationType {
	case model.Second:
		return duration * time.Second, nil
	case model.Minute:
		return duration * time.Minute, nil
	case model.Hour:
		return duration * time.Hour, nil
	case model.Day:
		return duration * 24 * time.Hour, nil
	case model.Month:
		return duration * 30 * 24 * time.Hour, nil
	case model.Year:
		return duration * 365 * 24 * time.Hour, nil
	}
	return 0, errors.New("invalid duration type")
}
