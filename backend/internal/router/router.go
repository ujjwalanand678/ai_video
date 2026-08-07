// Package router wires the API Gateway HTTP routes.
//
// Phase 2:
//   - Part 2: registered every endpoint in implementation_plan.md §3 to the
//     mock handlers (frontend unblocked).
//   - Part 3: real auth handlers (bcrypt + RS256 JWT) are wired when a DB and
//     JWT keys are configured; otherwise the router falls back to mock auth.
//   - WebSocket upgrade is a Phase 4 task and returns 501.
package router

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/auth"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/handlers"
	"github.com/ujjwalanand678/ai_video/backend/internal/middleware"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/users"
)

// Dependencies carries the runtime services the router needs to assemble
// either the real stack (DB + TokenManager + Google client ID + queue +
// storage/billing configs) or the mock stack when those are absent.
type Dependencies struct {
	DB             *database.DB
	Redis          *queue.Redis
	TokenManager   *auth.TokenManager
	GoogleClientID string
	WebhookSecret  string

	StorageConfig services.StorageConfig
	BillingConfig services.BillingConfig
}

// New builds the Gin engine with all registered routes and middleware.
func New(deps Dependencies) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	// Health check (infra)
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// --- Auth handlers: real or mock? ------------------------------------
	var registerH gin.HandlerFunc = handlers.RegisterHandler
	var loginH gin.HandlerFunc = handlers.LoginHandler
	var googleH gin.HandlerFunc = handlers.GoogleAuthHandler
	var resetH gin.HandlerFunc = handlers.ResetPasswordHandler

	authMode := "mock"
	authMiddleware := middleware.MockAuth()

	// Placeholder handlers; overridden below when the real stack is available.
	var (
		profileH     gin.HandlerFunc = handlers.GetProfileHandler
		creditsH     gin.HandlerFunc = handlers.GetCreditsHandler
		invoicesH    gin.HandlerFunc = handlers.GetInvoicesHandler
		packageH     gin.HandlerFunc = handlers.CreateCreditPackageHandler
		uploadH      gin.HandlerFunc = handlers.UploadURLHandler
		elementLockH gin.HandlerFunc = handlers.MediaElementLockHandler
		generateH    gin.HandlerFunc = handlers.GenerateVideoHandler
		getJobH      gin.HandlerFunc = handlers.GetJobHandler
		cancelJobH   gin.HandlerFunc = handlers.CancelJobHandler
		listVideosH  gin.HandlerFunc = handlers.ListVideosHandler
	)
	var bwh *handlers.BillingWebhookHandler

	if deps.DB != nil && deps.TokenManager != nil {
		repo := users.New(deps.DB.Pool)
		ah := handlers.NewAuthHandler(repo, deps.TokenManager, deps.GoogleClientID)
		registerH = ah.Register
		loginH = ah.Login
		googleH = ah.GoogleAuth
		resetH = ah.ResetPassword
		authMiddleware = middleware.JWTAuth(deps.TokenManager)
		authMode = "real"

		// Services + real handlers (Parts 4–5). Redis is required for job
		// enqueueing; storage/billing degrade to their internal fallbacks.
		credits := services.NewCreditService(deps.DB.Pool)
		jobs := services.NewJobService(deps.DB.Pool, deps.Redis)
		storage := services.NewStorageService(deps.StorageConfig).WithElementLocks(deps.DB.Pool)
		billing := services.NewBillingService(deps.BillingConfig, deps.DB.Pool)
		payments := services.NewPaymentService(deps.DB.Pool)
		rh := handlers.NewRealHandler(repo, credits, jobs, storage, billing)
		bwh = handlers.NewBillingWebhookHandler(payments, deps.BillingConfig.StripeWebhook, deps.BillingConfig.RazorpayWebhook)

		profileH = rh.Profile
		creditsH = rh.Credits
		invoicesH = rh.Invoices
		packageH = rh.CreditPackage
		uploadH = rh.UploadURL
		elementLockH = rh.ElementLock
		generateH = rh.Generate
		getJobH = rh.GetJob
		cancelJobH = rh.CancelJob
		listVideosH = rh.ListVideos
	}

	api := r.Group("/api/v1")

	// --- Auth (public, rate limited per IP) ---
	auth := api.Group("/auth")
	{
		auth.POST("/register", middleware.RateLimiter(deps.Redis, 5, time.Minute, middleware.KeyByIP), registerH)
		auth.POST("/login", middleware.RateLimiter(deps.Redis, 5, time.Minute, middleware.KeyByIP), loginH)
		auth.POST("/google", middleware.RateLimiter(deps.Redis, 5, time.Minute, middleware.KeyByIP), googleH)
		auth.POST("/reset-password", middleware.RateLimiter(deps.Redis, 5, time.Minute, middleware.KeyByIP), resetH)
	}

	// --- Payment provider webhooks (signature-authenticated, no JWT) ---
	if deps.DB != nil && bwh != nil {
		api.POST("/billing/webhooks/stripe", bwh.StripeWebhookHandler)
		api.POST("/billing/webhooks/razorpay", bwh.RazorpayWebhookHandler)
	}

	// --- User & credits (JWT) ---
	user := api.Group("/user", authMiddleware)
	{
		user.GET("/profile", profileH)
		user.GET("/credits", creditsH)
		user.GET("/invoices", invoicesH)
	}

	// --- Credit packages (JWT) ---
	api.POST("/credit-packages", authMiddleware, packageH)

	// --- Media (JWT) ---
	media := api.Group("/media", authMiddleware)
	{
		media.POST("/upload-url", uploadH)
		media.POST("/element-lock", elementLockH)
	}

	// --- Video generation & jobs (JWT + per-user rate limit) ---
	api.POST("/video/generate", authMiddleware, middleware.RateLimiter(deps.Redis, 10, time.Minute, middleware.KeyByUser), generateH)
	// Worker → gateway callback, HMAC-SHA256 signed (plan §3.1)
	api.POST("/video/generate-webhook", middleware.VerifyWebhookHMAC(deps.WebhookSecret), handlers.GenerateWebhookHandler)

	jobs := api.Group("/jobs", authMiddleware)
	{
		jobs.GET("/:job_id", getJobH)
		jobs.DELETE("/:job_id", cancelJobH)
		// WebSocket upgrade — Phase 4 task, not part of the mock layer.
		jobs.GET("/ws", func(c *gin.Context) {
			c.JSON(http.StatusNotImplemented, gin.H{"error": "WebSocket endpoint not implemented in mock layer (Phase 4 task)"})
		})
	}

	api.GET("/videos", authMiddleware, listVideosH)

	// --- Admin (JWT + admin role) ---
	admin := api.Group("/admin", authMiddleware, middleware.MockAdminOnly())
	{
		admin.GET("/metrics", handlers.AdminMetricsHandler)
		admin.GET("/queues", handlers.AdminQueuesHandler)
	}

	r.GET("/debug/mode", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"auth_mode": authMode})
	})

	return r
}