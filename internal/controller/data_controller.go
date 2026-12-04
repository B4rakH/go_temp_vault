package controller

import (
	"errors"
	"fmt"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	"go_temp_vault/internal/utils/validation"
	"io"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

type DataController struct {
	service *service.SecretDataService
}

func NewDataController(service *service.SecretDataService) *DataController {
	return &DataController{
		service: service,
	}
}

// POST: /api/v1/secrets
func (c *DataController) CreateSecretData(ctx *gin.Context) {
	var req model.CreateSecretDataRequest

	// Bind form fields from multipart/form-data (duration, duration_type, burn_after_read)
	if err := ctx.ShouldBind(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "Invalid form parameters: " + err.Error()})
		return
	}

	// Extract the file from the multipart form ("file" is the field name)
	fileHeader, err := ctx.FormFile("file")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
		return
	}

	// Validate file size limit
	if fileHeader.Size > config.MaxFileSize {
		ctx.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"error": fmt.Sprintf("File size exceeds the maximum allowed size of %d MB", config.MaxFileSize/(1<<20)),
		})
		return
	}

	// Open the file as a stream
	fileStream, err := fileHeader.Open()
	if err != nil {
		log.Printf("[ERROR] Failed to open uploaded file: %v", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process the uploaded file"})
		return
	}
	defer fileStream.Close()

	// Detect actual MIME content type by inspecting the initial 512 bytes
	buffer := make([]byte, 512)
	if _, err := fileStream.Read(buffer); err != nil && err != io.EOF {
		log.Printf("[ERROR] Failed to read file signature: %v", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to inspect uploaded file"})
		return
	}
	contentType := http.DetectContentType(buffer)

	// Validate file security (reject dangerous executable extensions or disguised binaries)
	cleanFilename := validation.SanitizeFilename(fileHeader.Filename)
	if err := validation.ValidateFile(cleanFilename, contentType); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if _, err := fileStream.Seek(0, 0); err != nil {
		log.Printf("[ERROR] Failed to reset file stream position: %v", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process the uploaded file"})
		return
	}

	// Convert DTO to Domain Model and append detected file metadata
	secretData := req.ToSecretData()
	secretData.ContentType = contentType
	secretData.Filename = cleanFilename
	secretData.FileSize = fileHeader.Size

	// Call the Service Layer (Pass the stream)
	id, err := c.service.CreateSecretData(ctx.Request.Context(), secretData, fileStream)
	if err != nil {
		var valErr *service.ValidationError
		if errors.As(err, &valErr) {
			// Client validation failure (e.g. invalid duration or TTL out of bounds) -> 400 Bad Request
			ctx.JSON(http.StatusBadRequest, gin.H{"error": valErr.Message})
			return
		}

		// Internal server failure (encryption, disk I/O, or Redis failure) -> 500 Internal Server Error
		log.Printf("[ERROR] Failed to store secret: %v", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store secret. Please try again later."})
		return
	}

	ctx.JSON(http.StatusCreated, gin.H{
		"id":      id,
		"message": "Secret created successfully",
	})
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
	if id == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "ID parameter is required"})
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

	// Set necessary HTTP headers for file download/viewing
	cleanFilename := validation.SanitizeFilename(data.Filename)
	ctx.Header("Content-Disposition", "inline; filename=\""+cleanFilename+"\"")

	// Stream the decrypted data directly to the HTTP response
	ctx.DataFromReader(
		http.StatusOK,
		data.FileSize,
		data.ContentType,
		decryptedStream,
		map[string]string{},
	)
}
