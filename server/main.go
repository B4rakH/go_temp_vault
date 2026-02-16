package main

import (
	"go_temp_vault/internal/controller"
	"go_temp_vault/internal/repository"
	"go_temp_vault/internal/service"
	"go_temp_vault/internal/utils/cryption"

	"github.com/gin-gonic/gin"
)

func main() {

	redisRepo, err := repository.NewRedisRepository("localhost:6379", "", 0)

	if err != nil {
		panic(err)
	}

	crypter := &cryption.Base64Crypter{}

	dataService := service.NewSecretDataService(redisRepo, crypter)

	dataController := controller.NewDataController(dataService)

	router := gin.Default()

	// Set Gin to release mode:
	// gin.SetMode(gin.ReleaseMode)

	router.POST("/api/v1/secret", dataController.CreateSecretData)
	router.GET("/api/v1/secret/:id", dataController.GetSecretData)

	router.Run(":8080")
}
