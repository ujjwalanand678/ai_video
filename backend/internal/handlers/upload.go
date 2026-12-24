package handlers

import (
	"bufio"
	"errors"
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

		if filepath.IsAbs(key) || strings.Contains(key, "..") || filepath.Clean(key) != key {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid upload key"})
			return
		}
		ext := strings.ToLower(filepath.Ext(key))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" && ext != ".mp4" && ext != ".webm" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "only JPEG, PNG, WebP images and MP4, WebM videos are allowed"})
			return
		}
		base := filepath.Join(mediaStoragePath, "uploads")
		targetPath := filepath.Join(base, key)
		if !strings.HasPrefix(filepath.Clean(targetPath)+string(os.PathSeparator), filepath.Clean(base)+string(os.PathSeparator)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid upload key"})
			return
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to create directory: %v", err)})
			return
		}

		// Enforce 100MB max file limit
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<20)

		body := bufio.NewReader(c.Request.Body)
		header, err := body.Peek(12)
		if err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid image upload"})
			return
		}
		if !isSupportedMedia(ext, header) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "file content does not match a supported image or video format"})
			return
		}
		out, err := os.Create(targetPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("failed to create file: %v", err)})
			return
		}
		defer func() { _ = out.Close() }()

		if _, err := io.Copy(out, body); err != nil {
			_ = os.Remove(targetPath)
			status := http.StatusInternalServerError
			if errors.As(err, new(*http.MaxBytesError)) {
				status = http.StatusRequestEntityTooLarge
			}
			c.JSON(status, gin.H{"error": "failed to save file contents"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status": "success",
			"key":    key,
			"path":   "/uploads/" + key,
		})
	}
}

func isSupportedMedia(ext string, b []byte) bool {
	if ext == ".mp4" {
		return len(b) >= 8 && string(b[4:8]) == "ftyp"
	}
	if ext == ".webm" {
		return len(b) >= 4 && b[0] == 0x1a && b[1] == 0x45 && b[2] == 0xdf && b[3] == 0xa3
	}
	return (len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff) ||
		(len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n") ||
		(len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP")
}
