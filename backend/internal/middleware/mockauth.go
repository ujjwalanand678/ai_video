// Package middleware provides Gin middleware for the API Gateway.
//
// Part 2 (Phase 2): Mock authentication layer. It accepts any Bearer token
// (frontends can use the token returned by the mock /login endpoint) and
// stamps the context with the mock user. Admin routes additionally require
// the admin token. Real RS256 JWT verification replaces this in Part 3.
package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/ctxkey"
	"github.com/ujjwalanand678/ai_video/backend/internal/handlers"
)

const (
	// ContextUserIDKey is the gin.Context key for the authenticated user ID.
	ContextUserIDKey = ctxkey.UserID
	// ContextUserRoleKey is the gin.Context key for the authenticated role.
	ContextUserRoleKey = ctxkey.Role
	// mockAdminToken is the dev-only token that grants the admin role.
	mockAdminToken = "adm_mock_token_dev-only"
)

// MockAuth authenticates requests using the mock JWT token.
//
//	Authorization: Bearer <handlers.MockJWTToken>
//
// Any Bearer token is accepted in mock mode; the mock user ID is stamped.
// Returns 401 with the standard {"error":"..."} shape when the header is
// missing or malformed.
func MockAuth() gin.HandlerFunc {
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

		role := "user"
		if parts[1] == mockAdminToken {
			role = "admin"
		}

		c.Set(ctxkey.UserID, handlers.MockUserID)
		c.Set(ctxkey.Role, role)
		c.Next()
	}
}

// MockAdminOnly restricts a route group to admin-role tokens.
func MockAdminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if role, _ := c.Get(ContextUserRoleKey); role != "admin" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin access required"})
			return
		}
		c.Next()
	}
}