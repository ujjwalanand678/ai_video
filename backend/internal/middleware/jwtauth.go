package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/auth"
	"github.com/ujjwalanand678/ai_video/backend/internal/ctxkey"
)

// JWTAuth validates an RS256 Bearer token and stamps the context with the
// authenticated user ID and role. Requires a configured *auth.TokenManager;
// when JWT keys are absent, use MockAuth instead (mock mode).
func JWTAuth(tm *auth.TokenManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if header == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			return
		}
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header"})
			return
		}

		claims, err := tm.Validate(parts[1])
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}

		role := claims.Role
		if role == "" {
			role = "user"
		}
		c.Set(ctxkey.UserID, claims.UserID)
		c.Set(ctxkey.Role, role)
		c.Next()
	}
}