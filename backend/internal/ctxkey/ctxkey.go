// Package ctxkey defines gin.Context keys shared between middleware and
// handlers. It lives in its own package so handlers and middleware can both
// import it without creating an import cycle (middleware → handlers → ctxkey).
package ctxkey

const (
	// UserID is the gin.Context key for the authenticated user ID.
	UserID = "user_id"
	// Role is the gin.Context key for the authenticated role.
	Role = "role"
)