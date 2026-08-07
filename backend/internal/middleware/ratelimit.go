// Package middleware provides HTTP middleware for the API Gateway.
package middleware

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/ctxkey"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
)

// keyFunc selects the rate-limit bucket for a request (per-IP or per-user).
type keyFunc func(c *gin.Context) string

// tokenBucketScript atomically refills and consumes one token. ARGV[1] is the
// refill rate in tokens/second, ARGV[2] the burst capacity, ARGV[3] now in ms.
const tokenBucketScript = `
local tokens = tonumber(redis.call('GET', KEYS[1] .. ':tokens') or ARGV[2])
local last = tonumber(redis.call('GET', KEYS[1] .. ':ts') or ARGV[3])
local rate = tonumber(ARGV[1]) / 1000
tokens = math.min(tonumber(ARGV[2]), tokens + (tonumber(ARGV[3]) - last) * rate)
if tokens < 1 then
    return 0
end
redis.call('SET', KEYS[1] .. ':tokens', tokens - 1, 'PX', 60000)
redis.call('SET', KEYS[1] .. ':ts', ARGV[3], 'PX', 60000)
return 1
`

// RateLimiter returns a Redis token-bucket limiter: up to `limit` requests
// are allowed per `window` with burst smoothing. Excess requests get 429.
// The Lua script runs atomically so concurrent requests cannot overspend.
func RateLimiter(rdb *queue.Redis, limit int, window time.Duration, key keyFunc) gin.HandlerFunc {
	if rdb == nil || rdb.Client == nil {
		// No Redis: let traffic through rather than blocking everything.
		return func(c *gin.Context) { c.Next() }
	}
	prefix := "ratelimit:"
	ratePerSec := float64(limit) / window.Seconds()

	return func(c *gin.Context) {
		k := prefix + key(c)
		if k == prefix || k == prefix+"unknown" {
			c.Next()
			return
		}
		ctx := c.Request.Context()

		allowed, err := rdb.Client.Eval(ctx, tokenBucketScript,
			[]string{k}, ratePerSec, limit, time.Now().UnixMilli()).Int()
		if err != nil {
			c.Next() // fail open on Redis errors
			return
		}
		if allowed == 0 {
			c.Header("Retry-After", "1")
			c.AbortWithStatusJSON(http.StatusTooManyRequests,
				gin.H{"error": "rate limit exceeded"})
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