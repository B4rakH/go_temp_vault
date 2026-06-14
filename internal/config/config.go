package config

import "os"

const (
	// Maximum allowed upload size (100 MB)
	MaxFileSize = 100 << 20
	// Maximum secret lifetime in days
	MaxTTLDays = 30
	// Minimum secret lifetime in minutes
	MinTTLMinutes = 1
)

// GetStoragePath returns the file storage directory from the STORAGE_PATH
// environment variable, falling back to "./storage/" if not set.
func GetStoragePath() string {
	path := os.Getenv("STORAGE_PATH")
	if path == "" {
		return "./storage/"
	}
	return path
}
