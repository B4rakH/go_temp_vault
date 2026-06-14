package controller

import (
	"fmt"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/service"
	"io"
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



// POST: /secrets
func (self *DataController) CreateSecretData(ctx *gin.Context) {
	
	var req model.CreateSecretDataRequest

	// Bind form fields from multipart/form-data (duration, duration_type, burn_after_read)
	if err := ctx.ShouldBind(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Extract the file from the multipart form ("file" is the field name)
	fileHeader, err := ctx.FormFile("file")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
		return
	}

	// Validate file size
	if fileHeader.Size > config.MaxFileSize {
		ctx.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"error": fmt.Sprintf("File size exceeds the maximum allowed size of %d MB", config.MaxFileSize/(1<<20)),
		})
		return
	}

	// Open the file as a stream
	fileStream, err := fileHeader.Open()
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process the uploaded file"})
		return
	}

	defer fileStream.Close()

	// Find the actual content type by reading the first 512 bytes of the file
	buffer := make([]byte, 512)
	if _, err := fileStream.Read(buffer); err != nil && err != io.EOF {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read file signature"})
		return
	}
	contentType := http.DetectContentType(buffer)

	if _, err := fileStream.Seek(0, 0); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reset file stream"})
		return
	}

	// Convert DTO to Domain Model and append detected file metadata
	secretData := req.ToSecretData()
	secretData.ContentType = contentType
	secretData.Filename = fileHeader.Filename
	secretData.FileSize = fileHeader.Size

	// Call the Service Layer (Pass the stream)
	id, err := self.service.CreateSecretData(ctx.Request.Context(), secretData, fileStream)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx.JSON(http.StatusCreated, gin.H{
		"id":      id,
		"message": "Secret created successfully",
	})
}

// GET: /health
func (self *DataController) HealthCheck(ctx *gin.Context) {
	err := self.service.HealthCheck(ctx)

	if err != nil {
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

// GET: /secrets/:id
func (self *DataController) GetSecretData(ctx *gin.Context) {
	
	id := ctx.Param("id")
	if id == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "ID parameter is required"})
		return
	}

	// Call the Service Layer to get metadata and the decrypted stream
	data, decryptedStream, err := self.service.GetSecretData(ctx.Request.Context(), id)
	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "Secret not found or has expired"})
		return
	}

	defer decryptedStream.Close()

	// Set necessary HTTP headers for file download/viewing
	// "inline" attempts to display the file in the browser (e.g., images, PDFs). 
	ctx.Header("Content-Disposition", "inline; filename=\""+data.Filename+"\"")

	// Stream the decrypted data directly to the HTTP response
	// We use DataFromReader to stream the content efficiently without loading it into RAM
	ctx.DataFromReader(
		http.StatusOK,
		data.FileSize,
		data.ContentType,
		decryptedStream,
		map[string]string{},
	)
}