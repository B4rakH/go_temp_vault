package service

import (
	"context"
	"errors"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/utils"
	"time"

	"github.com/google/uuid"
)

// TODO: CHANGE AFTER TESTING:
const encryptionKey = "12345678901234567890123456789012"

type SecretDataService struct {
	repo repository.SecretDataRepository
}

func NewSecretDataService(repo repository.SecretDataRepository) *SecretDataService {
	return &SecretDataService{repo: repo}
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

	encryptedData, err := utils.Encrypt(secretData.Content, encryptionKey)
	if err != nil {
		return "", err
	}

	secretData.Content = encryptedData

	// Save secret data in the redis repository
	if err := self.repo.SaveSecretData(ctx, secretData, ttl); err != nil {
		return "", err
	}

	return secretData.ID, nil
}

func (self *SecretDataService) GetSecretData(ctx context.Context, id string) (*model.GetSecretDataResponse, error) {

	secretData, err := self.repo.GetSecretData(ctx, id)
	if err != nil {
		return nil, err
	}

	decryptedContent, err := utils.Decrypt(secretData.Content, encryptionKey)
	if err != nil {
		return nil, err
	}

	secretData.Content = decryptedContent

	response := secretData.ToGetSecretDataResponse()

	if secretData.BurnAfterRead {
		// TODO: Burn Logic: If "BurnAfterRead" is true, we will add the delete logic here later.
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
