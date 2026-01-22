package controller

import (
	"go_temp_vault/internal/model"
	"go_temp_vault/internal/service"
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
func (controller *DataController) CreateSecretData(ctx *gin.Context) {
	var secretData model.SecretData

	if err := ctx.ShouldBindJSON(&secretData); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	secretID, err := controller.service.CreateSecretData(ctx.Request.Context(), &secretData)
	if err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	ctx.JSON(http.StatusCreated, gin.H{"id": secretID})
}

// GET: /secrets/:id
func (controller *DataController) GetSecretData(ctx *gin.Context) {
	secretID := ctx.Param("id")

	secretData, err := controller.service.GetSecretData(ctx.Request.Context(), secretID)

	if err != nil {
		ctx.JSON(http.StatusNotFound, gin.H{"error": "Secret not found or has expired"})
		return
	}

	ctx.JSON(http.StatusOK, secretData)
}
