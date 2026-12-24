package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/providers"
)

// localFFmpegAdapter wraps the existing local FFmpeg FreeProvider cleanly.
type localFFmpegAdapter struct {
	meta        ModelMetadata
	caps        ModelCapabilities
	storageRoot string
}

func (a *localFFmpegAdapter) Metadata() ModelMetadata         { return a.meta }
func (a *localFFmpegAdapter) Capabilities() ModelCapabilities { return a.caps }
func (a *localFFmpegAdapter) CheckAvailability(_ context.Context, _ string, _ bool) AvailabilityInfo {
	return AvailabilityInfo{
		Status:        StatusAvailable,
		Reason:        "Runs locally via FFmpeg ($0, no external API key required).",
		KeyConfigured: true,
		KeySource:     "local",
	}
}
func (a *localFFmpegAdapter) Submit(ctx context.Context, req GenerationRequest) (*SubmissionRef, error) {
	if !a.caps.Supports(req.Operation) {
		return nil, NewProviderError(ErrClassUnsupportedOp, fmt.Sprintf("%s does not support %s", a.meta.ID, req.Operation), nil)
	}
	var sourceMediaPath string
	rawRef := req.ReferenceFrame
	if rawRef == "" {
		rawRef = req.MediaURL
	}
	if rawRef == "" && req.Operation == OpVideoToVideo {
		rawRef = req.SourceVideoURL
	}
	if rawRef != "" {
		resolved, err := resolveSafeStoragePath(a.storageRoot, rawRef)
		if err != nil {
			return nil, NewProviderError(ErrClassInvalidInput, err.Error(), err)
		}
		if _, statErr := os.Stat(resolved); statErr != nil {
			return nil, NewProviderError(ErrClassInvalidInput, fmt.Sprintf("source media not found: %v", statErr), statErr)
		}
		sourceMediaPath = resolved
	}
	outPath := filepath.Join(req.OutputDir, req.JobID+".mp4")
	jobType := string(req.Operation)
	if req.Operation == OpVideoExtension {
		jobType = "image_to_video"
	}
	fp := providers.NewFreeProvider()
	_, durMS, err := fp.Generate(ctx, req.Prompt, jobType, req.DurationSec, req.AspectRatio, sourceMediaPath, outPath)
	if err != nil {
		return nil, NewProviderError(ClassifyError(err), err.Error(), err)
	}
	return &SubmissionRef{
		ExternalID: req.JobID,
		VideoPath:  outPath,
		ModelName:  a.meta.ID,
		DurationMS: durMS,
	}, nil
}
func (a *localFFmpegAdapter) GetStatus(_ context.Context, ref *SubmissionRef) (*GenerationStatus, error) {
	return &GenerationStatus{State: "COMPLETED", Progress: 100}, nil
}
func (a *localFFmpegAdapter) GetResult(_ context.Context, ref *SubmissionRef) (*GenerationResult, error) {
	return &GenerationResult{
		VideoPath:    ref.VideoPath,
		DurationMS:   ref.DurationMS,
		ModelName:    ref.ModelName,
		CostUSD:      0,
		ProviderUsed: a.meta.ID,
	}, nil
}
func (a *localFFmpegAdapter) Cancel(_ context.Context, _ *SubmissionRef) error {
	return NewProviderError(ErrClassUnsupportedOp, "local synchronous FFmpeg task cannot be cancelled after completion", nil)
}

// providerWrapperAdapter adapts any existing providers.VideoProvider to ModelAdapter
// while strictly enforcing AI_BILLING_MODE=FREE_ONLY and capability checks.
type providerWrapperAdapter struct {
	meta    ModelMetadata
	caps    ModelCapabilities
	builder func(req GenerationRequest) (providers.VideoProvider, error)
}

func (a *providerWrapperAdapter) Metadata() ModelMetadata         { return a.meta }
func (a *providerWrapperAdapter) Capabilities() ModelCapabilities { return a.caps }
func (a *providerWrapperAdapter) CheckAvailability(_ context.Context, billingMode string, keyConfigured bool) AvailabilityInfo {
	if a.meta.Retired {
		return AvailabilityInfo{
			Status: StatusNotConfigured,
			Reason: a.meta.ConfigNote,
		}
	}
	if strings.EqualFold(billingMode, "FREE_ONLY") && a.meta.BillingTier == BillingPaidOnly {
		return AvailabilityInfo{
			Status:        StatusPaidAccessRequired,
			Reason:        a.meta.ConfigNote,
			KeyConfigured: keyConfigured,
		}
	}
	if !keyConfigured {
		return AvailabilityInfo{
			Status:        StatusNotConfigured,
			Reason:        a.meta.ConfigNote,
			KeyConfigured: false,
		}
	}
	return AvailabilityInfo{
		Status:        StatusAvailable,
		Reason:        "Provider key is configured.",
		KeyConfigured: true,
	}
}
func (a *providerWrapperAdapter) Submit(ctx context.Context, req GenerationRequest) (*SubmissionRef, error) {
	if a.meta.Retired {
		return nil, NewProviderError(ErrClassRetired, a.meta.ConfigNote, nil)
	}
	if !a.caps.Supports(req.Operation) {
		return nil, NewProviderError(ErrClassUnsupportedOp, fmt.Sprintf("%s does not support %s", a.meta.ID, req.Operation), nil)
	}
	p, err := a.builder(req)
	if err != nil {
		return nil, NewProviderError(ClassifyError(err), err.Error(), err)
	}
	jobType := string(req.Operation)
	mediaURL := req.MediaURL
	if req.Operation == OpVideoExtension && req.ReferenceFrame != "" {
		jobType = "image_to_video"
		mediaURL = req.ReferenceFrame
	}
	res, err := p.Generate(ctx, providers.InferenceRequest{
		JobID:       req.JobID,
		Prompt:      req.Prompt,
		Type:        jobType,
		Model:       a.meta.ModelName,
		MediaURL:    mediaURL,
		DurationSec: req.DurationSec,
		AspectRatio: req.AspectRatio,
	}, req.OutputDir)
	if err != nil {
		return nil, NewProviderError(ClassifyError(err), err.Error(), err)
	}
	return &SubmissionRef{
		ExternalID: req.JobID,
		VideoPath:  res.VideoPath,
		ModelName:  res.ModelName,
		DurationMS: res.DurationMS,
	}, nil
}
func (a *providerWrapperAdapter) GetStatus(_ context.Context, _ *SubmissionRef) (*GenerationStatus, error) {
	return &GenerationStatus{State: "COMPLETED", Progress: 100}, nil
}
func (a *providerWrapperAdapter) GetResult(_ context.Context, ref *SubmissionRef) (*GenerationResult, error) {
	return &GenerationResult{
		VideoPath:    ref.VideoPath,
		DurationMS:   ref.DurationMS,
		ModelName:    ref.ModelName,
		CostUSD:      0,
		ProviderUsed: ref.ModelName,
	}, nil
}
func (a *providerWrapperAdapter) Cancel(_ context.Context, _ *SubmissionRef) error {
	return NewProviderError(ErrClassUnsupportedOp, "cancellation is not supported by this adapter", nil)
}

// disabledAdapter represents structured, non-active adapters for paid-only,
// unconfigured, or retired providers so the catalog stays complete and honest.
type disabledAdapter struct {
	meta ModelMetadata
	caps ModelCapabilities
}

func (a *disabledAdapter) Metadata() ModelMetadata         { return a.meta }
func (a *disabledAdapter) Capabilities() ModelCapabilities { return a.caps }
func (a *disabledAdapter) CheckAvailability(_ context.Context, _ string, keyConfigured bool) AvailabilityInfo {
	if a.meta.Retired {
		return AvailabilityInfo{Status: StatusNotConfigured, Reason: a.meta.ConfigNote}
	}
	if a.meta.BillingTier == BillingPaidOnly {
		return AvailabilityInfo{Status: StatusPaidAccessRequired, Reason: a.meta.ConfigNote, KeyConfigured: keyConfigured}
	}
	return AvailabilityInfo{Status: StatusNotConfigured, Reason: a.meta.ConfigNote, KeyConfigured: keyConfigured}
}
func (a *disabledAdapter) Submit(_ context.Context, _ GenerationRequest) (*SubmissionRef, error) {
	if a.meta.Retired {
		return nil, NewProviderError(ErrClassRetired, a.meta.ConfigNote, nil)
	}
	if a.meta.BillingTier == BillingPaidOnly {
		return nil, NewProviderError(ErrClassPaidRequired, a.meta.ConfigNote, nil)
	}
	return nil, NewProviderError(ErrClassNotConfigured, a.meta.ConfigNote, nil)
}
func (a *disabledAdapter) GetStatus(_ context.Context, _ *SubmissionRef) (*GenerationStatus, error) {
	return nil, NewProviderError(ErrClassNotConfigured, a.meta.ConfigNote, nil)
}
func (a *disabledAdapter) GetResult(_ context.Context, _ *SubmissionRef) (*GenerationResult, error) {
	return nil, NewProviderError(ErrClassNotConfigured, a.meta.ConfigNote, nil)
}
func (a *disabledAdapter) Cancel(_ context.Context, _ *SubmissionRef) error {
	return NewProviderError(ErrClassUnsupportedOp, "adapter is disabled", nil)
}

// remoteInferenceAdapter targets an optional self-hosted GPU inference server
// hosting open-source models (Wan 2.2 TI2V-5B, LTX-Video, SkyReels V3).
// CheckAvailability probes GET <baseURL>/health with a 15-second cache so the
// UI reflects real GPU readiness instead of assuming availability blindly.
type remoteInferenceAdapter struct {
	meta     ModelMetadata
	caps     ModelCapabilities
	baseURL  string
	apiToken string
	path     string

	mu            sync.Mutex
	cachedAt      time.Time
	cachedAvail   AvailabilityInfo
	hasCachedInfo bool
}

type inferenceHealthPayload struct {
	Status      string   `json:"status"`
	ReadyModels []string `json:"ready_models"`
}

func (a *remoteInferenceAdapter) Metadata() ModelMetadata         { return a.meta }
func (a *remoteInferenceAdapter) Capabilities() ModelCapabilities { return a.caps }
func (a *remoteInferenceAdapter) CheckAvailability(ctx context.Context, _ string, _ bool) AvailabilityInfo {
	base := strings.TrimRight(strings.TrimSpace(a.baseURL), "/")
	if base == "" {
		return AvailabilityInfo{
			Status:        StatusNotConfigured,
			Reason:        a.meta.ConfigNote,
			KeyConfigured: false,
		}
	}

	a.mu.Lock()
	if a.hasCachedInfo && time.Since(a.cachedAt) < 15*time.Second {
		info := a.cachedAvail
		a.mu.Unlock()
		return info
	}
	a.mu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return AvailabilityInfo{Status: StatusNotConfigured, Reason: err.Error(), KeyConfigured: false}
	}
	if a.apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+a.apiToken)
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	var info AvailabilityInfo
	if err != nil {
		info = AvailabilityInfo{
			Status:        StatusTemporarilyUnavailable,
			Reason:        fmt.Sprintf("Remote GPU inference server unreachable (%v).", err),
			KeyConfigured: true,
		}
	} else {
		defer resp.Body.Close()
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusNotFound {
			info = AvailabilityInfo{
				Status:        StatusTemporarilyUnavailable,
				Reason:        fmt.Sprintf("Inference server /health returned HTTP %d.", resp.StatusCode),
				KeyConfigured: true,
			}
		} else {
			var hp inferenceHealthPayload
			if decErr := json.NewDecoder(resp.Body).Decode(&hp); decErr != nil {
				info = AvailabilityInfo{
					Status:        StatusTemporarilyUnavailable,
					Reason:        "Invalid /health JSON response from inference server.",
					KeyConfigured: true,
				}
			} else {
				ready := false
				for _, m := range hp.ReadyModels {
					if strings.EqualFold(m, a.meta.ProviderID) || strings.EqualFold(m, a.meta.ModelName) {
						ready = true
						break
					}
				}
				if ready {
					info = AvailabilityInfo{
						Status:        StatusAvailable,
						Reason:        "Remote GPU inference server online and model ready.",
						KeyConfigured: true,
					}
				} else {
					info = AvailabilityInfo{
						Status:        StatusNotConfigured,
						Reason:        fmt.Sprintf("Inference server online, but %s weights/GPU are not ready.", a.meta.DisplayName),
						KeyConfigured: true,
					}
				}
			}
		}
	}

	a.mu.Lock()
	a.cachedAvail = info
	a.cachedAt = time.Now()
	a.hasCachedInfo = true
	a.mu.Unlock()
	return info
}
func (a *remoteInferenceAdapter) Submit(ctx context.Context, req GenerationRequest) (*SubmissionRef, error) {
	if strings.TrimSpace(a.baseURL) == "" {
		return nil, NewProviderError(ErrClassNotConfigured, a.meta.ConfigNote, nil)
	}
	if !a.caps.Supports(req.Operation) {
		return nil, NewProviderError(ErrClassUnsupportedOp, fmt.Sprintf("%s does not support %s", a.meta.ID, req.Operation), nil)
	}
	endpoint := strings.TrimRight(a.baseURL, "/") + a.path
	p, err := providers.NewInferenceProvider(endpoint, providers.WithInferenceToken(a.apiToken))
	if err != nil {
		return nil, NewProviderError(ErrClassNotConfigured, err.Error(), err)
	}
	ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	jobType := string(req.Operation)
	mediaURL := req.MediaURL
	if req.Operation == OpVideoExtension && req.ReferenceFrame != "" {
		jobType = "image_to_video"
		mediaURL = req.ReferenceFrame
	}
	res, err := p.Generate(ctxTimeout, providers.InferenceRequest{
		JobID:          req.JobID,
		Prompt:         req.Prompt,
		NegativePrompt: req.NegativePrompt,
		Type:           jobType,
		Model:          a.meta.ModelName,
		MediaURL:       mediaURL,
		DurationSec:    req.DurationSec,
		AspectRatio:    req.AspectRatio,
		Resolution:     req.Resolution,
	}, req.OutputDir)
	if err != nil {
		return nil, NewProviderError(ClassifyError(err), err.Error(), err)
	}
	return &SubmissionRef{
		ExternalID: req.JobID,
		VideoPath:  res.VideoPath,
		ModelName:  res.ModelName,
		DurationMS: res.DurationMS,
	}, nil
}
func (a *remoteInferenceAdapter) GetStatus(_ context.Context, _ *SubmissionRef) (*GenerationStatus, error) {
	return &GenerationStatus{State: "COMPLETED", Progress: 100}, nil
}
func (a *remoteInferenceAdapter) GetResult(_ context.Context, ref *SubmissionRef) (*GenerationResult, error) {
	return &GenerationResult{
		VideoPath:    ref.VideoPath,
		DurationMS:   ref.DurationMS,
		ModelName:    ref.ModelName,
		CostUSD:      0,
		ProviderUsed: a.meta.ID,
	}, nil
}
func (a *remoteInferenceAdapter) Cancel(_ context.Context, _ *SubmissionRef) error {
	return NewProviderError(ErrClassUnsupportedOp, "cancellation is not supported by remote inference adapter", nil)
}

func resolveSafeStoragePath(root, mediaURL string) (string, error) {
	rel := strings.TrimPrefix(mediaURL, "/")
	if strings.HasPrefix(rel, "media/") {
		rel = strings.TrimPrefix(rel, "media/")
	}
	cleanedRoot := filepath.Clean(root)
	candidate := filepath.Clean(filepath.Join(cleanedRoot, rel))
	if !strings.HasPrefix(candidate+string(os.PathSeparator), cleanedRoot+string(os.PathSeparator)) {
		return "", fmt.Errorf("invalid media path: escapes storage root")
	}
	return candidate, nil
}
