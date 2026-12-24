// Package config loads and validates all environment configuration for the
// API Gateway from environment variables (see backend/.env.example).
package config

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

// Config holds all runtime configuration for the API Gateway.
type Config struct {
	Environment      string
	AllowedOrigins   []string
	Port             string
	DBDSN            string
	RedisURL         string
	StorageDriver    string
	StorageLocalPath string
	JWTPrivateKey    string
	JWTPublicKey     string
	JWTExpiresMin    int
	WebhookSecret    string

	GoogleClientID     string
	GoogleClientSecret string

	StripeSecret        string
	StripeWebhookSecret string
	RazorpayKeyID       string
	RazorpaySecret      string
	RazorpayWebhookSec  string

	R2AccountID     string
	R2AccessKey     string
	R2SecretKey     string
	R2BucketName    string
	R2PublicBaseURL string

	// MediaStoragePath is the root folder for local image/video storage
	// (Phase 3). Cloud storage (R2) is deferred to a later demo phase.
	MediaStoragePath string

	// ModelConfigPath points to modelConfig.json used by the worker router.
	ModelConfigPath string

	// WorkerWebhookURL is the gateway endpoint media-worker posts webhooks to.
	WorkerWebhookURL string

	// PollinationsAPIKey is the Bearer token for gen.pollinations.ai.
	// Read only by the worker; never exposed to the frontend or logged.
	PollinationsAPIKey string

	// FalKey and FalBaseURL configure the fal.ai Queue REST API provider.
	FalKey     string
	FalBaseURL string

	// GeminiAPIKey, GeminiBaseURL, and GeminiVeoModel configure the official
	// Google Gemini API (Veo) video provider used by "Google Flow AI".
	GeminiAPIKey   string
	GeminiBaseURL  string
	GeminiVeoModel string

	// AIBillingMode enforces global billing rules ("FREE_ONLY" or "ALLOW_PAID").
	// Defaults to FREE_ONLY to guarantee zero accidental paid API calls.
	AIBillingMode string

	// InferenceBaseURL configures an optional remote GPU inference server
	// hosting open-source video models (Wan 2.2 TI2V-5B, LTX-Video, SkyReels V3).
	InferenceBaseURL  string
	InferenceAPIToken string

	// JSON2VideoAPIKey configures the JSON2Video REST API v2 provider.
	JSON2VideoAPIKey string

	// WatchdogIntervalSeconds is how often the watchdog scans for stuck jobs.
	WatchdogIntervalSeconds int

	// WatchdogTimeoutSeconds is how long a PROCESSING job may run before the
	// watchdog refunds credits and marks it FAILED.
	WatchdogTimeoutSeconds int

	// WatchdogLockTTLSeconds is the Redis HA lock TTL (watchdog replicas).
	WatchdogLockTTLSeconds int
}

// Load reads configuration from environment variables, applying defaults
// that match the local docker-compose development stack.
func Load() *Config {
	cfg := &Config{
		Environment:      getEnv("APP_ENV", "development"),
		AllowedOrigins:   splitCSV(getEnv("ALLOWED_ORIGINS", "http://localhost:3000")),
		Port:             getEnv("PORT", "8080"),
		DBDSN:            getEnv("DB_DSN", "postgres://aivideo:aivideo_dev_password@localhost:5432/aivideo?sslmode=disable"),
		RedisURL:         getEnv("REDIS_URL", "redis://localhost:6379/0"),
		StorageDriver:    getEnv("STORAGE_DRIVER", "local"),
		StorageLocalPath: getEnv("STORAGE_LOCAL_PATH", "./videos_image_storage"),
		JWTPrivateKey:    getEnv("JWT_PRIVATE_KEY", ""),
		JWTPublicKey:     getEnv("JWT_PUBLIC_KEY", ""),
		JWTExpiresMin:    getEnvInt("JWT_EXPIRES_MINUTES", 60),
		WebhookSecret:    getEnv("WEBHOOK_SECRET", ""),

		GoogleClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),

		StripeSecret:        getEnv("STRIPE_SECRET", ""),
		StripeWebhookSecret: getEnv("STRIPE_WEBHOOK_SECRET", ""),
		RazorpayKeyID:       getEnv("RAZORPAY_KEY_ID", ""),
		RazorpaySecret:      getEnv("RAZORPAY_SECRET", ""),
		RazorpayWebhookSec:  getEnv("RAZORPAY_WEBHOOK_SECRET", ""),

		R2AccountID:     getEnv("R2_ACCOUNT_ID", ""),
		R2AccessKey:     getEnv("R2_ACCESS_KEY", ""),
		R2SecretKey:     getEnv("R2_SECRET_KEY", ""),
		R2BucketName:    getEnv("R2_BUCKET_NAME", "aivideo-media"),
		R2PublicBaseURL: getEnv("R2_PUBLIC_BASE_URL", "https://cdn.example.com"),

		MediaStoragePath:   getEnv("MEDIA_STORAGE_PATH", "./videos_image_storage"),
		ModelConfigPath:    getEnv("MODEL_CONFIG_PATH", "./config/modelConfig.json"),
		WorkerWebhookURL:   getEnv("WORKER_WEBHOOK_URL", "http://localhost:8080/api/v1/video/generate-webhook"),
		PollinationsAPIKey: getEnv("POLLINATIONS_API_KEY", ""),
		FalKey:             getEnv("FAL_KEY", ""),
		FalBaseURL:         getEnv("FAL_BASE_URL", "https://queue.fal.run"),
		GeminiAPIKey:       getEnv("GEMINI_API_KEY", ""),
		GeminiBaseURL:      getEnv("GEMINI_BASE_URL", "https://generativelanguage.googleapis.com/v1beta"),
		GeminiVeoModel:     getEnv("GEMINI_VEO_MODEL", "gemini-omni-1.2-flash"),
		AIBillingMode:      strings.ToUpper(getEnv("AI_BILLING_MODE", "FREE_ONLY")),
		InferenceBaseURL:   strings.TrimRight(getEnv("INFERENCE_BASE_URL", ""), "/"),
		InferenceAPIToken:  strings.TrimSpace(getEnv("INFERENCE_API_TOKEN", "")),
		JSON2VideoAPIKey:   getEnv("JSON2VIDEO_API_KEY", ""),

		WatchdogIntervalSeconds: getEnvInt("WATCHDOG_INTERVAL_SECONDS", 30),
		WatchdogTimeoutSeconds:  getEnvInt("WATCHDOG_TIMEOUT_SECONDS", 300),
		WatchdogLockTTLSeconds:  getEnvInt("WATCHDOG_LOCK_TTL_SECONDS", 60),
	}

	// Validate environment dependencies. Missing auth/billing keys do not
	// prevent boot: those handlers degrade gracefully in mock mode.
	if cfg.StorageDriver != "local" && cfg.StorageDriver != "r2" {
		log.Printf("[config] warning: unknown STORAGE_DRIVER %q, falling back to local", cfg.StorageDriver)
		cfg.StorageDriver = "local"
	}

	return cfg
}

// IsJWTConfigured reports whether both RS256 keys are present.
func (c *Config) IsJWTConfigured() bool {
	return c.JWTPrivateKey != "" && c.JWTPublicKey != ""
}

// AuthEnabled reports whether Google OAuth credentials are configured.
func (c *Config) AuthEnabled() bool {
	return c.GoogleClientID != "" && c.GoogleClientSecret != ""
}

// GoogleEnabled reports whether Google ID-token verification is possible
// (only the client ID is required to verify tokens; the secret is used for
// the OAuth exchange).
func (c *Config) GoogleEnabled() bool {
	return c.GoogleClientID != ""
}

// StripeEnabled reports whether Stripe credentials are configured.
func (c *Config) StripeEnabled() bool {
	return c.StripeSecret != "" && c.StripeWebhookSecret != ""
}

// RazorpayEnabled reports whether Razorpay credentials are configured.
func (c *Config) RazorpayEnabled() bool {
	return c.RazorpayKeyID != "" && c.RazorpaySecret != "" && c.RazorpayWebhookSec != ""
}

// TokenExpiry returns the JWT lifetime as a time.Duration.
func (c *Config) TokenExpiry() time.Duration {
	return time.Duration(c.JWTExpiresMin) * time.Minute
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return fallback
}

// IsProduction prevents insecure development fallbacks from being enabled in
// a deployed service.
func (c *Config) IsProduction() bool { return strings.EqualFold(c.Environment, "production") }

func splitCSV(value string) []string {
	var result []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}
