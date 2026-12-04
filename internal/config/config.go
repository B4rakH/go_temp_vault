package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

const (
	// MaxFileSize is the largest file a client may upload (5 GB).
	MaxFileSize = 5 << 30
	// MaxRequestBodySize is MaxFileSize plus headroom for multipart headers and form fields.
	MaxRequestBodySize = MaxFileSize + 1<<20
	// MaxTTL is the longest a secret may live (24 hours).
	MaxTTL = 24 * time.Hour
	// MinTTL is the shortest a secret may live.
	MinTTL = time.Minute
)

const (
	defaultPort        = "8080"
	defaultStoragePath = "./storage/"
	masterKeyLength    = 32
)

// Config holds all runtime configuration read from environment variables.
type Config struct {
	Port          string
	RedisURL      string
	RedisPassword string
	RedisDB       int
	MasterKey     []byte
	StoragePath   string
}

// Load reads configuration from environment variables and validates it.
//
// A .env file in the working directory is loaded first if present (local
// development). It is optional: in Docker/production the variables are
// injected directly (e.g. via docker-compose `env_file`) and the file does not
// exist inside the container. Already-set environment variables always take
// precedence over values in .env.
//
// All validation errors are collected and returned together so that every
// misconfiguration is reported at once.
func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to parse .env file: %w", err)
		}
		slog.Info("no .env file found, using environment variables only")
	}

	var errs []error

	cfg := &Config{
		Port:          getEnvOrDefault("PORT", defaultPort),
		RedisURL:      os.Getenv("REDIS_URL"),
		RedisPassword: os.Getenv("REDIS_PASSWORD"), // optional: Redis may run without auth
		StoragePath:   getEnvOrDefault("STORAGE_PATH", defaultStoragePath),
	}

	// REDIS_URL is required: silently falling back to localhost would hide
	// misconfiguration in production.
	if cfg.RedisURL == "" {
		errs = append(errs, errors.New("REDIS_URL is required (e.g. localhost:6379)"))
	}

	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", cfg.Port))
	}

	if dbStr := os.Getenv("REDIS_DB"); dbStr != "" {
		db, err := strconv.Atoi(dbStr)
		if err != nil || db < 0 {
			errs = append(errs, fmt.Errorf("REDIS_DB must be a non-negative integer, got %q", dbStr))
		}
		cfg.RedisDB = db
	}

	// MASTER_KEY is 32 random bytes, hex-encoded (64 characters). A typed password
	// has far less entropy than random bytes, so raw strings are not accepted.
	// The error never includes the key or the decode error (which would echo a character).
	masterKey, err := hex.DecodeString(os.Getenv("MASTER_KEY"))
	if err != nil || len(masterKey) != masterKeyLength {
		errs = append(errs, fmt.Errorf(
			"MASTER_KEY must be %d hex characters (%d random bytes); generate one with: openssl rand -hex %d",
			masterKeyLength*2, masterKeyLength, masterKeyLength))
	}
	cfg.MasterKey = masterKey

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid configuration:\n%w", errors.Join(errs...))
	}

	return cfg, nil
}

func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
