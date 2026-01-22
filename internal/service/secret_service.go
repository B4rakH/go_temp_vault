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

type SecretDataService struct {
	repo repository.SecretDataRepository
}

func NewSecretDataService(repo repository.SecretDataRepository) *SecretDataService {
	return &SecretDataService{repo: repo}
}

func (s *SecretDataService) CreateSecretData(ctx context.Context, secretData *model.SecretData) (string, error) {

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
	if err := s.repo.SaveSecretData(ctx, secretData.ID, data, ttl); err != nil {
		return "", err
	}

	return secretData.ID, nil
}

func (s *SecretDataService) GetSecretData(ctx context.Context, id string) (*model.GetSecretDataResponse, error) {

	data, err := s.repo.GetSecretData(ctx, id)
	if err != nil {
		return nil, err
	}

	var secretData model.SecretData
	if err := json.Unmarshal(data, &secretData); err != nil {
		return nil, err
	}

	response := secretData.ToGetSecretDataResponse()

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
