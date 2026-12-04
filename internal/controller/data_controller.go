package controller

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	"go_temp_vault/internal/utils/validation"

	"github.com/gin-gonic/gin"
)

type DataController struct {
	service        *service.SecretDataService
	maxUploadBytes int64
}

// NewDataController creates the HTTP handlers. maxUploadBytes caps the size of an
// upload request body; larger requests are rejected with 413.
func NewDataController(service *service.SecretDataService, maxUploadBytes int64) *DataController {
	return &DataController{
		service:        service,
		maxUploadBytes: maxUploadBytes,
	}
}

// maxFieldLength is the longest value accepted for a text form field.
const maxFieldLength = 64

// POST: /api/v1/secrets
//
// The multipart body is read as a stream: the file part is encrypted and written to
// disk while it arrives, so plaintext never touches a temp file and memory use stays
// flat for any size. Because of that, the form fields (duration, duration_type,
// burn_after_read) must come BEFORE the file part.
func (c *DataController) CreateSecretData(ctx *gin.Context) {
	// Reject a declared oversized body up front instead of encrypting 5 GB first.
	// Chunked requests (ContentLength -1) are still capped by MaxBytesReader below.
	if ctx.Request.ContentLength > c.maxUploadBytes {
		respondTooLarge(ctx)
		return
	}
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, c.maxUploadBytes)

	reader, err := ctx.Request.MultipartReader()
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Request must be multipart/form-data"})
		return
	}

	var req model.CreateSecretDataRequest
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
			return
		}
		if err != nil {
			respondUploadReadError(ctx, err)
			return
		}

		if part.FormName() == "file" {
			if part.FileName() == "" {
				// A plain text field named "file" is not a file upload.
				ctx.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
				return
			}
			c.storeUploadedFile(ctx, reader, part, req)
			return
		}

		if err := setFormField(&req, part); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
}

// storeUploadedFile validates the file part and streams it into the service.
func (c *DataController) storeUploadedFile(ctx *gin.Context, reader *multipart.Reader, part *multipart.Part, req model.CreateSecretDataRequest) {
	// Detect the content type from the first bytes without consuming them.
	// Peek returns fewer bytes (and io.EOF) for small files; only real bytes are inspected.
	fileStream := bufio.NewReaderSize(part, 512)
	head, err := fileStream.Peek(512)
	if err != nil && err != io.EOF {
		respondUploadReadError(ctx, err)
		return
	}
	contentType := http.DetectContentType(head)

	// Validate file security (reject dangerous executable extensions or disguised binaries)
	cleanFilename := validation.SanitizeFilename(part.FileName())
	if err := validation.ValidateFile(cleanFilename, contentType); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	secretData := req.ToSecretData()
	secretData.ContentType = contentType
	secretData.Filename = cleanFilename

	id, err := c.service.CreateSecretData(ctx.Request.Context(), secretData, fileStream)
	if err != nil {
		var valErr *service.ValidationError
		switch {
		case errors.As(err, &valErr):
			// Client validation failure (e.g. invalid duration or TTL out of bounds) -> 400 Bad Request
			ctx.JSON(http.StatusBadRequest, gin.H{"error": valErr.Message})
		case isTooLarge(err):
			respondTooLarge(ctx)
		default:
			// Internal server failure (encryption, disk I/O, or Redis failure) -> 500 Internal Server Error
			log.Printf("[ERROR] Failed to store secret: %v", err)
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store secret. Please try again later."})
		}
		return
	}

	// Nothing may follow the file. A field sent after it (for example burn_after_read)
	// would otherwise be silently ignored, so undo the upload and reject the request.
	// This check also catches truncated uploads: a cut-off body ends the file part
	// early without an error, but then NextPart fails instead of returning io.EOF.
	if _, err := reader.NextPart(); err != io.EOF {
		if delErr := c.service.DeleteSecretData(context.Background(), id); delErr != nil {
			log.Printf("[ERROR] Failed to remove rejected upload %s: %v", id, delErr)
		}
		if err == nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "Form fields must come before the file"})
		} else {
			respondUploadReadError(ctx, err)
		}
		return
	}

	ctx.JSON(http.StatusCreated, gin.H{
		"id":      id,
		"message": "Secret created successfully",
	})
}

// setFormField reads one text form field into the request DTO. Unknown fields are ignored.
func setFormField(req *model.CreateSecretDataRequest, part *multipart.Part) error {
	name := part.FormName()
	if name != "duration" && name != "duration_type" && name != "burn_after_read" {
		return nil
	}

	raw, err := io.ReadAll(io.LimitReader(part, maxFieldLength+1))
	if err != nil {
		return fmt.Errorf("failed to read form field %q", name)
	}
	if len(raw) > maxFieldLength {
		return fmt.Errorf("form field %q is too long", name)
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return nil // treat empty as not set, so defaults apply
	}

	switch name {
	case "duration":
		n, err := strconv.Atoi(value)
		if err != nil {
			return errors.New("duration must be a whole number")
		}
		req.Duration = n
	case "duration_type":
		req.DurationType = model.DurationType(value) // validated by the service
	case "burn_after_read":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return errors.New("burn_after_read must be true or false")
		}
		req.BurnAfterRead = b
	}
	return nil
}

// isTooLarge reports whether err was caused by the request body exceeding the upload limit.
func isTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func respondTooLarge(ctx *gin.Context) {
	ctx.JSON(http.StatusRequestEntityTooLarge, gin.H{
		"error": fmt.Sprintf("File exceeds the maximum allowed size of %d GB", config.MaxFileSize>>30),
	})
}

// respondUploadReadError maps an error from reading the multipart body to a response.
func respondUploadReadError(ctx *gin.Context, err error) {
	if isTooLarge(err) {
		respondTooLarge(ctx)
		return
	}
	ctx.JSON(http.StatusBadRequest, gin.H{"error": "Malformed multipart request"})
}

// GET: /health
func (c *DataController) HealthCheck(ctx *gin.Context) {
	err := c.service.HealthCheck(ctx.Request.Context())
	if err != nil {
		log.Printf("[WARN] Healthcheck failed (Redis disconnected): %v", err)
		// 503 Service Unavailable: Redis is down
		ctx.JSON(http.StatusServiceUnavailable, gin.H{
			"status": "unhealthy",
			"redis":  "disconnected",
		})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"status": "healthy",
		"redis":  "connected",
	})
}

// GET: /api/v1/secrets/:id
func (c *DataController) GetSecretData(ctx *gin.Context) {
	id := ctx.Param("id")
	if !validation.IsValidID(id) {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid secret ID"})
		return
	}

	// Call the Service Layer to get metadata and the decrypted stream
	data, decryptedStream, err := c.service.GetSecretData(ctx.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Secret expired, burned, or never existed -> 404 Not Found
			ctx.JSON(http.StatusNotFound, gin.H{"error": "Secret not found or has expired"})
			return
		}

		// Internal system error (decryption failure, database error, corrupted file) -> 500 Internal Server Error
		log.Printf("[ERROR] Failed to retrieve secret %s: %v", id, err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve secret. Please try again later."})
		return
	}
	defer decryptedStream.Close()

	// Always serve as a download, never render in the browser: an uploaded HTML or SVG
	// file must not run scripts on our origin (stored XSS).
	//  - attachment: the browser saves the file instead of displaying it
	//  - nosniff: the browser may not guess a more dangerous type than the one we send
	//  - CSP sandbox: if anything is rendered anyway, it runs with no origin and no scripts
	// mime.FormatMediaType quotes the filename safely and encodes non-ASCII names (RFC 2231).
	cleanFilename := validation.SanitizeFilename(data.Filename)
	ctx.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": cleanFilename}))
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Content-Security-Policy", "sandbox")

	// Stream the decrypted data directly to the HTTP response
	ctx.DataFromReader(
		http.StatusOK,
		data.FileSize,
		data.ContentType,
		decryptedStream,
		map[string]string{},
	)
}
