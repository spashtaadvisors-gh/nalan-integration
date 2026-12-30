package main

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type api struct {
	db           *gorm.DB
	eventHandler http.HandlerFunc
}

func newRouter(service api) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/healthz", service.health)
	if service.eventHandler != nil {
		router.POST("/api/events", gin.WrapF(service.eventHandler))
	}
	return router
}

func (service api) health(context *gin.Context) {
	if err := service.db.WithContext(context.Request.Context()).Exec("SELECT 1").Error; err != nil {
		log.Printf("health check database query failed: %v", err)
		context.JSON(http.StatusServiceUnavailable, map[string]string{"error": "service unavailable"})
		return
	}
	context.Status(http.StatusNoContent)
}
