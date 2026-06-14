package main

import (
	"context"
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	crypter "go_temp_vault/internal/utils/cryption"
	"go_temp_vault/internal/worker"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func main() {

	// 1. Configuration and Initialization
	if err := godotenv.Load(); err != nil {
		log.Fatalf("Error loading .env file: %v", err)
	}

	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "localhost:6379" // Default to localhost if not set
	}

	masterKeyStr := os.Getenv("MASTER_KEY")

	if len(masterKeyStr) != 32 {
		log.Fatal("MASTER_KEY environment variable must be exactly 32 bytes")
	}
	masterKey := []byte(masterKeyStr)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080" // Default to port 8080 if not set
	}

	redisPassword := os.Getenv("REDIS_PASSWORD")

	redisDBStr := os.Getenv("REDIS_DB")
	redisDB := 0
	if redisDBStr != "" {
		if parsedDB, err := strconv.Atoi(redisDBStr); err == nil {
			redisDB = parsedDB
		} else {
			log.Fatalf("Invalid REDIS_DB format, must be an integer: %v", err)
		}
	}

	// Initialize Redis Repository
	repo, err := repository.NewRedisRepository(redisURL, redisPassword, redisDB)

	if err != nil {
		log.Fatalf("Failed to connect Redis: %v", err)
	}

	// Start background worker for expiration cleanup
	worker.StartExpirationListener(repo.GetClient())

	// Strategy Selection
	crypterStrategy := &crypter.SIOCrypter{}

	// Injecting Repository and Crypter Strategy into the Service
	secretService := service.NewSecretDataService(repo, crypterStrategy, masterKey)

	// Injecting Service into the Controller
	dataController := controller.NewDataController(secretService)

	router := gin.Default()

	// Set Gin to release mode:
	// gin.SetMode(gin.ReleaseMode)

	router.POST("/api/v1/secrets", dataController.CreateSecretData)
	router.GET("/api/v1/secrets/:id", dataController.GetSecretData)
	// Healthcheck endpoint
	router.GET("/health", dataController.HealthCheck)

	srv := &http.Server{
		Addr:    ":" + port,
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		log.Printf("Server starting on port %s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	// Wait for interrupt signal (Ctrl+C or SIGTERM)
	quit := make(chan os.Signal, 1)

	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")

	// Give in-flight requests 5 seconds to complete
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exited cleanly")
}
