package controller_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go_temp_vault/internal/config"
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	crypter "go_temp_vault/internal/utils/cryption"
)

// setupTestRouter initializes the dependencies and returns a Gin engine for testing,
// the in-memory Redis server, and the temporary storage directory used for encrypted files.
func setupTestRouter(t *testing.T) (*gin.Engine, *miniredis.Miniredis, string) {
	t.Helper()
	return setupTestRouterWithLimit(t, config.MaxRequestBodySize)
}

// setupTestRouterWithLimit is setupTestRouter with a custom upload size limit.
func setupTestRouterWithLimit(t *testing.T, maxUploadBytes int64) (*gin.Engine, *miniredis.Miniredis, string) {
	t.Helper()

	// 1. Start an in-memory Redis server
	mr, err := miniredis.Run()
	require.NoError(t, err)

	// 2. Initialize real repository with the mock Redis address and an isolated storage dir
	storageDir := t.TempDir()
	repo, err := repository.NewRedisRepository(mr.Addr(), "", 0, storageDir)
	require.NoError(t, err)

	// 3. Initialize Crypto and Service
	dummyKey := []byte("12345678901234567890123456789012") // 32 bytes dummy key
	streamCrypter := &crypter.SIOCrypter{}
	secretService := service.NewSecretDataService(repo, streamCrypter, dummyKey)

	// 4. Initialize Controller & Router
	dataController := controller.NewDataController(secretService, maxUploadBytes)
	gin.SetMode(gin.TestMode) // Suppresses Gin's debug logs during tests
	r := gin.Default()
	r.POST("/secrets", dataController.CreateSecretData)
	r.GET("/secrets/:id", dataController.GetSecretData)
	r.GET("/health", dataController.HealthCheck)

	return r, mr, storageDir
}

// createMultipartRequest builds an upload request. Form fields are written before
// the file part, as the streaming upload handler requires.
func createMultipartRequest(t *testing.T, filename, content, duration, durationType, burnAfterRead string) (*http.Request, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	if duration != "" {
		_ = writer.WriteField("duration", duration)
	}
	if durationType != "" {
		_ = writer.WriteField("duration_type", durationType)
	}
	if burnAfterRead != "" {
		_ = writer.WriteField("burn_after_read", burnAfterRead)
	}

	if filename != "" {
		part, err := writer.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = io.WriteString(part, content)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())

	req, err := http.NewRequest(http.MethodPost, "/secrets", body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	return req, writer.FormDataContentType()
}

func TestCreateSecretData_Success(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	req, _ := createMultipartRequest(t, "top_secret.txt", "This is a very secret message!", "10", "minute", "true")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code, "Expected 201 Created")

	var response map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(t, err)

	assert.NotEmpty(t, response["id"], "Expected an ID to be returned")
	assert.Equal(t, "Secret created successfully", response["message"])
}

func TestCreateSecretData_MissingFile(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	// Omit file
	req, _ := createMultipartRequest(t, "", "", "10", "minute", "true")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	var response map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	assert.Contains(t, response["error"], "File is required")
}

func TestCreateSecretData_TTLTooLong(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	// 25 hours exceeds the 24-hour maximum
	req, _ := createMultipartRequest(t, "file.txt", "content", "25", "hour", "false")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	var response map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	assert.Contains(t, response["error"], "must not exceed 24 hours")
}

func TestCreateSecretData_InvalidDurationType(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	req, _ := createMultipartRequest(t, "file.txt", "content", "10", "invalid_unit", "false")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateSecretData_BlockedExecutable(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	// Upload dangerous .exe file
	req, _ := createMultipartRequest(t, "malware.exe", "MZ executable payload", "10", "minute", "false")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	var response map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	assert.Contains(t, response["error"], "not allowed for security reasons")
}

func TestGetSecretData_BurnAfterRead(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouter(t)
	defer mockRedis.Close()

	// --- STEP 1: Upload the Data (POST) ---
	originalContent := "This message will self-destruct in 3... 2... 1..."
	reqPost, _ := createMultipartRequest(t, "mission_impossible.txt", originalContent, "10", "minute", "true")

	wPost := httptest.NewRecorder()
	router.ServeHTTP(wPost, reqPost)

	assert.Equal(t, http.StatusCreated, wPost.Code)
	var postResponse map[string]string
	err := json.Unmarshal(wPost.Body.Bytes(), &postResponse)
	assert.NoError(t, err)

	secretID := postResponse["id"]
	assert.NotEmpty(t, secretID)

	// The encrypted file must exist in the isolated storage dir after upload
	encPath := filepath.Join(storageDir, secretID+".enc")
	_, err = os.Stat(encPath)
	require.NoError(t, err, "Encrypted file should exist on disk after upload")

	// --- STEP 2: First Read (GET) - Should Succeed ---
	reqGet1, err := http.NewRequest(http.MethodGet, "/secrets/"+secretID, nil)
	assert.NoError(t, err)

	wGet1 := httptest.NewRecorder()
	router.ServeHTTP(wGet1, reqGet1)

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
	_, err = os.Stat(encPath)
	assert.True(t, os.IsNotExist(err), "Encrypted file should be deleted from disk")
}

func TestGetSecretData_NotFound(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	req, err := http.NewRequest(http.MethodGet, "/secrets/"+uuid.NewString(), nil)
	assert.NoError(t, err)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	var response map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	assert.Equal(t, "Secret not found or has expired", response["error"])
}

func TestGetSecretData_DatabaseFailureReturns500(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)

	// Simulate Redis server shutdown / network failure
	mockRedis.Close()

	req, err := http.NewRequest(http.MethodGet, "/secrets/"+uuid.NewString(), nil)
	assert.NoError(t, err)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Crucial: Must return 500 Internal Server Error, NOT 404 Not Found!
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	var response map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	assert.Equal(t, "Failed to retrieve secret. Please try again later.", response["error"])
}

func TestHealthCheck_Endpoints(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	// 1. Healthy state
	req, _ := http.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)

	// 2. Unhealthy state (Redis down)
	mockRedis.Close()
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req)
	assert.Equal(t, http.StatusServiceUnavailable, w2.Code)
}

// TestGetSecretData_BurnAfterRead_Concurrent fires many simultaneous GETs at one
// burn-after-read secret. Exactly one request may receive the content; every other
// request must get 404, and the secret must be gone from Redis and disk afterwards.
func TestGetSecretData_BurnAfterRead_Concurrent(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouter(t)
	defer mockRedis.Close()

	const content = "only one reader may ever see this"
	reqPost, _ := createMultipartRequest(t, "once.txt", content, "10", "minute", "true")
	wPost := httptest.NewRecorder()
	router.ServeHTTP(wPost, reqPost)
	require.Equal(t, http.StatusCreated, wPost.Code)

	var postResponse map[string]string
	require.NoError(t, json.Unmarshal(wPost.Body.Bytes(), &postResponse))
	secretID := postResponse["id"]

	const readers = 10
	var (
		wg       sync.WaitGroup
		start    = make(chan struct{})
		recorded = make([]*httptest.ResponseRecorder, readers)
	)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/secrets/"+secretID, nil)
			w := httptest.NewRecorder()
			<-start // release all readers at the same moment
			router.ServeHTTP(w, req)
			recorded[i] = w
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, notFoundCount := 0, 0
	for _, w := range recorded {
		switch w.Code {
		case http.StatusOK:
			okCount++
			assert.Equal(t, content, w.Body.String())
		case http.StatusNotFound:
			notFoundCount++
		default:
			t.Errorf("unexpected status %d: %s", w.Code, w.Body.String())
		}
	}
	assert.Equal(t, 1, okCount, "exactly one reader must receive the secret")
	assert.Equal(t, readers-1, notFoundCount, "all other readers must get 404")

	assert.False(t, mockRedis.Exists(secretID), "key should be deleted from Redis")
	_, err := os.Stat(filepath.Join(storageDir, secretID+".enc"))
	assert.True(t, os.IsNotExist(err), "encrypted file should be deleted from disk")
}

// postSecret uploads a request and returns the created secret ID.
func postSecret(t *testing.T, router *gin.Engine, req *http.Request) string {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var response map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	return response["id"]
}

// TestCreateSecretData_SmallTextFileContentType checks that content type detection
// only looks at the bytes actually read, and that FileSize is the real plaintext size.
func TestCreateSecretData_SmallTextFileContentType(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	const content = "hello world"
	req, _ := createMultipartRequest(t, "note.txt", content, "10", "minute", "false")
	id := postSecret(t, router, req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/secrets/"+id, nil))
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain"),
		"got Content-Type %q", w.Header().Get("Content-Type"))
	assert.Equal(t, strconv.Itoa(len(content)), w.Header().Get("Content-Length"))
	assert.Equal(t, content, w.Body.String())
}

// TestCreateSecretData_FieldAfterFileRejected makes sure a field sent after the file
// (for example burn_after_read) is not silently ignored: the upload is rejected and
// nothing is stored.
func TestCreateSecretData_FieldAfterFileRejected(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouter(t)
	defer mockRedis.Close()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "late.txt")
	require.NoError(t, err)
	_, _ = io.WriteString(part, "secret content")
	require.NoError(t, writer.WriteField("burn_after_read", "true"))
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/secrets", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "before the file")
	assert.Empty(t, mockRedis.Keys(), "no secret metadata may be stored")
	entries, err := os.ReadDir(storageDir)
	require.NoError(t, err)
	assert.Empty(t, entries, "no encrypted file may be left on disk")
}

// TestCreateSecretData_LargeUploadWritesNoTempFiles uploads a file bigger than Gin's
// 32 MB in-memory multipart limit and checks that no plaintext temp file is created.
func TestCreateSecretData_LargeUploadWritesNoTempFiles(t *testing.T) {
	tempDir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, tempDir) // os.TempDir() now points at an empty, isolated folder
	}

	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	// Stream a 40 MB body through a pipe so the test doesn't hold it in memory.
	pr, pw := io.Pipe()
	defer pr.Close() // unblocks the writer goroutine if the handler returns early
	writer := multipart.NewWriter(pw)
	go func() {
		_ = writer.WriteField("duration", "10")
		_ = writer.WriteField("duration_type", "minute")
		part, err := writer.CreateFormFile("file", "big.bin")
		if err != nil {
			pw.CloseWithError(err)
			return
		}
		chunk := bytes.Repeat([]byte{0xAB}, 1<<20)
		for i := 0; i < 40; i++ {
			if _, err := part.Write(chunk); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.CloseWithError(writer.Close())
	}()

	req := httptest.NewRequest(http.MethodPost, "/secrets", pr)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	leaked, err := filepath.Glob(filepath.Join(tempDir, "multipart-*"))
	require.NoError(t, err)
	assert.Empty(t, leaked, "plaintext upload must never be spooled to a temp file")
}

// TestCreateSecretData_TooLargeReturns413 checks the upload limit: an oversized body is
// rejected with 413 and the partially written encrypted file is removed.
func TestCreateSecretData_TooLargeReturns413(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouterWithLimit(t, 8<<10) // 8 KB limit
	defer mockRedis.Close()

	oversized := strings.Repeat("x", 64<<10) // 64 KB file
	req, _ := createMultipartRequest(t, "big.txt", oversized, "10", "minute", "false")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
	assert.Empty(t, mockRedis.Keys(), "no secret metadata may be stored")
	entries, err := os.ReadDir(storageDir)
	require.NoError(t, err)
	assert.Empty(t, entries, "partial encrypted file must be removed")
}

// TestCreateSecretData_DeclaredTooLargeRejectedEarly checks that a request whose
// Content-Length is already over the limit is rejected before anything is stored.
func TestCreateSecretData_DeclaredTooLargeRejectedEarly(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouterWithLimit(t, 8<<10)
	defer mockRedis.Close()

	req, _ := createMultipartRequest(t, "small.txt", "tiny", "10", "minute", "false")
	req.ContentLength = 1 << 30 // client declares 1 GB
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	entries, err := os.ReadDir(storageDir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// TestCreateSecretData_TruncatedUploadRejected sends a body that stops in the middle of
// the file part (no closing boundary). The partial upload must not be stored.
func TestCreateSecretData_TruncatedUploadRejected(t *testing.T) {
	router, mockRedis, storageDir := setupTestRouter(t)
	defer mockRedis.Close()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	require.NoError(t, writer.WriteField("duration", "10"))
	part, err := writer.CreateFormFile("file", "cut.txt")
	require.NoError(t, err)
	_, _ = io.WriteString(part, "the first half of a file") // no writer.Close(): body is cut off

	req := httptest.NewRequest(http.MethodPost, "/secrets", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Empty(t, mockRedis.Keys(), "no secret metadata may be stored")
	entries, err := os.ReadDir(storageDir)
	require.NoError(t, err)
	assert.Empty(t, entries, "no encrypted file may be left on disk")
}

// TestCreateSecretData_TextFieldNamedFileRejected: a plain field called "file"
// (no filename) is not an upload.
func TestCreateSecretData_TextFieldNamedFileRejected(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	require.NoError(t, writer.WriteField("file", "not really a file"))
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(http.MethodPost, "/secrets", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "File is required")
	assert.Empty(t, mockRedis.Keys())
}

// TestCreateSecretData_DefaultLifetimeIs24Hours: an upload without duration fields
// gets a 24-hour TTL in Redis.
func TestCreateSecretData_DefaultLifetimeIs24Hours(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	req, _ := createMultipartRequest(t, "file.txt", "content", "", "", "")
	id := postSecret(t, router, req)

	assert.Equal(t, 24*time.Hour, mockRedis.TTL(id))
}

// TestGetSecretData_ServedAsSafeAttachment: an uploaded HTML file must never be
// rendered by the browser on our origin (stored XSS). It is served as a download,
// MIME sniffing is disabled, and any rendering is sandboxed.
func TestGetSecretData_ServedAsSafeAttachment(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	html := "<html><body><script>alert(document.cookie)</script></body></html>"
	req, _ := createMultipartRequest(t, "evil.html", html, "10", "minute", "false")
	id := postSecret(t, router, req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/secrets/"+id, nil))
	require.Equal(t, http.StatusOK, w.Code)

	disposition := w.Header().Get("Content-Disposition")
	assert.True(t, strings.HasPrefix(disposition, "attachment"), "got Content-Disposition %q", disposition)
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
}

// TestGetSecretData_NonASCIIFilenameEncoded: non-ASCII names are encoded per RFC 2231
// instead of being written raw into the header.
func TestGetSecretData_NonASCIIFilenameEncoded(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	req, _ := createMultipartRequest(t, "rapor_şubat.txt", "içerik", "10", "minute", "false")
	id := postSecret(t, router, req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/secrets/"+id, nil))
	require.Equal(t, http.StatusOK, w.Code)

	disposition := w.Header().Get("Content-Disposition")
	_, params, err := mime.ParseMediaType(disposition)
	require.NoError(t, err, "header must be parseable: %q", disposition)
	assert.Contains(t, disposition, "filename*=utf-8''", "non-ASCII name must use RFC 2231 encoding")
	assert.Equal(t, "rapor_şubat.txt", params["filename"])
}

// TestGetSecretData_MalformedIDReturns400: IDs are UUIDs; anything else is rejected
// before it reaches Redis or the file system.
func TestGetSecretData_MalformedIDReturns400(t *testing.T) {
	router, mockRedis, _ := setupTestRouter(t)
	defer mockRedis.Close()

	for _, id := range []string{
		"not-a-uuid",
		"victim.enc",
		"..",
		"{" + uuid.NewString() + "}",
		"urn:uuid:" + uuid.NewString(),
		strings.ToUpper(uuid.NewString()),
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/secrets/"+id, nil))
		assert.Equal(t, http.StatusBadRequest, w.Code, "id %q", id)
	}
}
