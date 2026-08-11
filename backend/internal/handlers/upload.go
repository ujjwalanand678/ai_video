package handlers

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// UploadFileHandler creates a handler function that accepts raw file byte streams
// at PUT /uploads/*key and saves them directly into storage.
func UploadFileHandler(mediaStoragePath string) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := c.Param("key")
		key = strings.TrimPrefix(key, "/")
		if key == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
			return
		}

		targetPath := filepath.Join(mediaStoragePath, "uploads", key)
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to create directory: %v", err)})
			return
		}

		// Enforce 100MB max file limit
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<20)

		out, err := os.Create(targetPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to create file: %v", err)})
			return
		}
		defer out.Close()

		if _, err := io.Copy(out, c.Request.Body); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to save file contents: %v", err)})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status": "success",
			"key":    key,
			"path":   "/uploads/" + key,
		})
	}
}
