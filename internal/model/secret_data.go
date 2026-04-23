package model

import (
	"time"
)

type DurationType string

const (
	Day    DurationType = "day"
	Hour   DurationType = "hour"
	Minute DurationType = "minute"
	Second DurationType = "second"
)

type SecretData struct {
	ID            string   `json:"id"`
	ContentType   string       `json:"content_type"`
	Filename      string   `json:"filename"`
	FileSize       int64    `json:"file_size"`
	BurnAfterRead bool     `json:"burn_after_read"`
	ViewCount     int      `json:"view_count"`
	CreatedAt    time.Time    `json:"created_at"`
	ExpiresAt    time.Time    `json:"expires_at"`
	Duration     int          `json:"duration"`
	DurationType DurationType `json:"duration_type,omitempty" binding:"omitempty,oneof=day hour minute second"`
}

// CreateSecretDataRequest DTO for POST /api/v1/secrets
type CreateSecretDataRequest struct {
	BurnAfterRead bool        `form:"burn_after_read,omitempty"`
	Duration     int          `form:"duration,omitempty"`
	DurationType DurationType `form:"duration_type,omitempty" binding:"omitempty,oneof=day hour minute second"`
}

// ToSecretData converts CreateSecretDataRequest to SecretData domain model
func (request *CreateSecretDataRequest) ToSecretData() *SecretData {
	
	// Set defaults for optional fields
	duration := request.Duration
	if duration == 0 {
		duration = 5
	}
	durationType := request.DurationType
	if durationType == "" {
		durationType = Minute
	}

	return &SecretData{
		BurnAfterRead: request.BurnAfterRead,
		Duration:     duration,
		DurationType: durationType,
		ViewCount:    0,
	}
}
