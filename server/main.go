package main

import (
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	"go_temp_vault/internal/utils/cryption"
	"go_temp_vault/internal/worker"
	"log"
	"os"
	"strconv"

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

	// 2. Strategy Selection
	// We choose Base64 strategy here. Changing to Hex is just one line change.
	crypterStrategy := &cryption.Base64Crypter{}

	// 3. Service Layer (Business Logic)
	// Injecting Repository and Crypter Strategy into the Service
	secretService := service.NewSecretDataService(repo, crypterStrategy, masterKey)

	// 4. Interface Layer (HTTP Controller)
	// Injecting Service into the Controller
	dataController := controller.NewDataController(secretService)

	router := gin.Default()

	// Set Gin to release mode:
	// gin.SetMode(gin.ReleaseMode)

	router.POST("/api/v1/secret", dataController.CreateSecretData)
	router.GET("/api/v1/secret/:id", dataController.GetSecretData)

	router.Run(":8080")
}
