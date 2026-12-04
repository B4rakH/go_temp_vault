package main

import (
	"context"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	crypter "go_temp_vault/internal/utils/cryption"
	"go_temp_vault/internal/worker"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
)

func main() {

	// 1. Configuration: read and validate all environment variables in one place
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	// Initialize Redis Repository
	repo, err := repository.NewRedisRepository(cfg.RedisURL, cfg.RedisPassword, cfg.RedisDB, cfg.StoragePath)

	if err != nil {
		log.Fatalf("Failed to connect Redis: %v", err)
	}

	// Start background workers
	worker.StartExpirationListener(repo.GetClient(), cfg.StoragePath)

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers() // Cancel worker at the end of the main function
	worker.StartOrphanCleaner(workerCtx, repo.GetClient(), cfg.StoragePath)

	// Strategy Selection
	crypterStrategy := &crypter.SIOCrypter{}

	// Injecting Repository and Crypter Strategy into the Service
	secretService := service.NewSecretDataService(repo, crypterStrategy, cfg.MasterKey)

	// Injecting Service into the Controller
	dataController := controller.NewDataController(secretService, config.MaxRequestBodySize)

	router := gin.Default()

	// Set Gin to release mode:
	// gin.SetMode(gin.ReleaseMode)

	router.POST("/api/v1/secrets", dataController.CreateSecretData)
	router.GET("/api/v1/secrets/:id", dataController.GetSecretData)
	// Healthcheck endpoint
	router.GET("/health", dataController.HealthCheck)

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		log.Printf("Server starting on port %s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	// Wait for interrupt signal (Ctrl+C or SIGTERM)
	quit := make(chan os.Signal, 1)

	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down server...")

	// Cancel background workers
	cancelWorkers()

	// Give in-flight requests 5 seconds to complete
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exited cleanly")
}
