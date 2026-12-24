// Command api is the AI Video Generator API Gateway (Gin).
//
// Phase 2: Gin server with config, PostgreSQL, Redis, and JWT plumbing
// (Part 1) and the full API Mock Layer (Part 2). Routes are provided by
// internal/router; see implementation_plan.md §3.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
	"github.com/ujjwalanand678/ai_video/backend/internal/auth"
	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/router"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/websocket"
)

func main() {
	cfg := config.Load()
	if cfg.IsProduction() && (!cfg.IsJWTConfigured() || cfg.WebhookSecret == "") {
		log.Fatal("[api] production requires JWT keys and WEBHOOK_SECRET")
	}

	// --- Infra connections -------------------------------------------------
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DBDSN)
	if err != nil {
		log.Printf("[api] warning: database unavailable: %v", err)
	} else {
		defer db.Close()
		log.Println("[api] database connected")
	}

	rdb, err := queue.New(ctx, cfg.RedisURL)
	if err != nil {
		log.Printf("[api] warning: redis unavailable: %v", err)
	} else {
		defer rdb.Close()
		log.Println("[api] redis connected")
	}

	// --- Real-time job events (Phase 4) ------------------------------------
	var wsHub *websocket.Hub
	if rdb != nil {
		wsCtx, wsCancel := context.WithCancel(context.Background())
		defer wsCancel()
		wsHub = websocket.NewHub()
		go wsHub.Run(wsCtx, rdb.Client, queue.JobsEventsChannel)
		log.Println("[api] websocket hub started")
	}

	// --- JWT manager (degraded mode if keys are missing) -------------------
	var tm *auth.TokenManager
	if cfg.IsJWTConfigured() {
		tm, err = auth.NewTokenManager(cfg.JWTPrivateKey, cfg.JWTPublicKey, cfg.TokenExpiry())
		if err != nil {
			log.Fatalf("[api] invalid JWT configuration: %v", err)
		}
	} else {
		log.Println("[api] warning: JWT keys not configured; auth endpoints in mock mode")
	}

	// --- Standardized adapter registry (FREE_ONLY by default) --------------
	registry := adapters.NewRegistry(adapters.RegistryConfigFromConfig(cfg))
	log.Printf("[api] orchestrator registry initialized (AI_BILLING_MODE=%s, %d models)", registry.BillingMode(), len(registry.All()))

	// --- Gin engine --------------------------------------------------------
	gin.SetMode(gin.ReleaseMode)
	handler := router.New(router.Dependencies{
		DB:               db,
		Redis:            rdb,
		TokenManager:     tm,
		GoogleClientID:   cfg.GoogleClientID,
		WebhookSecret:    cfg.WebhookSecret,
		AllowedOrigins:   cfg.AllowedOrigins,
		WebSocketHub:     wsHub,
		MediaStoragePath: cfg.MediaStoragePath,
		Registry:         registry,
		StorageConfig: services.StorageConfig{
			Driver:        cfg.StorageDriver,
			LocalPath:     cfg.StorageLocalPath,
			AccountID:     cfg.R2AccountID,
			AccessKey:     cfg.R2AccessKey,
			SecretKey:     cfg.R2SecretKey,
			BucketName:    cfg.R2BucketName,
			PublicBaseURL: cfg.R2PublicBaseURL,
		},
		BillingConfig: services.BillingConfig{
			StripeSecret:    cfg.StripeSecret,
			StripeWebhook:   cfg.StripeWebhookSecret,
			RazorpayKeyID:   cfg.RazorpayKeyID,
			RazorpaySecret:  cfg.RazorpaySecret,
			RazorpayWebhook: cfg.RazorpayWebhookSec,
		},
		ProviderKeyDefaults: map[string]string{
			"gemini":       cfg.GeminiAPIKey,
			"json2video":   cfg.JSON2VideoAPIKey,
			"fal_ai":       cfg.FalKey,
			"pollinations": cfg.PollinationsAPIKey,
			"huggingface":  os.Getenv("HUGGINGFACE_TOKEN"),
			"runway":       os.Getenv("RUNWAY_API_KEY"),
			"luma":         os.Getenv("LUMA_API_KEY"),
			"replicate":    os.Getenv("REPLICATE_API_TOKEN"),
		},
	})

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// --- Graceful shutdown --------------------------------------------------
	go func() {
		log.Printf("[api] listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[api] server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("[api] shutting down...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[api] forced shutdown: %v", err)
	}
	log.Println("[api] server stopped")
}
