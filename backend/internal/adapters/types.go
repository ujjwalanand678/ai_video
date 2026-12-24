// Package adapters defines the standardized ModelAdapter interface, capability
// registry, typed error taxonomy, and AI_BILLING_MODE=FREE_ONLY enforcement
// across all official, unified, and open-source AI video providers.
package adapters

import (
	"context"
	"errors"
	"net"
	"strings"
)

// Operation identifies a discrete generation or media capability.
type Operation string

const (
	OpTextToVideo    Operation = "text_to_video"
	OpImageToVideo   Operation = "image_to_video"
	OpVideoToVideo   Operation = "video_to_video"
	OpVideoExtension Operation = "video_extension"
	OpVideoEdit      Operation = "video_edit"
	OpReferenceImage Operation = "reference_image"
)

// BillingTier classifies a provider's real API pricing status.
type BillingTier string

const (
	BillingFreeLocal  BillingTier = "free_local"  // Local CPU/FFmpeg ($0)
	BillingSelfHosted BillingTier = "self_hosted" // Open-source GPU compute
	BillingFreeTrial  BillingTier = "free_trial"  // Verified signup trial / limited free key
	BillingPaidOnly   BillingTier = "paid_only"   // Requires paid API balance or billing
	BillingRetired    BillingTier = "retired"     // Provider/API permanently shut down
)

// AvailabilityStatus uses the exact standardized statuses displayed in the UI.
type AvailabilityStatus string

const (
	StatusAvailable              AvailabilityStatus = "available"
	StatusProcessing             AvailabilityStatus = "processing"
	StatusTemporarilyUnavailable AvailabilityStatus = "temporarily_unavailable"
	StatusFreeQuotaExhausted     AvailabilityStatus = "free_quota_exhausted"
	StatusPaidAccessRequired     AvailabilityStatus = "paid_access_required"
	StatusNotConfigured          AvailabilityStatus = "integration_not_configured"
)

// ErrorClass classifies generation errors so the orchestrator knows whether
// automatic fallback is safe and allowed.
type ErrorClass string

const (
	ErrClassPaidRequired      ErrorClass = "paid_required"
	ErrClassQuotaExhausted    ErrorClass = "quota_exhausted"
	ErrClassRateLimited       ErrorClass = "rate_limited"
	ErrClassNetworkTransient  ErrorClass = "network_transient"
	ErrClassUnsupportedOp     ErrorClass = "unsupported_op"
	ErrClassInvalidInput      ErrorClass = "invalid_input"
	ErrClassModerationBlocked ErrorClass = "moderation_blocked"
	ErrClassTimeout           ErrorClass = "timeout"
	ErrClassNotConfigured     ErrorClass = "not_configured"
	ErrClassRetired           ErrorClass = "retired"
	ErrClassUnknown           ErrorClass = "unknown"
)

// ProviderError wraps an underlying error with a deterministic ErrorClass.
type ProviderError struct {
	Class   ErrorClass
	Message string
	Cause   error
}

func (e *ProviderError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Class)
}

func (e *ProviderError) Unwrap() error { return e.Cause }

// NewProviderError constructs a typed ProviderError.
func NewProviderError(class ErrorClass, msg string, cause error) *ProviderError {
	return &ProviderError{Class: class, Message: msg, Cause: cause}
}

// IsFallbackEligible returns true strictly for errors where trying a different
// compatible free provider is safe and permitted (never retries invalid input,
// moderation blocks, paid-only gates, or rate-limit bypasses).
func IsFallbackEligible(class ErrorClass) bool {
	switch class {
	case ErrClassNetworkTransient,
		ErrClassTimeout,
		ErrClassUnsupportedOp,
		ErrClassQuotaExhausted,
		ErrClassNotConfigured:
		return true
	default:
		return false
	}
}

// ClassifyError inspects an error returned by any provider adapter and maps it
// to a normalized ErrorClass.
func ClassifyError(err error) ErrorClass {
	if err == nil {
		return ""
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return pe.Class
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrClassTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return ErrClassTimeout
		}
		return ErrClassNetworkTransient
	}

	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "retired") || strings.Contains(msg, "410 gone") || strings.Contains(msg, "shut down"):
		return ErrClassRetired
	case strings.Contains(msg, "not configured") || strings.Contains(msg, "is not set"):
		return ErrClassNotConfigured
	case strings.Contains(msg, "paid balance") ||
		strings.Contains(msg, "exhausted balance") ||
		strings.Contains(msg, "billing required") ||
		strings.Contains(msg, "http 402") ||
		strings.Contains(msg, "payment required") ||
		strings.Contains(msg, "limit: 0"):
		return ErrClassPaidRequired
	case strings.Contains(msg, "quota exceeded") || strings.Contains(msg, "insufficient_balance") || strings.Contains(msg, "free quota"):
		return ErrClassQuotaExhausted
	case strings.Contains(msg, "http 429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests"):
		return ErrClassRateLimited
	case strings.Contains(msg, "moderation") || strings.Contains(msg, "safety") || strings.Contains(msg, "content policy") || strings.Contains(msg, "blocked"):
		return ErrClassModerationBlocked
	case strings.Contains(msg, "http 400") || strings.Contains(msg, "http 422") || strings.Contains(msg, "invalid ") || strings.Contains(msg, "required"):
		return ErrClassInvalidInput
	case strings.Contains(msg, "unsupported"):
		return ErrClassUnsupportedOp
	case strings.Contains(msg, "timed out") || strings.Contains(msg, "timeout"):
		return ErrClassTimeout
	case strings.Contains(msg, "http 500") ||
		strings.Contains(msg, "http 502") ||
		strings.Contains(msg, "http 503") ||
		strings.Contains(msg, "http 504") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "eof"):
		return ErrClassNetworkTransient
	default:
		return ErrClassUnknown
	}
}

// ModelMetadata describes a provider model entry in the capability registry.
type ModelMetadata struct {
	ID              string      `json:"id"`
	ProviderID      string      `json:"provider_id"`
	ProviderName    string      `json:"provider_name"`
	Category        string      `json:"category"` // "official", "unified", "open_source", "local"
	ModelName       string      `json:"model_name"`
	DisplayName     string      `json:"display_name"`
	Description     string      `json:"description"`
	BillingTier     BillingTier `json:"billing_tier"`
	PricingSummary  string      `json:"pricing_summary"`
	DocsURL         string      `json:"docs_url,omitempty"`
	RequiresKeyID   string      `json:"requires_key_id,omitempty"` // matches provider_keys.provider
	Resolutions     []string    `json:"resolutions"`
	MaxDurationSec  int         `json:"max_duration_sec"`
	SupportsAudio   bool        `json:"supports_audio"`
	SupportsCancel  bool        `json:"supports_cancel"`
	Priority        int         `json:"priority"` // lower number = preferred in auto-routing
	VerifiedFree    bool        `json:"verified_free"`
	IsGenerativeAI  bool        `json:"is_generative_ai"`
	Retired         bool        `json:"retired,omitempty"`
	ConfigNote      string      `json:"config_note,omitempty"`
}

// ModelCapabilities declares exactly what operations a model genuinely supports.
type ModelCapabilities struct {
	Operations []Operation `json:"operations"`
}

// Supports reports whether op is implemented by this model.
func (c ModelCapabilities) Supports(op Operation) bool {
	for _, item := range c.Operations {
		if item == op {
			return true
		}
	}
	return false
}

// AvailabilityInfo is the runtime availability verdict returned by an adapter.
type AvailabilityInfo struct {
	Status         AvailabilityStatus `json:"status"`
	Reason         string             `json:"reason,omitempty"`
	QuotaRemaining *int               `json:"quota_remaining,omitempty"`
	KeyConfigured  bool               `json:"key_configured"`
	KeySource      string             `json:"key_source,omitempty"` // "user", "server", "none"
	KeyHint        string             `json:"key_hint,omitempty"`
}

// ModelCatalogEntry is the public API payload returned by GET /api/v1/orchestrator/models.
type ModelCatalogEntry struct {
	Metadata     ModelMetadata     `json:"metadata"`
	Capabilities ModelCapabilities `json:"capabilities"`
	Availability AvailabilityInfo  `json:"availability"`
}

// GenerationRequest is the provider-agnostic input passed to any adapter.
type GenerationRequest struct {
	GenerationID   string            `json:"generation_id"`
	JobID          string            `json:"job_id"`
	UserID         string            `json:"user_id"`
	Operation      Operation         `json:"operation"`
	Prompt         string            `json:"prompt"`
	NegativePrompt string            `json:"negative_prompt,omitempty"`
	MediaURL       string            `json:"media_url,omitempty"`
	SourceVideoURL string            `json:"source_video_url,omitempty"`
	ReferenceFrame string            `json:"reference_frame,omitempty"`
	AspectRatio    string            `json:"aspect_ratio"`
	Resolution     string            `json:"resolution"`
	DurationSec    int               `json:"duration_sec"`
	OutputDir      string            `json:"output_dir"`
	APIKey         string            `json:"-"` // never logged or serialized
	Extra          map[string]string `json:"extra,omitempty"`
}

// SubmissionRef tracks an in-flight or completed adapter execution.
type SubmissionRef struct {
	ExternalID string
	VideoPath  string
	ModelName  string
	DurationMS int
}

// GenerationStatus represents the normalized lifecycle state of a submission.
type GenerationStatus struct {
	State        string // QUEUED, PROCESSING, COMPLETED, FAILED, CANCELLED
	Progress     int
	ErrorMessage string
}

// GenerationResult contains the finalized output file metadata.
type GenerationResult struct {
	VideoPath    string
	DurationMS   int
	ModelName    string
	CostUSD      float64
	ProviderUsed string
}

// ModelAdapter is the single standardized contract implemented by every provider.
type ModelAdapter interface {
	Metadata() ModelMetadata
	Capabilities() ModelCapabilities
	CheckAvailability(ctx context.Context, billingMode string, keyConfigured bool) AvailabilityInfo
	Submit(ctx context.Context, req GenerationRequest) (*SubmissionRef, error)
	GetStatus(ctx context.Context, ref *SubmissionRef) (*GenerationStatus, error)
	GetResult(ctx context.Context, ref *SubmissionRef) (*GenerationResult, error)
	Cancel(ctx context.Context, ref *SubmissionRef) error
}
