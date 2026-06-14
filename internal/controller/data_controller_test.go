package controller_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"go_temp_vault/internal/config"
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	crypter "go_temp_vault/internal/utils/cryption"
)

// setupTestRouter initializes the dependencies and returns a Gin engine for testing.
func setupTestRouter() (*gin.Engine, *miniredis.Miniredis) {
	// 1. Start an in-memory Redis server
	mr, err := miniredis.Run()
	if err != nil {
		panic(err)
	}

	// 2. Initialize real repository with the mock Redis address
	repo, _ := repository.NewRedisRepository(mr.Addr(), "", 0)

	// 3. Initialize Crypto and Service
	dummyKey := []byte("12345678901234567890123456789012") // 32 bytes dummy key
	streamCrypter := &crypter.SIOCrypter{}
	secretService := service.NewSecretDataService(repo, streamCrypter, dummyKey)

	// 4. Initialize Controller & Router
	dataController := controller.NewDataController(secretService)
	gin.SetMode(gin.TestMode) // Suppresses Gin's debug logs during tests
	r := gin.Default()
	r.POST("/secrets", dataController.CreateSecretData)
	r.GET("/secrets/:id", dataController.GetSecretData)

	return r, mr
}

func TestCreateSecretData_Success(t *testing.T) {
	router, mockRedis := setupTestRouter()
	defer mockRedis.Close() // Clean up the memory Redis after the test

	// 1. Create a simulated multipart/form-data payload
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Add file
	part, err := writer.CreateFormFile("file", "top_secret.txt")
	assert.NoError(t, err)
	_, err = io.WriteString(part, "This is a very secret message!")
	assert.NoError(t, err)

	// Add form fields
	_ = writer.WriteField("duration", "10")
	_ = writer.WriteField("duration_type", "minute")
	_ = writer.WriteField("burn_after_read", "true")
	writer.Close() // Don't forget to close to write the boundary

	// 2. Create a mock HTTP Request
	req, err := http.NewRequest(http.MethodPost, "/secrets", body)
	assert.NoError(t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	// 3. Create a ResponseRecorder to capture the output
	w := httptest.NewRecorder()

	// 4. Fire the request into the Gin router
	router.ServeHTTP(w, req)

	// 5. Assertions
	assert.Equal(t, http.StatusCreated, w.Code, "Expected 201 Created")

	// Parse JSON response
	var response map[string]string
	err = json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)

	assert.NotEmpty(t, response["id"], "Expected an ID to be returned")
	assert.Equal(t, "Secret created successfully", response["message"])
}

func TestGetSecretData_BurnAfterRead(t *testing.T) {
	router, mockRedis := setupTestRouter()
	defer mockRedis.Close()

	// --- STEP 1: Upload the Data (POST) ---
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	originalContent := "This message will self-destruct in 3... 2... 1..."
	part, err := writer.CreateFormFile("file", "mission_impossible.txt")
	assert.NoError(t, err)
	_, err = io.WriteString(part, originalContent)
	assert.NoError(t, err)

	_ = writer.WriteField("duration", "10")
	_ = writer.WriteField("duration_type", "minute")
	_ = writer.WriteField("burn_after_read", "true") // Critical Parameter
	writer.Close()

	reqPost, err := http.NewRequest(http.MethodPost, "/secrets", body)
	assert.NoError(t, err)
	reqPost.Header.Set("Content-Type", writer.FormDataContentType())

	wPost := httptest.NewRecorder()
	router.ServeHTTP(wPost, reqPost)

	// Verify creation and extract ID
	assert.Equal(t, http.StatusCreated, wPost.Code)
	var postResponse map[string]string
	err = json.Unmarshal(wPost.Body.Bytes(), &postResponse)
	assert.NoError(t, err)
	
	secretID := postResponse["id"]
	assert.NotEmpty(t, secretID, "ID should not be empty")

	// --- STEP 2: First Read (GET) - Should Succeed ---
	reqGet1, err := http.NewRequest(http.MethodGet, "/secrets/"+secretID, nil)
	assert.NoError(t, err)

	wGet1 := httptest.NewRecorder()
	router.ServeHTTP(wGet1, reqGet1)

	// Verify the file was downloaded successfully and content matches the original
	assert.Equal(t, http.StatusOK, wGet1.Code)
	assert.Equal(t, originalContent, wGet1.Body.String())
	assert.Contains(t, wGet1.Header().Get("Content-Disposition"), "mission_impossible.txt")

	// --- STEP 3: Second Read (GET) - Should be Deleted (404) ---
	reqGet2, err := http.NewRequest(http.MethodGet, "/secrets/"+secretID, nil)
	assert.NoError(t, err)

	wGet2 := httptest.NewRecorder()
	router.ServeHTTP(wGet2, reqGet2)

	// Expecting 404 Not Found on the second request
	assert.Equal(t, http.StatusNotFound, wGet2.Code)
	
	// Verify from the bottom layer (Redis) that it's actually deleted
		exists := mockRedis.Exists(secretID)
		assert.False(t, exists, "Key should be deleted from Redis")

		// Verify from Disk that the encrypted file is deleted
		_, err = os.Stat(config.GetStoragePath() + secretID + ".enc")
		assert.True(t, os.IsNotExist(err), "Encrypted file should be deleted from disk")
}