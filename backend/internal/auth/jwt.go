// Package auth provides RS256 JWT signing and verification for the API Gateway.
// Keys are base64-encoded PEM values supplied via JWT_PRIVATE_KEY / JWT_PUBLIC_KEY
// (see backend/.env.example for generation instructions).
package auth

import (
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims is the JWT payload carried by authenticated requests.
type Claims struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role,omitempty"`
	jwt.RegisteredClaims
}

// TokenManager handles RS256 token creation and validation.
type TokenManager struct {
	privateKey []byte
	publicKey  []byte
	expiry     time.Duration
}

// NewTokenManager decodes the base64-encoded PEM key material. If either key
// is missing or invalid, an error is returned so the caller can decide whether
// to run in degraded (mock) mode.
func NewTokenManager(privateKeyB64, publicKeyB64 string, expiry time.Duration) (*TokenManager, error) {
	if privateKeyB64 == "" || publicKeyB64 == "" {
		return nil, errors.New("JWT keys not configured")
	}

	privatePEM, err := base64.StdEncoding.DecodeString(privateKeyB64)
	if err != nil {
		return nil, fmt.Errorf("decode JWT_PRIVATE_KEY: %w", err)
	}
	publicPEM, err := base64.StdEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return nil, fmt.Errorf("decode JWT_PUBLIC_KEY: %w", err)
	}

	return &TokenManager{
		privateKey: privatePEM,
		publicKey:  publicPEM,
		expiry:     expiry,
	}, nil
}

// Generate creates a signed RS256 JWT for the given user.
func (m *TokenManager) Generate(userID, email, role string) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID: userID,
		Email:  email,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "ai-video-gateway",
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.expiry)),
		},
	}

	key, err := jwt.ParseRSAPrivateKeyFromPEM(m.privateKey)
	if err != nil {
		return "", fmt.Errorf("parse rsa private key: %w", err)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	return token.SignedString(key)
}

// Expiry returns the configured JWT lifetime.
func (m *TokenManager) Expiry() time.Duration {
	return m.expiry
}

// Validate parses and verifies an RS256 JWT, returning its claims.
func (m *TokenManager) Validate(tokenString string) (*Claims, error) {
	key, err := jwt.ParseRSAPublicKeyFromPEM(m.publicKey)
	if err != nil {
		return nil, fmt.Errorf("parse rsa public key: %w", err)
	}

	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return key, nil
	}, jwt.WithIssuer("ai-video-gateway"))

	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}