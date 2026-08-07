// Package handlers contains HTTP handlers for the API Gateway.
//
// Part 2 (Phase 2): API Mock Layer. Every endpoint in implementation_plan.md
// §3 (Unified API Gateway Contract) is registered and returns spec-conformant
// canned JSON so frontend developers are unblocked before real logic lands in
// later Phase 2 parts. WebSocket upgrades are deferred to Part 4.
package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// MOCK constants shared by the mock layer and the frontend.
const (
	MockJWTToken   = "mock.jwt.token.dev-only"
	MockUserID     = "user_mock_001"
	MockTier       = "free"
	MockJobID      = "6959f3b1-0b5f-4b09-9d7c-5a3e2c1d0f42"
	MockVideoID    = "vid_001"
	MockMediaKey   = "user/abc.mp4"
	MockWebhookSig = "mock-hmac-sha256-signature"
)

// RegisterHandler sells a spec-conformant user to third-party developers
// probing with random emails (dev-only safety helper).
func RegisterHandler(c *gin.Context) {
	var body struct {
		Email string `json:"email"`
		Name  string `json:"full_name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if body.Email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email is required"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":             MockUserID,
		"email":          body.Email,
		"full_name":      body.Name,
		"credit_balance": 50,
		"message":        "Registration successful. 50 free credits granted.",
	})
}

// LoginHandler returns a fixed JWT to unblock authenticated frontend flows.
func LoginHandler(c *gin.Context) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if body.Email == "" || body.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":      MockJWTToken,
		"token_type": "Bearer",
		"expires_in": 3600,
		"user": gin.H{
			"id":             MockUserID,
			"email":          body.Email,
			"tier_status":    MockTier,
			"credit_balance": 50,
		},
	})
}

// GoogleAuthHandler is a stub for Google OAuth token exchange.
// Real OAuth validation lands in Part 3 (auth routes).
func GoogleAuthHandler(c *gin.Context) {
	var body struct {
		IDToken string `json:"id_token"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.IDToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id_token is required"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":      MockJWTToken,
		"token_type": "Bearer",
		"expires_in": 3600,
		"user": gin.H{
			"id":          MockUserID,
			"email":       "google.user@example.com",
			"full_name":   "Google User",
			"tier_status": MockTier,
		},
	})
}

// ResetPasswordHandler acknowledges a reset request. In mock it always
// returns 200 (no email is actually sent).
func ResetPasswordHandler(c *gin.Context) {
	var body struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email is required"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "If that email exists, a password reset link has been sent.",
	})
}

// GetProfileHandler returns the authenticated user's profile + tier.
func GetProfileHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"id":           MockUserID,
		"email":        "mock.user@example.com",
		"full_name":    "Mock User",
		"avatar_url":   "",
		"tier_status":  "free",
		"plan":         "free",
		"credits_left": 50,
	})
}

// GetCreditsHandler returns mock credit balance + ledger logs.
func GetCreditsHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"balance": 50,
		"ledger": []gin.H{
			{
				"id":        "ledger_001",
				"amount":    50,
				"reason":    "SIGNUP_BONUS",
				"created_at": time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339),
			},
		},
	})
}

// GetInvoicesHandler returns mock Stripe/Razorpay invoice metadata.
func GetInvoicesHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"invoices": []gin.H{
			{
				"id":             "in_001",
				"provider":       "stripe",
				"amount":         990,
				"currency":       "usd",
				"status":         "paid",
				"created_at":     time.Now().Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339),
			},
			{
				"id":             "in_002",
				"provider":       "razorpay",
				"amount":         49900,
				"currency":       "inr",
				"status":         "paid",
				"created_at":     time.Now().Add(-2 * 24 * time.Hour).UTC().Format(time.RFC3339),
			},
		},
	})
}

// CreateCreditPackageHandler initiates a mock checkout session.
func CreateCreditPackageHandler(c *gin.Context) {
	var body struct {
		PackageID string `json:"package_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.PackageID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "package_id is required"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"checkout_url": "https://checkout.stripe.com/mock/cs_test_mock",
		"session_id":   "cs_test_mock",
	})
}

// UploadURLHandler returns a mock pre-signed R2 upload URL.
func UploadURLHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"url": "https://mock-r2-upload.example.com/" + MockMediaKey + "?X-Amz-Signature=mock",
		"key": MockMediaKey,
	})
}

// MediaElementLockHandler returns the uploaded reference image URL.
func MediaElementLockHandler(c *gin.Context) {
	var body struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":          "el_001",
		"name":        body.Name,
		"image_url":   "https://mock-r2-cdn.example.com/" + body.Key,
		"created_at":  time.Now().UTC().Format(time.RFC3339),
	})
}

// GenerateVideoHandler validates a generation payload and returns 202
// with a mock queued job.
func GenerateVideoHandler(c *gin.Context) {
	var body struct {
		Prompt         string `json:"prompt"`
		Model          string `json:"model"`
		DurationSec    int    `json:"duration_sec"`
		AspectRatio    string `json:"aspect_ratio"`
		WebhookURL     string `json:"webhook_url"`
		WebhookRetries int    `json:"webhook_retry_count"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if body.Prompt == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "prompt is required"})
		return
	}
	if body.Model == "" {
		body.Model = "kling-3.0-standard"
	}
	if body.AspectRatio == "" {
		body.AspectRatio = "16:9"
	}
	if body.DurationSec == 0 {
		body.DurationSec = 5
	}

	// TODO(phase2-part6): deduct credits, write jobs row, push to video_jobs,
	// and return the real job ID.
	c.JSON(http.StatusAccepted, gin.H{
		"job_id":       MockJobID,
		"status":       "QUEUED",
		"credits_cost": 10,
	})
}

// GenerateWebhookHandler acknowledges a webhook delivery from a worker.
// HMAC signature verification lands with the real webhook engine (Part 6).
func GenerateWebhookHandler(c *gin.Context) {
	var body map[string]any
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "acknowledged",
		"job_id":  body["job_id"],
		"message": "Webhook received. Deduplication is performed on job_id.",
	})
}

// GetJobHandler returns a mock job status for the requested job ID.
func GetJobHandler(c *gin.Context) {
	jobID := c.Param("job_id")

	status := "QUEUED"
	if jobID == MockJobID {
		status = "PROCESSING"
	}

	c.JSON(http.StatusOK, gin.H{
		"job_id":     jobID,
		"status":     status,
		"type":       "text_to_video",
		"progress":   45,
		"created_at": time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339),
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	})
}

// CancelJobHandler marks the requested job as cancelled (mock).
func CancelJobHandler(c *gin.Context) {
	jobID := c.Param("job_id")

	c.JSON(http.StatusOK, gin.H{
		"job_id":  jobID,
		"status":  "CANCELLED",
		"message": "Job cancelled. Credits refunded to your balance.",
	})
}

// ListVideosHandler returns a paginated mock video library.
// Query params follow the spec: page (default 1), limit (default 20, max 100).
func ListVideosHandler(c *gin.Context) {
	page := 1
	limit := 20

	if v := c.Query("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data": []gin.H{
			{
				"id":         MockVideoID,
				"title":      "Neon city drone shot",
				"prompt":     "a cinematic drone shot over a neon city at night",
				"created_at": time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339),
				"thumb_url":  "https://r2-cdn.example.com/thumbs/" + MockVideoID + ".jpg",
			},
		},
		"pagination": gin.H{
			"page":  page,
			"limit": limit,
			"total": 147,
		},
	})
}

// AdminMetricsHandler returns mock Prometheus request metrics.
func AdminMetricsHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"http_requests_total": 142,
		"http_request_duration_seconds": gin.H{
			"mean":   0.042,
			"p95":    0.181,
			"p99":    0.310,
		},
		"active_websocket_connections": 12,
	})
}

// AdminQueuesHandler returns current Redis queue sizes (mock values).
func AdminQueuesHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"video_jobs":  3,
		"media_jobs":  1,
		"failed_jobs": 0,
	})
}