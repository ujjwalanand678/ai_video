// Package middleware provides HTTP middleware for the API Gateway.
package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/ctxkey"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
)

// keyFunc selects the rate-limit bucket for a request (per-IP or per-user).
type keyFunc func(c *gin.Context) string

// RateLimiter returns a Redis sliding-window limiter (INCR + EXPIRE). When
// limit is exceeded the request is rejected with 429 and Retry-After.
func RateLimiter(rdb *queue.Redis, limit int, window time.Duration, key keyFunc) gin.HandlerFunc {
	if rdb == nil || rdb.Client == nil {
		// No Redis: let traffic through rather than blocking everything.
		return func(c *gin.Context) { c.Next() }
	}
	prefix := "ratelimit:"
	windowSec := int(window.Seconds())

	return func(c *gin.Context) {
		k := prefix + key(c)
		if k == prefix || k == prefix+"unknown" {
			c.Next()
			return
		}
		ctx := c.Request.Context()

		// INCR first, then set EXPIRE only on the first request so the window
		// slides from the first hit.
		n, err := rdb.Client.Incr(ctx, k).Result()
		if err != nil {
			c.Next() // fail open on Redis errors
			return
		}
		if n == 1 {
			rdb.Client.Expire(ctx, k, window).Result()
		}
		if n > int64(limit) {
			rdb.Client.Expire(ctx, k, window).Result()
			c.Header("Retry-After", strconv.Itoa(windowSec))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}
		c.Next()
	}
}

// KeyByIP buckets by the client IP address.
func KeyByIP(c *gin.Context) string {
	if ip := c.ClientIP(); ip != "" {
		return "ip:" + ip
	}
	return "unknown"
}

// KeyByUser buckets by the authenticated user ID (JWT already resolved).
func KeyByUser(c *gin.Context) string {
	if uid, ok := c.Get(ctxkey.UserID); ok {
		if s, ok := uid.(string); ok && s != "" {
			return "user:" + s
		}
	}
	return "unknown"
}