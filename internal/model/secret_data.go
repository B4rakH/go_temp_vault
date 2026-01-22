package model

import (
	"time"
)

type DataType string

type DurationType string

const (
	TypeMessage  DataType = "message"
	TypeImage    DataType = "image"
	TypeDocument DataType = "document"

	Year   DurationType = "year"
	Month  DurationType = "month"
	Day    DurationType = "day"
	Hour   DurationType = "hour"
	Minute DurationType = "min"
)

type SecretData struct {
	ID          string   `json:"id"`
	Content     string   `json:"content"`
	ContentType DataType `json:"content_type"`
	Filename    string   `json:"filename,omitempty"`

	BurnAfterRead bool         `json:"burn_after_read"`
	ViewCount     int          `json:"view_count"`
	MaxViewCount  int          `json:"max_view_count"`
	CreatedAt     time.Time    `json:"created_at"`
	ExpiresAt     time.Time    `json:"expires_at"`
	Duration      int          `json:"duration"`
	DurationType  DurationType `json:"duration_type"`
}
