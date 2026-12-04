package main

import (
	"context"
	"go_temp_vault/internal/config"
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	crypter "go_temp_vault/internal/utils/cryption"
	"go_temp_vault/internal/worker"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
)

func main() {
	// Structured logs (key=value) for the app. Libraries that use the standard
	// "log" package are routed through the same handler.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// 1. Configuration: read and validate all environment variables in one place
	cfg, err := config.Load()
	if err != nil {
		slog.Error("cannot start", "err", err)
		os.Exit(1)
	}

	// Initialize Redis Repository
	repo, err := repository.NewRedisRepository(cfg.RedisURL, cfg.RedisPassword, cfg.RedisDB, cfg.StoragePath)
	if err != nil {
		slog.Error("failed to connect to redis", "addr", cfg.RedisURL, "err", err)
		os.Exit(1)
	}

	// Start background workers; both stop when workerCtx is cancelled
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()
	listenerDone := worker.StartExpirationListener(workerCtx, repo.GetClient(), cfg.StoragePath)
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
		// Clients must send request headers within 10s (protects against Slowloris).
		ReadHeaderTimeout: 10 * time.Second,
		// Idle keep-alive connections are closed after 2 minutes.
		IdleTimeout: 120 * time.Second,
		// No ReadTimeout/WriteTimeout: uploads and downloads of up to 5 GB are legitimate
		// and can take a long time on slow connections.
	}

	// Start server in a goroutine
	go func() {
		slog.Info("server starting", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal (Ctrl+C or SIGTERM)
	quit := make(chan os.Signal, 1)

	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server")

	// Stop accepting requests and give in-flight requests 5 seconds to complete
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shut down", "err", err)
	}

	// Then stop the background workers and wait for the expiration listener
	cancelWorkers()
	<-listenerDone

	slog.Info("server exited cleanly")
}
