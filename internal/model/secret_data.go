package model

import (
	"time"
)

type DurationType string

const (
	Day    DurationType = "day"
	Hour   DurationType = "hour"
	Minute DurationType = "minute"
)

type SecretData struct {
	ID            string       `json:"id"`
	ContentType   string       `json:"content_type"`
	Filename      string       `json:"filename"`
	FileSize      int64        `json:"file_size"`
	BurnAfterRead bool         `json:"burn_after_read"`
	CreatedAt     time.Time    `json:"created_at"`
	ExpiresAt     time.Time    `json:"expires_at"`
	Duration      int          `json:"duration"`
	DurationType  DurationType `json:"duration_type,omitempty"`
}

// CreateSecretDataRequest holds the form fields of POST /api/v1/secrets.
// The controller fills it from the multipart stream; the service validates it.
type CreateSecretDataRequest struct {
	BurnAfterRead bool
	Duration      int
	DurationType  DurationType
}

// ToSecretData converts CreateSecretDataRequest to SecretData domain model
func (request *CreateSecretDataRequest) ToSecretData() *SecretData {

	// Defaults: a secret lives 24 hours unless the client asks for less.
	duration := request.Duration
	if duration == 0 {
		duration = 24
	}
	durationType := request.DurationType
	if durationType == "" {
		durationType = Hour
	}

	return &SecretData{
		BurnAfterRead: request.BurnAfterRead,
		Duration:      duration,
		DurationType:  durationType,
	}
}
