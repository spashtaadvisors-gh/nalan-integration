package main

import (
	"embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed admin.html
var adminFiles embed.FS

func serveAdminPage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	content, err := adminFiles.ReadFile("admin.html")
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", content)
}
