package service

import (
	"context"
	"fmt"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	crypter "go_temp_vault/internal/utils/cryption"
	"io"
	"log"
	"time"

	"github.com/google/uuid"
)

type streamWrapper struct {
	io.Reader
	io.Closer
	service *SecretDataService
	dataID  string
	burn    bool
}

type SecretDataService struct {
	repo      repository.SecretDataRepository
	crypter   crypter.StreamCrypter
	masterKey []byte
}

func NewSecretDataService(repo repository.SecretDataRepository,
	crypter crypter.StreamCrypter,
	masterKey []byte) *SecretDataService {

	return &SecretDataService{
		repo:      repo,
		crypter:   crypter,
		masterKey: masterKey,
	}
}

func (s *SecretDataService) CreateSecretData(ctx context.Context, data *model.SecretData, plainStream io.Reader) (string, error) {

	// 1. Generate unique identifier and timestamps
	data.ID = uuid.New().String()
	data.CreatedAt = time.Now()

	ttl, err := calculateTTL(data.Duration, data.DurationType)
	if err != nil {
		return "", err
	}
	data.ExpiresAt = data.CreatedAt.Add(ttl)

	// 2. Count plaintext bytes as they stream through. The upload size is not known
	// in advance; the repository marshals the metadata only after the whole file has
	// been written, so FileSize is final by then.
	data.FileSize = 0
	counted := &countingReader{r: plainStream, n: &data.FileSize}

	// 3. Wrap the plain stream with the encryption stream
	encryptedStream, err := s.crypter.EncryptStream(counted, s.masterKey)
	if err != nil {
		return "", fmt.Errorf("failed to initialize encryption stream: %w", err)
	}

	// 4. Pass the encrypted stream to the repository to be written to disk
	if err := s.repo.Save(ctx, data, encryptedStream, ttl); err != nil {
		return "", err
	}

	return data.ID, nil
}

// DeleteSecretData removes a secret's metadata and encrypted file.
func (s *SecretDataService) DeleteSecretData(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// countingReader adds the number of bytes read to *n.
type countingReader struct {
	r io.Reader
	n *int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

func (s *SecretDataService) GetSecretData(ctx context.Context, id string) (*model.SecretData, io.ReadCloser, error) {

	secretData, encryptedStream, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	decryptedReader, err := s.crypter.DecryptStream(encryptedStream, s.masterKey)
	if err != nil {
		encryptedStream.Close()
		// A burn-after-read secret was already claimed (its Redis key is gone),
		// so nobody can read it again: remove the file now instead of leaving it
		// for the orphan cleaner.
		if secretData.BurnAfterRead {
			// Background context: cleanup must still run if the client already disconnected.
			if delErr := s.repo.Delete(context.Background(), secretData.ID); delErr != nil {
				log.Printf("failed to remove claimed secret %s after decryption error: %v", secretData.ID, delErr)
			}
		}
		return nil, nil, fmt.Errorf("failed to initialize decryption stream: %w", err)
	}

	// For burn-after-read secrets the repository has already claimed the secret
	// (deleted its Redis key), so no other request can get here. The file itself is
	// removed by the wrapper's Close() once the HTTP response has been streamed.
	// If the client disconnects mid-download, Close still runs: the secret is burned.

	wrapper := &streamWrapper{
		Reader:  decryptedReader, // Read from the crypto layer
		Closer:  encryptedStream, // Close the actual file on disk
		service: s,
		dataID:  secretData.ID,
		burn:    secretData.BurnAfterRead,
	}

	return secretData, wrapper, nil
}

// ValidationError represents client-side input validation errors that result in HTTP 400 Bad Request.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

func calculateTTL(count int, durationType model.DurationType) (time.Duration, error) {
	if count <= 0 {
		return 0, &ValidationError{Message: "duration must be a positive number"}
	}
	// No unit is shorter than a minute, so a count above MaxTTL-in-minutes is always
	// too long. Rejecting it here also keeps the multiplication below from overflowing.
	if count > int(config.MaxTTL/time.Minute) {
		return 0, &ValidationError{Message: "secret lifetime must not exceed 24 hours"}
	}

	duration := time.Duration(count)

	var ttl time.Duration
	switch durationType {
	case model.Minute:
		ttl = duration * time.Minute
	case model.Hour:
		ttl = duration * time.Hour
	case model.Day:
		ttl = duration * 24 * time.Hour
	default:
		return 0, &ValidationError{Message: "invalid duration unit (must be minute, hour, or day)"}
	}

	// Validate TTL bounds
	if ttl < config.MinTTL {
		return 0, &ValidationError{Message: "secret lifetime must be at least 1 minute"}
	}
	if ttl > config.MaxTTL {
		return 0, &ValidationError{Message: "secret lifetime must not exceed 24 hours"}
	}

	return ttl, nil
}

// Close overrides the default Close method to inject Burn-After-Read logic.
func (sw *streamWrapper) Close() error {
	// Close the file first: Windows cannot remove a file that is still open.
	err := sw.Closer.Close()

	// The Redis key was already removed by the claim in Get; Delete is idempotent
	// and removes the encrypted file from disk.
	if sw.burn {
		if deleteErr := sw.service.repo.Delete(context.Background(), sw.dataID); deleteErr != nil {
			log.Printf("failed to burn data %s after reading: %v", sw.dataID, deleteErr)
		} else {
			log.Printf("[SECURE-WIPE] Successfully detected Burn-After-Read rule. Deleted secret %s from Memory AND Physical Disk!", sw.dataID)
		}
	}
	return err
}

func (s *SecretDataService) HealthCheck(ctx context.Context) error {
	return s.repo.HealthCheck(ctx)
}
