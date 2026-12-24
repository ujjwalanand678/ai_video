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

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
	"github.com/ujjwalanand678/ai_video/backend/internal/auth"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/handlers"
	"github.com/ujjwalanand678/ai_video/backend/internal/middleware"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/users"
	"github.com/ujjwalanand678/ai_video/backend/internal/websocket"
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
	AllowedOrigins []string

	// MediaStoragePath is the root folder for local image/video storage
	// served at /media (Phase 3).
	MediaStoragePath string

	// WebSocketHub fans out jobs_events to connected clients (Phase 4).
	// Nil disables the WS endpoint (503).
	WebSocketHub *websocket.Hub

	StorageConfig       services.StorageConfig
	BillingConfig       services.BillingConfig
	ProviderKeyDefaults map[string]string
	Registry            *adapters.Registry
}

// New builds the Gin engine with all registered routes and middleware.
func New(deps Dependencies) *gin.Engine {
	r := gin.New()

	// CORS Middleware to allow Next.js (port 3000) to communicate with Go API Gateway (port 8080)
	allowedOrigins := make(map[string]struct{}, len(deps.AllowedOrigins))
	for _, origin := range deps.AllowedOrigins {
		allowedOrigins[origin] = struct{}{}
	}
	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if _, ok := allowedOrigins[origin]; !ok {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "origin not allowed"})
				return
			}
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Set("Vary", "Origin")
			c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, Range")
		c.Writer.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, PATCH, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	})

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
	var pkh *handlers.ProviderKeyHandler
	var orchH *handlers.OrchestratorHandler
	var projH *handlers.ProjectHandler

	var webhookH gin.HandlerFunc = handlers.GenerateWebhookHandler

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
		jobSvc := services.NewJobService(deps.DB.Pool, deps.Redis)
		storage := services.NewStorageService(deps.StorageConfig).WithElementLocks(deps.DB.Pool)
		billing := services.NewBillingService(deps.BillingConfig, deps.DB.Pool)
		payments := services.NewPaymentService(deps.DB.Pool)
		rh := handlers.NewRealHandler(repo, credits, jobSvc, storage, billing).WithRedis(deps.Redis)
		bwh = handlers.NewBillingWebhookHandler(payments, deps.BillingConfig.StripeWebhook, deps.BillingConfig.RazorpayWebhook)
		var pkSvc *services.ProviderKeyService
		if deps.WebhookSecret != "" {
			if svc, err := services.NewProviderKeyService(deps.DB.Pool, deps.WebhookSecret, deps.ProviderKeyDefaults); err == nil {
				pkSvc = svc
				pkh = handlers.NewProviderKeyHandler(svc)
			}
		}
		if deps.Registry != nil {
			orchH = handlers.NewOrchestratorHandler(deps.DB, deps.Registry, pkSvc, deps.Redis)
			projH = handlers.NewProjectHandler(deps.DB, deps.MediaStoragePath, deps.Registry, pkSvc)
		}

		if deps.Redis != nil && deps.WebhookSecret != "" {
			rwh := handlers.NewRealWebhookHandler(jobSvc, deps.Redis)
			webhookH = rwh.Handle
		}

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
		if pkh != nil {
			user.GET("/provider-keys", pkh.List)
			user.PUT("/provider-keys/:provider", pkh.Upsert)
			user.DELETE("/provider-keys/:provider", pkh.Delete)
		}
		if orchH != nil {
			user.GET("/preferences", orchH.GetPreferences)
			user.PUT("/preferences", orchH.UpdatePreferences)
			user.GET("/provider-usage", orchH.ProviderUsage)
		}
	}

	// --- Orchestrator & capability registry (JWT) ---
	if orchH != nil {
		orch := api.Group("/orchestrator", authMiddleware)
		{
			orch.GET("/models", orchH.ListModels)
			orch.GET("/status", orchH.Status)
		}
		api.GET("/generations/:generation_id/history", authMiddleware, orchH.GenerationHistory)
	}

	// --- Projects, cross-model continuation, trim & merge (JWT) ---
	if projH != nil {
		projects := api.Group("/projects", authMiddleware)
		{
			projects.GET("", projH.ListProjects)
			projects.POST("", projH.CreateProject)
			projects.GET("/:id", projH.GetProject)
			projects.PATCH("/:id", projH.UpdateProject)
			projects.DELETE("/:id", projH.DeleteProject)
			projects.POST("/:id/segments", projH.AddProjectSegment)
			projects.PUT("/:id/segments/reorder", projH.ReorderProjectSegments)
			projects.DELETE("/:id/segments/:segment_id", projH.DeleteProjectSegment)
			projects.POST("/:id/merge", projH.MergeClips)
		}
		api.POST("/videos/:id/trim", authMiddleware, projH.TrimVideo)
		api.POST("/videos/:id/extend", authMiddleware, projH.ExtendVideo)
	}

	// --- Credit packages (JWT) ---
	api.POST("/credit-packages", authMiddleware, packageH)

	// --- Direct upload file endpoint (JWT) ---
	r.PUT("/uploads/*key", authMiddleware, handlers.UploadFileHandler(deps.MediaStoragePath))

	// --- Media (JWT) ---
	media := api.Group("/media", authMiddleware)
	{
		media.POST("/upload-url", uploadH)
		media.POST("/element-lock", elementLockH)
	}

	// --- Video generation & jobs (JWT + per-user rate limit) ---
	api.POST("/video/generate", authMiddleware, middleware.RateLimiter(deps.Redis, 10, time.Minute, middleware.KeyByUser), generateH)
	if deps.WebhookSecret != "" {
		api.POST("/video/generate-webhook", middleware.VerifyWebhookHMAC(deps.WebhookSecret), webhookH)
	}

	jobs := api.Group("/jobs", authMiddleware)
	{
		jobs.GET("/:job_id", getJobH)
		jobs.DELETE("/:job_id", cancelJobH)
		// Real-time job events — Phase 4 WebSocket (503 without Redis hub).
		if deps.WebSocketHub != nil {
			jobs.GET("/ws", deps.WebSocketHub.Handler)
		} else {
			jobs.GET("/ws", func(c *gin.Context) {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "WebSocket unavailable: Redis not configured"})
			})
		}
	}

	api.GET("/videos", authMiddleware, listVideosH)
	if deps.DB != nil {
		api.POST("/videos/import", authMiddleware, handlers.ImportVideoHandler(deps.DB, deps.MediaStoragePath))
	}

	// --- Static media (Phase 3): serve processed videos & posters ---
	if deps.MediaStoragePath != "" {
		r.Static("/media", deps.MediaStoragePath)
	}

	// --- Admin (JWT + admin role) ---
	admin := api.Group("/admin", authMiddleware, middleware.MockAdminOnly())
	{
		if orchH != nil {
			admin.GET("/metrics", orchH.Status)
			admin.GET("/queues", orchH.Status)
		} else {
			admin.GET("/metrics", handlers.AdminMetricsHandler)
			admin.GET("/queues", handlers.AdminQueuesHandler)
		}
	}

	r.GET("/debug/mode", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"auth_mode": authMode})
	})

	return r
}
