package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"

	"github.com/google/uuid"
)

type SecretService struct {
	repo repository.SecretRepository
}

func NewSecretService(repo repository.SecretRepository) *SecretService {
	return &SecretService{repo: repo}
}

func (s *SecretService) CreateSecretData(ctx context.Context, secretData *model.SecretData) (string, error) {

	secretData.ID = uuid.New().String()
	secretData.CreatedAt = time.Now()

	// Calculate expiration time based on duration and duration type
	ttl, err := calculateTTL(secretData.Duration, secretData.DurationType)

	if err != nil {
		return "", err
	}

	secretData.ExpiresAt = secretData.CreatedAt.Add(ttl)

	// Serialize secret data to JSON
	data, err := json.Marshal(secretData)
	if err != nil {
		return "", err
	}

	// Save secret data in the redis repository
	if err := s.repo.SaveSecret(ctx, secretData.ID, data, ttl); err != nil {
		return "", err
	}

	return secretData.ID, nil
}

func (s *SecretService) GetSecretData(ctx context.Context, id string) (*model.SecretData, error) {

	data, err := s.repo.GetSecret(ctx, id)
	if err != nil {
		return nil, err
	}

	var secretData model.SecretData
	if err := json.Unmarshal(data, &secretData); err != nil {
		return nil, err
	}

	return &secretData, nil
}

func calculateTTL(count int, durationType model.DurationType) (time.Duration, error) {

	duration := time.Duration(count)

	switch durationType {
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
