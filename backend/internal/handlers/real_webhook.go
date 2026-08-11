package handlers

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/webhook"
)

// RealWebhookHandler handles worker -> API Gateway webhook notifications
// and updates PostgreSQL job status and Redis Pub/Sub events.
type RealWebhookHandler struct {
	jobs *services.JobService
	rdb  *queue.Redis
}

// NewRealWebhookHandler creates a real webhook handler instance.
func NewRealWebhookHandler(jobs *services.JobService, rdb *queue.Redis) *RealWebhookHandler {
	return &RealWebhookHandler{
		jobs: jobs,
		rdb:  rdb,
	}
}

// Handle processes incoming worker webhook notifications.
func (h *RealWebhookHandler) Handle(c *gin.Context) {
	var payload webhook.Payload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid webhook payload"})
		return
	}

	if payload.JobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job_id is required"})
		return
	}

	ctx := c.Request.Context()

	if payload.Status == "COMPLETED" {
		if h.jobs != nil {
			err := h.jobs.CompleteWithVideo(
				ctx,
				payload.JobID,
				payload.UserID,
				payload.VideoURL,
				payload.PosterURL,
				payload.ProviderUsed,
				payload.DurationMS,
				payload.AspectRatio,
			)
			if err != nil {
				log.Printf("[webhook] failed to complete job %s in DB: %v", payload.JobID, err)
			}
		}

		if h.rdb != nil {
			eventPayload, _ := json.Marshal(map[string]any{
				"type":       "job.completed",
				"job_id":     payload.JobID,
				"progress":   100,
				"result_url": payload.VideoURL,
			})
			_ = h.rdb.PublishJobEvent(ctx, string(eventPayload))
		}
	} else if payload.Status == "FAILED" {
		if h.jobs != nil {
			_ = h.jobs.MarkFailed(ctx, payload.JobID, payload.ErrorMessage)
		}

		if h.rdb != nil {
			eventPayload, _ := json.Marshal(map[string]any{
				"type":          "job.failed",
				"job_id":        payload.JobID,
				"progress":      0,
				"error_message": payload.ErrorMessage,
			})
			_ = h.rdb.PublishJobEvent(ctx, string(eventPayload))
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "acknowledged",
		"job_id": payload.JobID,
	})
}
