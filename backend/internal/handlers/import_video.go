package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

const maxImportVideoBytes = 100 << 20 // 100 MB

// ImportVideoHandler lets authenticated users import an externally generated
// video (e.g., downloaded from Google Flow) straight into their NEXA Library
// with zero credit cost.
func ImportVideoHandler(db *database.DB, mediaStoragePath string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if mediaStoragePath == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "media storage path not configured"})
			return
		}

		uid := userID(c)
		if uid == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxImportVideoBytes+(1<<20))
		if err := c.Request.ParseMultipartForm(16 << 20); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video file must be 100 MB or smaller"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid multipart upload"})
			return
		}

		fileHeader, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "video file is required"})
			return
		}
		if fileHeader.Size <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "video file is empty"})
			return
		}
		if fileHeader.Size > maxImportVideoBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "video file must be 100 MB or smaller"})
			return
		}

		ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
		if ext != ".mp4" && ext != ".webm" && ext != ".mov" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "only MP4, WebM, and MOV videos are allowed"})
			return
		}

		prompt := strings.TrimSpace(c.PostForm("prompt"))
		if prompt == "" {
			base := strings.TrimSuffix(filepath.Base(fileHeader.Filename), filepath.Ext(fileHeader.Filename))
			prompt = strings.TrimSpace(strings.ReplaceAll(base, "_", " "))
			if prompt == "" {
				prompt = "Imported from Google Flow"
			}
		}

		aspect := strings.TrimSpace(c.PostForm("aspect_ratio"))
		if aspect != "16:9" && aspect != "9:16" && aspect != "1:1" {
			aspect = "16:9"
		}

		provider := strings.TrimSpace(c.PostForm("source"))
		switch provider {
		case "", "google-flow":
			provider = "google-flow/imported"
		default:
			provider = "imported/local"
		}

		src, err := fileHeader.Open()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read uploaded video"})
			return
		}
		defer src.Close()

		// Validate container magic bytes before writing the file.
		header := make([]byte, 12)
		n, err := io.ReadFull(src, header)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid video upload"})
			return
		}
		if !isSupportedVideoHeader(header[:n]) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "file content is not a supported MP4/MOV/WebM video"})
			return
		}

		suffix, err := randomHex(8)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate file ID"})
			return
		}
		fileStem := fmt.Sprintf("flow_%d_%s", time.Now().UTC().Unix(), suffix)

		processedDir := filepath.Join(mediaStoragePath, "processed")
		postersDir := filepath.Join(mediaStoragePath, "posters")
		if err := os.MkdirAll(processedDir, 0o755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create video directory"})
			return
		}
		if err := os.MkdirAll(postersDir, 0o755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create poster directory"})
			return
		}

		videoPath := filepath.Join(processedDir, fileStem+ext)
		out, err := os.Create(videoPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save video file"})
			return
		}
		if _, err := out.Write(header[:n]); err != nil {
			_ = out.Close()
			_ = os.Remove(videoPath)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to write video file"})
			return
		}
		if _, err := io.Copy(out, src); err != nil {
			_ = out.Close()
			_ = os.Remove(videoPath)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to copy video contents"})
			return
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(videoPath)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to finalize video file"})
			return
		}

		ctx := c.Request.Context()
		durationMS, err := worker.FFProbeDuration(ctx, videoPath)
		if err != nil || durationMS <= 0 {
			durationMS = 5000
		}

		posterURL := ""
		posterPath := filepath.Join(postersDir, fileStem+".jpg")
		if pErr := worker.RunFFmpeg(ctx, 20*time.Second,
			"-y", "-i", videoPath, "-ss", "0.5", "-frames:v", "1", posterPath,
		); pErr != nil {
			// Fallback to first frame for very short clips.
			if pErr2 := worker.RunFFmpeg(ctx, 20*time.Second,
				"-y", "-i", videoPath, "-frames:v", "1", posterPath,
			); pErr2 == nil {
				posterURL = "/media/posters/" + fileStem + ".jpg"
			}
		} else {
			posterURL = "/media/posters/" + fileStem + ".jpg"
		}

		videoURL := "/media/processed/" + fileStem + ext
		settingsJSON, _ := json.Marshal(map[string]any{
			"source":            provider,
			"original_filename": filepath.Base(fileHeader.Filename),
			"aspect_ratio":      aspect,
		})

		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			_ = os.Remove(videoPath)
			if posterURL != "" {
				_ = os.Remove(posterPath)
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start database transaction"})
			return
		}
		defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

		var jobID string
		err = tx.QueryRow(ctx, `
			INSERT INTO jobs (user_id, type, status, progress, credits_cost, prompt, settings)
			VALUES ($1, 'video_edit', 'COMPLETED', 100, 0, $2, $3)
			RETURNING id::text`,
			uid, prompt, settingsJSON,
		).Scan(&jobID)
		if err != nil {
			_ = os.Remove(videoPath)
			if posterURL != "" {
				_ = os.Remove(posterPath)
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record imported job"})
			return
		}

		var videoID string
		var createdAt time.Time
		err = tx.QueryRow(ctx, `
			INSERT INTO videos (user_id, job_id, video_url, poster_url, duration, aspect_ratio, provider_used)
			VALUES ($1, $2::uuid, $3, $4, $5, $6, $7)
			RETURNING id::text, created_at`,
			uid, jobID, videoURL, posterURL, durationMS, aspect, provider,
		).Scan(&videoID, &createdAt)
		if err != nil {
			_ = os.Remove(videoPath)
			if posterURL != "" {
				_ = os.Remove(posterPath)
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save imported video"})
			return
		}

		if err := tx.Commit(ctx); err != nil {
			_ = os.Remove(videoPath)
			if posterURL != "" {
				_ = os.Remove(posterPath)
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to commit imported video"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"id":            videoID,
			"job_id":        jobID,
			"video_url":     videoURL,
			"poster_url":    posterURL,
			"duration":      durationMS,
			"aspect_ratio":  aspect,
			"provider_used": provider,
			"prompt":        prompt,
			"created_at":    createdAt.UTC().Format(time.RFC3339),
		})
	}
}

func isSupportedVideoHeader(b []byte) bool {
	if len(b) >= 8 {
		boxType := string(b[4:8])
		switch boxType {
		case "ftyp", "mdat", "moov", "wide", "free", "pnot":
			return true
		}
	}
	// WebM / Matroska EBML magic bytes
	return len(b) >= 4 && b[0] == 0x1a && b[1] == 0x45 && b[2] == 0xdf && b[3] == 0xa3
}

func randomHex(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
