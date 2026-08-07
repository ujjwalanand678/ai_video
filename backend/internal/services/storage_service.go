package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// StorageConfig carries the storage driver configuration for the
// upload-url endpoint.
type StorageConfig struct {
	Driver        string // "local" or "r2"
	LocalPath     string
	AccountID     string
	AccessKey     string
	SecretKey     string
	BucketName    string
	PublicBaseURL string
}

// StorageService issues presigned upload URLs (R2) or local-path URLs and
// registers element locks.
type StorageService struct {
	cfg StorageConfig
	// elementLocks persists references rows; nil when running in mock mode.
	elementLocks *elementLockRepo
}

type elementLockRepo struct {
	pool *pgxpool.Pool
}

// NewStorageService builds the storage service.
func NewStorageService(cfg StorageConfig) *StorageService {
	return &StorageService{cfg: cfg}
}

// WithElementLocks attaches the Postgres element_locks repository.
func (s *StorageService) WithElementLocks(pool *pgxpool.Pool) *StorageService {
	s.elementLocks = &elementLockRepo{pool: pool}
	return s
}

// UploadURL returns a presigned upload URL and the storage key for a file.
// In R2 mode the URL is a SigV4 presigned PUT for the bucket endpoint. In
// local mode (or when R2 keys are absent) a developer-friendly URL is
// returned instead.
func (s *StorageService) UploadURL(ctx context.Context, objectKey string, contentType string, expires time.Duration) (url string, key string, err error) {
	key = objectKey
	if key == "" {
		return "", "", errors.New("object key is required")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	if s.cfg.Driver == "r2" && s.cfg.AccessKey != "" && s.cfg.SecretKey != "" && s.cfg.AccountID != "" {
		u, err := s.presignR2Put(key, contentType, expires)
		if err != nil {
			return "", "", err
		}
		return u, key, nil
	}

	// Local / mock mode: the API or a dev proxy accepts
	// PUT http://localhost:8080/uploads/<key>.
	return "/uploads/" + key, key, nil
}

// presignR2Put builds an S3-compatible SigV4 presigned PUT URL for the
// Cloudflare R2 bucket endpoint.
func (s *StorageService) presignR2Put(key, contentType string, expires time.Duration) (string, error) {
	region := "auto"
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	host := fmt.Sprintf("%s.r2.cloudflarestorage.com", s.cfg.AccountID)

	// Canonical request
	canonicalURI := "/" + strings.TrimPrefix(path.Clean("/"+s.cfg.BucketName+"/"+key), "/")
	canonicalQuery := fmt.Sprintf("X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=%s%%2F%s%%2F%s%%2Fs3%%2Faws4_request&X-Amz-Date=%s&X-Amz-Expires=%d&X-Amz-SignedHeaders=host",
		s.cfg.AccessKey, dateStamp, region, amzDate, int(expires.Seconds()))
	canonicalHeaders := "host:" + host + "\n"
	payloadHash := sha256Hex([]byte(""))

	canonicalRequest := strings.Join([]string{
		"PUT",
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		"host",
		payloadHash,
	}, "\n")

	// String to sign
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	// Signing key
	kDate := hmacSHA256([]byte("AWS4"+s.cfg.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	u := fmt.Sprintf("https://%s%s?%s&X-Amz-Content-Sha256=%s&X-Amz-Signature=%s",
		host, canonicalURI, canonicalQuery, payloadHash, signature)
	if contentType != "" && contentType != "application/octet-stream" {
		// Signature covers the payload hash (empty) + host only; content-type
		// is sent as an unsigned header by R2 clients.
		u += "&x-amz-content-type=" + contentType
	}
	return u, nil
}

// CreateElementLock registers a reference image for generation (FR-2.4).
func (s *StorageService) CreateElementLock(ctx context.Context, userID, name, imageURL string) (id string, createdAt time.Time, err error) {
	if s.elementLocks == nil {
		return "", time.Time{}, errors.New("element locks not available in mock mode")
	}
	if name == "" || imageURL == "" {
		return "", time.Time{}, errors.New("name and image_url are required")
	}
	err = s.elementLocks.pool.QueryRow(ctx,
		`INSERT INTO element_locks (user_id, name, image_url) VALUES ($1,$2,$3)
		 RETURNING id, created_at`, userID, name, imageURL).Scan(&id, &createdAt)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("insert element lock: %w", err)
	}
	return id, createdAt, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}