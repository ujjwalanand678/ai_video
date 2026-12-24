// Real business-logic handlers (Phase 2, Parts 3–5). These replace the mock
// handlers when the DB and supporting services are configured. The mock
// layer remains the fallback for dev mode without a database.
package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/ctxkey"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/users"
)

// RealHandler serves authenticated user-facing endpoints backed by the
// Postgres repository and the credit/job/storage/billing services.
type RealHandler struct {
	repo    *users.Repository
	credits *services.CreditService
	jobs    *services.JobService
	storage *services.StorageService
	billing *services.BillingService
	redis   *queue.Redis
}

// WithRedis enables idempotency-key protection on job submission.
func (h *RealHandler) WithRedis(rdb *queue.Redis) *RealHandler {
	h.redis = rdb
	return h
}

// NewRealHandler builds the real handler set.
func NewRealHandler(
	repo *users.Repository,
	credits *services.CreditService,
	jobs *services.JobService,
	storage *services.StorageService,
	billing *services.BillingService,
) *RealHandler {
	return &RealHandler{
		repo:    repo,
		credits: credits,
		jobs:    jobs,
		storage: storage,
		billing: billing,
	}
}

func userID(c *gin.Context) string {
	id, _ := c.Get(ctxkey.UserID)
	s, _ := id.(string)
	return s
}

// Profile returns profile metadata + active tier_status (FR-1.3).
func (h *RealHandler) Profile(c *gin.Context) {
	uid := userID(c)

	u, err := h.repo.FindByID(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "user not found",
		})
		return
	}

	tier, err := h.repo.ActiveTier(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to load tier",
		})
		return
	}

	balance, _ := h.repo.GetCredits(c.Request.Context(), uid)

	c.JSON(http.StatusOK, gin.H{
		"id":           u.ID,
		"email":        u.Email,
		"full_name":    u.FullName,
		"avatar_url":   u.AvatarURL,
		"tier_status":  tier,
		"plan":         tier,
		"credits_left": balance,
	})
}

// Credits returns the balance + ledger history (FR-4.3).
func (h *RealHandler) Credits(c *gin.Context) {
	uid := userID(c)

	balance, err := h.repo.GetCredits(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to load credits",
		})
		return
	}

	ledger, err := h.repo.ListLedger(c.Request.Context(), uid, 50, 0)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to load ledger",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"balance": balance,
		"ledger":  ledger,
	})
}

// Invoices returns historical invoice metadata (subscriptions).
func (h *RealHandler) Invoices(c *gin.Context) {
	invoices, err := h.billing.ListInvoices(
		c.Request.Context(),
		userID(c),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to load invoices",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"invoices": invoices,
	})
}

// UploadURL returns a presigned R2 URL (or local dev URL) + storage key.
func (h *RealHandler) UploadURL(c *gin.Context) {
	var body struct {
		FileName    string `json:"file_name"`
		ContentType string `json:"content_type"`
	}

	if err := c.ShouldBindJSON(&body); err != nil || body.FileName == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "file_name is required",
		})
		return
	}

	key := userID(c) + "/" +
		time.Now().UTC().Format("20060102") +
		"/" +
		body.FileName

	uploadURL, key, err := h.storage.UploadURL(
		c.Request.Context(),
		key,
		body.ContentType,
		15*time.Minute,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"url": uploadURL,
		"key": key,
	})
}

// ElementLock registers a reference image for generation (FR-2.4).
func (h *RealHandler) ElementLock(c *gin.Context) {
	var body struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}

	if err := c.ShouldBindJSON(&body); err != nil || body.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "key is required",
		})
		return
	}

	imageURL := "/uploads/" + body.Key

	id, createdAt, err := h.storage.CreateElementLock(
		c.Request.Context(),
		userID(c),
		body.Name,
		imageURL,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":         id,
		"name":       body.Name,
		"image_url":  imageURL,
		"created_at": createdAt.UTC().Format(time.RFC3339),
	})
}

// Generate validates a payload, deducts credits atomically, inserts a QUEUED
// job, pushes it to Redis, and returns 202.
func (h *RealHandler) Generate(c *gin.Context) {
	var body struct {
		Prompt            string         `json:"prompt"`
		NegativePrompt    string         `json:"negative_prompt"`
		Type              string         `json:"type"`
		Model             string         `json:"model"`
		DurationSec       int            `json:"duration_sec"`
		AspectRatio       string         `json:"aspect_ratio"`
		Resolution        string         `json:"resolution"`
		AutoSwitch        *bool          `json:"auto_switch"`
		AllowPaidOverride bool           `json:"allow_paid_override"`
		ProjectID         string         `json:"project_id"`
		WebhookURL        string         `json:"webhook_url"`
		MediaURL          string         `json:"media_url"`
		SourceVideoURL    string         `json:"source_video_url"`
		Settings          map[string]any `json:"settings"`
	}

	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	if strings.TrimSpace(body.Prompt) == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "prompt is required",
		})
		return
	}

	jobType := body.Type
	if jobType == "" {
		jobType = "text_to_video"
	}

	if body.DurationSec <= 0 {
		body.DurationSec = 5
	}

	if body.AspectRatio == "" {
		body.AspectRatio = "16:9"
	}

	// Image-to-video requires a source image.
	// Build settings before using it.
	settings := map[string]any{
		"duration_sec": body.DurationSec,
		"aspect_ratio": body.AspectRatio,
	}

	// Image-to-video requires a source image; video-to-video requires a source video.
	if jobType == "image_to_video" && body.MediaURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "media_url is required for image_to_video",
		})
		return
	}
	if jobType == "video_to_video" && body.SourceVideoURL == "" && body.MediaURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "source_video_url is required for video_to_video",
		})
		return
	}

	if body.Model != "" {
		settings["model"] = body.Model
	}
	if body.Resolution != "" {
		if body.Resolution != "480p" && body.Resolution != "720p" && body.Resolution != "1080p" {
			body.Resolution = "720p"
		}
		settings["resolution"] = body.Resolution
	}
	if body.AutoSwitch != nil {
		settings["auto_switch"] = *body.AutoSwitch
	}
	if body.AllowPaidOverride {
		settings["allow_paid_override"] = true
	}
	if strings.TrimSpace(body.NegativePrompt) != "" {
		settings["negative_prompt"] = strings.TrimSpace(body.NegativePrompt)
	}
	if strings.TrimSpace(body.ProjectID) != "" {
		settings["project_id"] = strings.TrimSpace(body.ProjectID)
	}

	if body.WebhookURL != "" {
		settings["webhook_url"] = body.WebhookURL
	}

	if body.MediaURL != "" {
		if !strings.HasPrefix(body.MediaURL, "/uploads/") {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "media_url must reference an uploaded file",
			})
			return
		}

		settings["media_url"] = body.MediaURL
	}

	if body.SourceVideoURL != "" {
		if !strings.HasPrefix(body.SourceVideoURL, "/uploads/") {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "source_video_url must reference an uploaded file",
			})
			return
		}
		settings["source_video_url"] = body.SourceVideoURL
		if body.MediaURL == "" {
			settings["media_url"] = body.SourceVideoURL
		}
	}

	if len(body.Settings) > 0 {
		for k, v := range body.Settings {
			settings[k] = v
		}
	}

	rawSettings, err := json.Marshal(settings)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to encode generation settings",
		})
		return
	}

	// Credit cost model:
	// 10 credits for a 5-second generation,
	// +2 credits per additional 5 seconds.
	cost := 10 + (body.DurationSec-5)/5*2

	if cost < 10 {
		cost = 10
	}

	uid := userID(c)
	ctx := c.Request.Context()

	// Prevent accidental duplicate submissions when the client sends X-Idempotency-Key.
	if h.redis != nil {
		if idemKey := strings.TrimSpace(c.GetHeader("X-Idempotency-Key")); idemKey != "" {
			redisKey := "idem:gen:" + uid + ":" + idemKey
			ok, sErr := h.redis.Client.SetNX(ctx, redisKey, "1", 60*time.Second).Result()
			if sErr == nil && !ok {
				c.JSON(http.StatusConflict, gin.H{"error": "duplicate generation request ignored (idempotency key already used)"})
				return
			}
		}
	}

	optimizer := services.NewPromptOptimizer()
	optimizedPrompt := optimizer.Optimize(body.Prompt)

	job, err := h.jobs.CreateJob(
		ctx,
		uid,
		jobType,
		optimizedPrompt,
		cost,
		rawSettings,
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	// Deduct credits atomically.
	if err := h.credits.Deduct(
		ctx,
		uid,
		cost,
		job.ID,
		"VIDEO_GEN_"+jobType,
	); err != nil {

		// Mark the job failed so no orphaned QUEUED row remains.
		_ = h.jobs.MarkFailed(
			ctx,
			job.ID,
			"insufficient credits",
		)

		if errors.Is(err, services.ErrInsufficientCredits) {
			c.JSON(http.StatusPaymentRequired, gin.H{
				"error": "insufficient credits",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to deduct credits",
		})
		return
	}

	// Enqueue the job into Redis.
	if err := h.jobs.Enqueue(ctx, job); err != nil {

		// Refund the deduction and fail the job.
		_ = h.jobs.MarkFailed(
			ctx,
			job.ID,
			err.Error(),
		)

		_ = h.credits.Refund(
			ctx,
			uid,
			cost,
			job.ID,
			"REFUND_ENQUEUE_FAIL",
		)

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to enqueue job",
		})
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"job_id":       job.ID,
		"status":       "QUEUED",
		"credits_cost": cost,
	})
}

// GetJob returns the caller's job status.
func (h *RealHandler) GetJob(c *gin.Context) {
	job, err := h.jobs.GetJob(
		c.Request.Context(),
		userID(c),
		c.Param("job_id"),
	)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "job not found",
		})
		return
	}

	c.JSON(http.StatusOK, job)
}

// CancelJob cancels a QUEUED job and refunds its credits.
func (h *RealHandler) CancelJob(c *gin.Context) {
	uid := userID(c)
	ctx := c.Request.Context()

	job, err := h.jobs.CancelJob(
		ctx,
		uid,
		c.Param("job_id"),
	)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrJobNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": "job not found",
			})

		case errors.Is(err, services.ErrJobNotCancellable):
			c.JSON(http.StatusConflict, gin.H{
				"error": "only queued jobs can be cancelled",
			})

		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to cancel job",
			})
		}

		return
	}

	if err := h.credits.Refund(
		ctx,
		uid,
		job.CreditsCost,
		job.ID,
		"REFUND_CANCEL",
	); err != nil {

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "job cancelled but refund failed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"job_id":  job.ID,
		"status":  "CANCELLED",
		"message": "Job cancelled. Credits refunded to your balance.",
	})
}

// ListVideos returns the paginated video library.
func (h *RealHandler) ListVideos(c *gin.Context) {
	items, total, err := h.jobs.ListVideos(
		c.Request.Context(),
		userID(c),
		c.Query("page"),
		c.Query("limit"),
		c.Query("sort"),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to list videos",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": items,
		"pagination": gin.H{
			"page":  c.Query("page"),
			"limit": c.Query("limit"),
			"total": total,
		},
	})
}

// CreditPackage creates a checkout session (Stripe → Razorpay → mock).
func (h *RealHandler) CreditPackage(c *gin.Context) {
	var body struct {
		PackageID string `json:"package_id"`
	}

	if err := c.ShouldBindJSON(&body); err != nil || body.PackageID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "package_id is required",
		})
		return
	}

	sess, err := h.billing.CreateCheckoutSession(
		c.Request.Context(),
		userID(c),
		body.PackageID,
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, sess)
}
