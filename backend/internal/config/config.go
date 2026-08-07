// Package config loads and validates all environment configuration for the
// API Gateway from environment variables (see backend/.env.example).
package config

import (
	"fmt"
	"log"
	"os"
	"time"
)

// Config holds all runtime configuration for the API Gateway.
type Config struct {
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

	StripeSecret         string
	StripeWebhookSecret  string
	RazorpayKeyID        string
	RazorpaySecret       string
	RazorpayWebhookSec   string

	R2AccountID      string
	R2AccessKey      string
	R2SecretKey      string
	R2BucketName     string
	R2PublicBaseURL  string
}

// Load reads configuration from environment variables, applying defaults
// that match the local docker-compose development stack.
func Load() *Config {
	cfg := &Config{
		Port:             getEnv("PORT", "8080"),
		DBDSN:            getEnv("DB_DSN", "postgres://aivideo:aivideo_dev_password@localhost:5432/aivideo?sslmode=disable"),
		RedisURL:         getEnv("REDIS_URL", "redis://localhost:6379/0"),
		StorageDriver:    getEnv("STORAGE_DRIVER", "local"),
		StorageLocalPath: getEnv("STORAGE_LOCAL_PATH", "./storage"),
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