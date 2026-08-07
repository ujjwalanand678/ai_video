// Real authentication handlers (Phase 2, Part 3).
// Replace the mock handlers when the DB and JWT keys are configured.
package handlers

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gin-gonic/gin"

	"github.com/ujjwalanand678/ai_video/backend/internal/auth"
	"github.com/ujjwalanand678/ai_video/backend/internal/users"
)

// AuthHandler serves real authentication endpoints.
type AuthHandler struct {
	repo           *users.Repository
	tokens         *auth.TokenManager
	googleClientID string

	googleCertsMu sync.Mutex
	googleCerts   map[string]*rsa.PublicKey
	googleCertsAt time.Time
}

// NewAuthHandler builds the real auth handler.
func NewAuthHandler(repo *users.Repository, tokens *auth.TokenManager, googleClientID string) *AuthHandler {
	return &AuthHandler{repo: repo, tokens: tokens, googleClientID: googleClientID}
}

func (h *AuthHandler) issueToken(c *gin.Context, u *users.User) {
	token, err := h.tokens.Generate(u.ID, u.Email, "user")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sign token"})
		return
	}
	balance, _ := h.repo.GetCredits(c.Request.Context(), u.ID)
	c.JSON(http.StatusOK, gin.H{
		"token":      token,
		"token_type": "Bearer",
		"expires_in": int(h.tokens.Expiry().Seconds()),
		"user": gin.H{
			"id":             u.ID,
			"email":          u.Email,
			"full_name":      u.FullName,
			"tier_status":    "free",
			"credit_balance": balance,
		},
	})
}

// Register creates a user and returns 201 (no auto-login, per mock parity).
func (h *AuthHandler) Register(c *gin.Context) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		FullName string `json:"full_name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	u, err := h.repo.Create(c.Request.Context(), body.Email, body.Password, body.FullName)
	if err != nil {
		switch {
		case errors.Is(err, users.ErrEmailTaken):
			c.JSON(http.StatusConflict, gin.H{"error": "email already registered"})
		case errors.Is(err, users.ErrNotFound):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"id":             u.ID,
		"email":          u.Email,
		"full_name":      u.FullName,
		"credit_balance": 50,
		"message":        "Registration successful. 50 free credits granted.",
	})
}

// Login verifies credentials and issues a JWT.
func (h *AuthHandler) Login(c *gin.Context) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	u, err := h.repo.VerifyPassword(c.Request.Context(), body.Email, body.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	h.issueToken(c, u)
}

// GoogleAuth exchanges an ID token for a gateway JWT.
func (h *AuthHandler) GoogleAuth(c *gin.Context) {
	if h.googleClientID == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Google login is not configured on this server"})
		return
	}
	var body struct {
		IDToken string `json:"id_token"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.IDToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id_token is required"})
		return
	}
	email, googleID, name, err := h.verifyGoogleIDToken(c.Request.Context(), body.IDToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid id_token"})
		return
	}

	u, err := h.repo.FindByGoogleID(c.Request.Context(), googleID)
	if errors.Is(err, users.ErrNotFound) {
		u, err = h.repo.CreateGoogleUser(c.Request.Context(), email, googleID, name)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create user"})
		return
	}
	h.issueToken(c, u)
}

// ResetPassword creates a reset token if the email exists (always 200).
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var body struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email is required"})
		return
	}
	u, err := h.repo.FindByEmail(c.Request.Context(), body.Email)
	if err == nil {
		if tok, err := h.repo.CreatePasswordReset(c.Request.Context(), u.ID); err == nil {
			// No mailer in this phase; log for dev. Replace with email in prod.
			fmt.Printf("[auth] password reset token for %s: %s\n", u.Email, tok)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "If that email exists, a password reset link has been sent.",
	})
}

type googleCerts struct {
	Keys []struct {
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
	} `json:"keys"`
}

func (h *AuthHandler) verifyGoogleIDToken(ctx context.Context, tokenString string) (email, sub, name string, err error) {
	if h.googleClientID == "" {
		return "", "", "", errors.New("google auth not configured")
	}

	claims := jwt.MapClaims{}
	tok, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("token missing kid")
		}
		return h.googleKey(ctx, kid)
	}, jwt.WithAudience(h.googleClientID), jwt.WithIssuer("accounts.google.com"))
	if err != nil || !tok.Valid {
		return "", "", "", errors.New("token validation failed")
	}

	email, _ = claims["email"].(string)
	sub, _ = claims["sub"].(string)
	name, _ = claims["name"].(string)
	if email == "" || sub == "" {
		return "", "", "", errors.New("token missing email/subject")
	}
	return email, sub, name, nil
}

func (h *AuthHandler) googleKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	h.googleCertsMu.Lock()
	defer h.googleCertsMu.Unlock()
	if h.googleCerts == nil || time.Since(h.googleCertsAt) > time.Hour {
		certs, err := fetchGoogleCerts(ctx)
		if err != nil {
			return nil, err
		}
		h.googleCerts = certs
		h.googleCertsAt = time.Now()
	}
	k, ok := h.googleCerts[kid]
	if !ok {
		return nil, errors.New("unknown google key id")
	}
	return k, nil
}

func fetchGoogleCerts(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/oauth2/v3/certs", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google certs status %d", resp.StatusCode)
	}
	var certs googleCerts
	if err := json.NewDecoder(resp.Body).Decode(&certs); err != nil {
		return nil, err
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range certs.Keys {
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		out[k.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nb),
			E: int(new(big.Int).SetBytes(eb).Int64()),
		}
	}
	return out, nil
}