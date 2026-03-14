package model

import (
	"time"
)

type DataType string

const (
	TypeText DataType = "text/plain"
	TypePNG  DataType = "image/png"
	TypeJPG  DataType = "image/jpeg"
	TypePDF  DataType = "application/pdf"
)

type DurationType string

const (
	Year   DurationType = "year"
	Month  DurationType = "month"
	Day    DurationType = "day"
	Hour   DurationType = "hour"
	Minute DurationType = "minute"
	Second DurationType = "second"
)

type SecretData struct {
	ID            string   `json:"id"`
	Content       string   `json:"content"`
	ContentType   DataType `json:"content_type" binding:"required,oneof=text/plain image/png image/jpeg application/pdf"`
	Filename      string   `json:"filename,omitempty"`
	BurnAfterRead bool     `json:"burn_after_read"`
	ViewCount     int      `json:"view_count"`
	// MaxViewCount  int          `json:"max_view_count"`
	CreatedAt    time.Time    `json:"created_at"`
	ExpiresAt    time.Time    `json:"expires_at"`
	Duration     int          `json:"duration"`
	DurationType DurationType `json:"duration_type,omitempty" binding:"omitempty,oneof=year month day hour minute second"`
}

// CreateSecretDataRequest DTO for POST /api/v1/secret
type CreateSecretDataRequest struct {
	Content       string   `json:"content" binding:"required"`
	Filename      string   `json:"filename,omitempty"`
	BurnAfterRead bool     `json:"burn_after_read,omitempty"`
	// MaxViewCount  int          `json:"max_view_count,omitempty"`
	Duration     int          `json:"duration,omitempty"`
	DurationType DurationType `json:"duration_type,omitempty" binding:"omitempty,oneof=year month day hour minute second"`
}

// GetSecretDataResponse DTO for GET /api/v1/secret/:id
type GetSecretDataResponse struct {
	ID          string    `json:"id"`
	Content     string    `json:"content"`
	ContentType DataType  `json:"content_type"`
	Filename    string    `json:"filename,omitempty"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func (g *GetSecretDataResponse) ToGetSecretDataResponse() any {
	panic("unimplemented")
}

func (data *SecretData) ToGetSecretDataResponse() *GetSecretDataResponse {
	return &GetSecretDataResponse{
		ID:          data.ID,
		Content:     data.Content,
		ContentType: data.ContentType,
		Filename:    data.Filename,
		ExpiresAt:   data.ExpiresAt,
	}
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

	// TODO: Add ContentType detection

	return &SecretData{
		Content:       request.Content,
		ContentType:   TypeText,
		Filename:      request.Filename,
		BurnAfterRead: request.BurnAfterRead,
		// MaxViewCount:  request.MaxViewCount,
		Duration:     duration,
		DurationType: durationType,
		ViewCount:    0,
	}
}
