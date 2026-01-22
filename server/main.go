package main

import (
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"

	"github.com/gin-gonic/gin"
)

func main() {
	redisClient := repository.NewRedisClient("localhost:6379", "", 0)

	redisRepo := repository.NewRedisRepository(redisClient)

	dataService := service.NewSecretDataService(redisRepo)

	dataController := controller.NewDataController(dataService)

	router := gin.Default()

	// Set Gin to release mode:
	// gin.SetMode(gin.ReleaseMode)

	router.POST("/secrets", dataController.CreateSecretData)
	router.GET("/secrets/:id", dataController.GetSecretData)

	router.Run(":8080")
}
