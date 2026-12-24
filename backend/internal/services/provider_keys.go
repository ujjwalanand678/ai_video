package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SupportedBYOKProviders lists the provider IDs configurable in Settings.
var SupportedBYOKProviders = []string{
	"gemini", "json2video", "fal_ai", "pollinations", "huggingface",
	"runway", "luma", "replicate",
}

var supportedProviderSet = map[string]bool{
	"gemini":       true,
	"json2video":   true,
	"fal_ai":       true,
	"pollinations": true,
	"huggingface":  true,
	"runway":       true,
	"luma":         true,
	"replicate":    true,
}

// ErrUnsupportedProvider is returned for unrecognized provider names.
var ErrUnsupportedProvider = errors.New("unsupported provider")

// ProviderKeyStatus is the safe, non-secret representation returned to the UI.
type ProviderKeyStatus struct {
	Provider   string     `json:"provider"`
	Configured bool       `json:"configured"`
	Source     string     `json:"source"` // "user", "server", or "none"
	Hint       string     `json:"hint,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

// ProviderKeyService manages AES-256-GCM encrypted per-user provider keys.
type ProviderKeyService struct {
	pool   *pgxpool.Pool
	aead   cipher.AEAD
	server map[string]string // env fallbacks by provider ID
}

// NewProviderKeyService derives a 32-byte AES-256 key from secret.
func NewProviderKeyService(pool *pgxpool.Pool, secret string, serverDefaults map[string]string) (*ProviderKeyService, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("provider key encryption secret is required")
	}
	sum := sha256.Sum256([]byte("nexa-provider-keys-v1:" + secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	defaults := map[string]string{}
	for k, v := range serverDefaults {
		defaults[k] = strings.TrimSpace(v)
	}
	return &ProviderKeyService{
		pool:   pool,
		aead:   aead,
		server: defaults,
	}, nil
}

// IsValidProvider reports whether provider is supported.
func IsValidProvider(provider string) bool {
	return supportedProviderSet[strings.TrimSpace(provider)]
}

// List returns safe status entries for every supported provider (never plaintext keys).
func (s *ProviderKeyService) List(ctx context.Context, userID string) ([]ProviderKeyStatus, error) {
	type dbRow struct {
		hint      string
		updatedAt time.Time
	}
	stored := map[string]dbRow{}

	rows, err := s.pool.Query(ctx,
		`SELECT provider, key_hint, updated_at FROM provider_keys WHERE user_id = $1`,
		userID)
	if err != nil {
		return nil, fmt.Errorf("list provider keys: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var p, hint string
		var ts time.Time
		if err := rows.Scan(&p, &hint, &ts); err != nil {
			return nil, fmt.Errorf("scan provider key: %w", err)
		}
		stored[p] = dbRow{hint: hint, updatedAt: ts}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]ProviderKeyStatus, 0, len(SupportedBYOKProviders))
	for _, provider := range SupportedBYOKProviders {
		if row, ok := stored[provider]; ok {
			ts := row.updatedAt
			out = append(out, ProviderKeyStatus{
				Provider:   provider,
				Configured: true,
				Source:     "user",
				Hint:       row.hint,
				UpdatedAt:  &ts,
			})
			continue
		}
		if s.server[provider] != "" {
			out = append(out, ProviderKeyStatus{
				Provider:   provider,
				Configured: true,
				Source:     "server",
				Hint:       maskKeyHint(s.server[provider]),
			})
			continue
		}
		out = append(out, ProviderKeyStatus{
			Provider:   provider,
			Configured: false,
			Source:     "none",
		})
	}
	return out, nil
}

// Upsert encrypts and stores a user's key for provider.
func (s *ProviderKeyService) Upsert(ctx context.Context, userID, provider, rawKey string) (*ProviderKeyStatus, error) {
	provider = strings.TrimSpace(provider)
	if !IsValidProvider(provider) {
		return nil, ErrUnsupportedProvider
	}
	rawKey = strings.TrimSpace(rawKey)
	if len(rawKey) < 6 {
		return nil, errors.New("api key appears too short")
	}
	enc, err := s.encrypt(rawKey)
	if err != nil {
		return nil, err
	}
	hint := maskKeyHint(rawKey)
	var updatedAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO provider_keys (user_id, provider, encrypted_key, key_hint, updated_at)
		VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP)
		ON CONFLICT (user_id, provider)
		DO UPDATE SET encrypted_key = EXCLUDED.encrypted_key,
		              key_hint = EXCLUDED.key_hint,
		              updated_at = CURRENT_TIMESTAMP
		RETURNING updated_at`,
		userID, provider, enc, hint,
	).Scan(&updatedAt)
	if err != nil {
		return nil, fmt.Errorf("save provider key: %w", err)
	}
	return &ProviderKeyStatus{
		Provider:   provider,
		Configured: true,
		Source:     "user",
		Hint:       hint,
		UpdatedAt:  &updatedAt,
	}, nil
}

// Delete removes the user's saved key for provider (falling back to server env if any).
func (s *ProviderKeyService) Delete(ctx context.Context, userID, provider string) error {
	provider = strings.TrimSpace(provider)
	if !IsValidProvider(provider) {
		return ErrUnsupportedProvider
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM provider_keys WHERE user_id = $1 AND provider = $2`,
		userID, provider,
	); err != nil {
		return fmt.Errorf("delete provider key: %w", err)
	}
	return nil
}

// ResolveKey returns the user's decrypted key for provider if present, otherwise
// the server fallback value.
func (s *ProviderKeyService) ResolveKey(ctx context.Context, userID, provider string) string {
	provider = strings.TrimSpace(provider)
	if s.pool != nil && userID != "" && IsValidProvider(provider) {
		var enc string
		err := s.pool.QueryRow(ctx,
			`SELECT encrypted_key FROM provider_keys WHERE user_id = $1 AND provider = $2`,
			userID, provider,
		).Scan(&enc)
		if err == nil {
			if plain, decErr := s.decrypt(enc); decErr == nil && plain != "" {
				return plain
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			// Ignore DB error and fall back cleanly to server env.
		}
	}
	return s.server[provider]
}

func (s *ProviderKeyService) encrypt(plaintext string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := s.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *ProviderKeyService) decrypt(encoded string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode key: %w", err)
	}
	nonceSize := s.aead.NonceSize()
	if len(data) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	plain, err := s.aead.Open(nil, data[:nonceSize], data[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt key: %w", err)
	}
	return string(plain), nil
}

func maskKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}
