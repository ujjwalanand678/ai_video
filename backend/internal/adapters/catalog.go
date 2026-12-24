package adapters

import (
	"context"
	"strings"

	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/providers"
)

// RegistryConfig wires runtime settings into the standardized adapter registry.
type RegistryConfig struct {
	BillingMode       string // "FREE_ONLY" (default) or "ALLOW_PAID"
	StorageRoot       string
	InferenceBaseURL  string
	InferenceAPIToken string
	FalBaseURL        string
	GeminiBaseURL     string
	GeminiVeoModel    string
}

// Registry owns every registered ModelAdapter and enforces FREE_ONLY policy.
type Registry struct {
	billingMode string
	ordered     []ModelAdapter
	byID        map[string]ModelAdapter
}

// NewRegistry builds the complete capability registry with verified 2026
// free-tier statuses and honest disabled adapters for paid/retired providers.
func NewRegistry(cfg RegistryConfig) *Registry {
	mode := strings.ToUpper(strings.TrimSpace(cfg.BillingMode))
	if mode == "" {
		mode = "FREE_ONLY"
	}
	geminiModel := strings.TrimSpace(cfg.GeminiVeoModel)
	if geminiModel == "" {
		geminiModel = "gemini-omni-1.2-flash"
	}

	all := []ModelAdapter{
		// ── Free / Local utility ─────────────────────────────────────────────
		&localFFmpegAdapter{
			storageRoot: cfg.StorageRoot,
			meta: ModelMetadata{
				ID:             "local-ffmpeg/zoompan-v1",
				ProviderID:     "local-ffmpeg",
				ProviderName:   "Local FFmpeg",
				Category:       "local",
				ModelName:      "zoompan-v1",
				DisplayName:    "NEXA Motion Lite",
				Description:    "Local camera motion / zoompan utility ($0, always available, no AI human motion or speech).",
				BillingTier:    BillingFreeLocal,
				PricingSummary: "$0 local compute",
				Resolutions:    []string{"480p", "720p", "1080p"},
				MaxDurationSec: 15,
				SupportsAudio:  false,
				Priority:       100, // fallback safety net after real open/trial providers
				VerifiedFree:   true,
				IsGenerativeAI: false,
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoToVideo, OpVideoExtension, OpVideoEdit},
			},
		},

		// ── Verified trial / free-key adapters ───────────────────────────────
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "json2video/flux-movie",
				ProviderID:     "json2video",
				ProviderName:   "JSON2Video",
				Category:       "unified",
				ModelName:      "flux-schnell",
				DisplayName:    "JSON2Video AI",
				Description:    "Renders AI scene imagery (flux-schnell) into MP4 via JSON2Video v2 (free signup trial credits, no card required).",
				BillingTier:    BillingFreeTrial,
				PricingSummary: "Free trial credits (no card)",
				DocsURL:        "https://json2video.com/dashboard/api-keys/",
				RequiresKeyID:  "json2video",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 15,
				SupportsAudio:  false,
				Priority:       20,
				VerifiedFree:   true,
				IsGenerativeAI: true,
				ConfigNote:     "Add your free JSON2Video API key in Settings → AI Provider API Keys.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewJSON2VideoProvider(req.APIKey)
			},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "huggingface/flux-ffmpeg",
				ProviderID:     "huggingface",
				ProviderName:   "Hugging Face",
				Category:       "open_source",
				ModelName:      "black-forest-labs/FLUX.1-schnell",
				DisplayName:    "FLUX Motion",
				Description:    "Generates an AI scene via FLUX.1-schnell (free account token) and animates camera motion with FFmpeg.",
				BillingTier:    BillingFreeTrial,
				PricingSummary: "Free HF token (rate-limited)",
				DocsURL:        "https://huggingface.co/settings/tokens",
				RequiresKeyID:  "huggingface",
				Resolutions:    []string{"720p"},
				MaxDurationSec: 15,
				SupportsAudio:  false,
				Priority:       30,
				VerifiedFree:   true,
				IsGenerativeAI: true,
				ConfigNote:     "Add a free HUGGINGFACE_TOKEN in Settings → AI Provider API Keys.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewHuggingFaceProvider(req.APIKey), nil
			},
		},

		// ── Open-source self-hosted GPU models ───────────────────────────────
		&remoteInferenceAdapter{
			baseURL:  cfg.InferenceBaseURL,
			apiToken: cfg.InferenceAPIToken,
			path:     "/v1/wan/generate",
			meta: ModelMetadata{
				ID:             "wan-2.2/ti2v-5b",
				ProviderID:     "wan-2.2",
				ProviderName:   "Wan-AI (Self-Hosted)",
				Category:       "open_source",
				ModelName:      "TI2V-5B",
				DisplayName:    "Wan 2.2 TI2V-5B",
				Description:    "Apache 2.0 open-weights 720p T2V/I2V model. Requires remote GPU (24 GB VRAM official / 12–16 GB quantized).",
				BillingTier:    BillingSelfHosted,
				PricingSummary: "Self-hosted GPU compute",
				DocsURL:        "https://huggingface.co/Wan-AI",
				Resolutions:    []string{"480p", "720p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       10,
				VerifiedFree:   true,
				IsGenerativeAI: true,
				ConfigNote:     "Set INFERENCE_BASE_URL to a remote GPU server running Wan 2.2 TI2V-5B (this machine has 4 GB VRAM).",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoExtension},
			},
		},
		&remoteInferenceAdapter{
			baseURL:  cfg.InferenceBaseURL,
			apiToken: cfg.InferenceAPIToken,
			path:     "/v1/ltx/generate",
			meta: ModelMetadata{
				ID:             "ltx-video/self-hosted",
				ProviderID:     "ltx-video",
				ProviderName:   "Lightricks (Self-Hosted)",
				Category:       "open_source",
				ModelName:      "LTX-Video",
				DisplayName:    "LTX-Video",
				Description:    "Fast open-source DiT video generation model. Requires a remote GPU inference server.",
				BillingTier:    BillingSelfHosted,
				PricingSummary: "Self-hosted GPU compute",
				Resolutions:    []string{"480p", "720p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       12,
				VerifiedFree:   true,
				IsGenerativeAI: true,
				ConfigNote:     "Set INFERENCE_BASE_URL to a remote GPU server running LTX-Video.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo},
			},
		},
		&remoteInferenceAdapter{
			baseURL:  cfg.InferenceBaseURL,
			apiToken: cfg.InferenceAPIToken,
			path:     "/v1/skyreels/generate",
			meta: ModelMetadata{
				ID:             "self-hosted/skyreels-v3",
				ProviderID:     "skyreels",
				ProviderName:   "Skywork AI (Self-Hosted)",
				Category:       "open_source",
				ModelName:      "skyreels-v3",
				DisplayName:    "SkyReels V3",
				Description:    "Open-source multi-subject video model. Requires a remote GPU (16 GB+ VRAM).",
				BillingTier:    BillingSelfHosted,
				PricingSummary: "Self-hosted GPU compute",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       15,
				VerifiedFree:   true,
				IsGenerativeAI: true,
				ConfigNote:     "Set INFERENCE_BASE_URL to a remote GPU server running SkyReels V3.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoToVideo},
			},
		},

		// ── Paid-only adapters (hard-blocked in AI_BILLING_MODE=FREE_ONLY) ───
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "gemini/veo-flow",
				ProviderID:     "gemini",
				ProviderName:   "Google Gemini",
				Category:       "official",
				ModelName:      geminiModel,
				DisplayName:    "Google Veo / Gemini Omni 1.2",
				Description:    "Native video + synchronized audio via Google Gemini Interactions API. Paid tier required (Free Tier limit is 0).",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid API (Free Tier limit: 0)",
				DocsURL:        "https://aistudio.google.com/rate-limit",
				RequiresKeyID:  "gemini",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 15,
				SupportsAudio:  true,
				Priority:       5,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Disabled in FREE_ONLY mode: Gemini video returned HTTP 429 (limit: 0 on Free Tier). Paid billing required.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoExtension},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewGeminiProvider(
					req.APIKey,
					providers.WithGeminiBaseURL(cfg.GeminiBaseURL),
					providers.WithGeminiDefaultModel(geminiModel),
				)
			},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "fal-ai/kling-video/v3/standard",
				ProviderID:     "fal_ai",
				ProviderName:   "fal.ai",
				Category:       "unified",
				ModelName:      "fal-ai/kling-video/v3/standard",
				DisplayName:    "Kling 3.0 Standard (fal.ai)",
				Description:    "Realistic human motion and native audio via fal.ai Queue API. Requires paid balance.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid balance required",
				DocsURL:        "https://fal.ai/dashboard/billing",
				RequiresKeyID:  "fal_ai",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 15,
				SupportsAudio:  true,
				Priority:       6,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Disabled in FREE_ONLY mode: fal.ai returned HTTP 403 (Exhausted balance). Paid balance required.",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewFalProvider(
					req.APIKey,
					providers.WithFalBaseURL(cfg.FalBaseURL),
					providers.WithFalAudio(true),
				)
			},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "fal-ai/ltx-video",
				ProviderID:     "fal_ai",
				ProviderName:   "fal.ai",
				Category:       "unified",
				ModelName:      "fal-ai/ltx-video",
				DisplayName:    "LTX-Video Fast (fal.ai)",
				Description:    "Fast open-weights LTX-Video hosted on fal.ai. Requires paid fal.ai balance.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid balance required",
				DocsURL:        "https://fal.ai/dashboard/billing",
				RequiresKeyID:  "fal_ai",
				Resolutions:    []string{"480p", "720p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       8,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Disabled in FREE_ONLY mode: fal.ai returned HTTP 403 (Exhausted balance).",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewFalProvider(
					req.APIKey,
					providers.WithFalBaseURL(cfg.FalBaseURL),
					providers.WithFalAudio(false),
				)
			},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "pollinations/wan",
				ProviderID:     "pollinations",
				ProviderName:   "Pollinations",
				Category:       "unified",
				ModelName:      "wan",
				DisplayName:    "Wan 2.1 (Pollinations)",
				Description:    "Wan video generation via Pollinations. Live test confirmed paid balance only ($0.50+ per clip).",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid balance only ($0.50+/clip)",
				DocsURL:        "https://enter.pollinations.ai/top-up",
				RequiresKeyID:  "pollinations",
				Resolutions:    []string{"720p"},
				MaxDurationSec: 15,
				SupportsAudio:  false,
				Priority:       9,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Disabled in FREE_ONLY mode: Pollinations returned HTTP 402 (paid balance only; 0 free video models).",
			},
			caps: ModelCapabilities{
				Operations: []Operation{OpTextToVideo, OpImageToVideo},
			},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewPollinationsProvider(req.APIKey)
			},
		},

		// ── Official & unified paid-only adapters (blocked in FREE_ONLY mode) ─
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "runway/gen-4.5",
				ProviderID:     "runway",
				ProviderName:   "Runway",
				Category:       "official",
				ModelName:      "gen4_turbo",
				DisplayName:    "Runway Gen-4.5",
				Description:    "Official Runway REST API adapter (/v1/image_to_video). Separate paid API billing required.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid API (no free tier)",
				DocsURL:        "https://docs.dev.runwayml.com",
				RequiresKeyID:  "runway",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       50,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Paid API access required. Runway web credits cannot be used with API keys.",
			},
			caps: ModelCapabilities{Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoToVideo}},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewRunwayProvider(req.APIKey)
			},
		},
		&disabledAdapter{
			meta: ModelMetadata{
				ID:             "kling/kling-3.0",
				ProviderID:     "kling",
				ProviderName:   "Kling AI",
				Category:       "official",
				ModelName:      "kling-3.0",
				DisplayName:    "Kling AI 3.0 (Direct)",
				Description:    "Official Kling developer API adapter stub. Prepaid packs required (web daily credits are web-only).",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid API (no free tier)",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 10,
				SupportsAudio:  true,
				Priority:       51,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Paid API access required. Kling's daily web credits do not apply to the developer API.",
			},
			caps: ModelCapabilities{Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoToVideo, OpVideoExtension}},
		},
		&disabledAdapter{
			meta: ModelMetadata{
				ID:             "pika/pika-api",
				ProviderID:     "pika",
				ProviderName:   "Pika",
				Category:       "official",
				ModelName:      "pika",
				DisplayName:    "Pika",
				Description:    "Pika adapter stub. No free public developer API tier.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid / partner API only",
				Resolutions:    []string{"720p"},
				MaxDurationSec: 5,
				SupportsAudio:  false,
				Priority:       52,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Paid or partner API access required.",
			},
			caps: ModelCapabilities{Operations: []Operation{OpTextToVideo, OpImageToVideo}},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "luma/ray",
				ProviderID:     "luma",
				ProviderName:   "Luma AI",
				Category:       "official",
				ModelName:      "ray-2",
				DisplayName:    "Luma Ray",
				Description:    "Official Luma Dream Machine API adapter (/dream-machine/v1/generations). Pay-as-you-go per second.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid API (per second)",
				DocsURL:        "https://docs.lumalabs.ai",
				RequiresKeyID:  "luma",
				Resolutions:    []string{"720p", "1080p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       53,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Paid Luma API billing required.",
			},
			caps: ModelCapabilities{Operations: []Operation{OpTextToVideo, OpImageToVideo, OpVideoExtension}},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewLumaProvider(req.APIKey)
			},
		},
		&providerWrapperAdapter{
			meta: ModelMetadata{
				ID:             "replicate/video",
				ProviderID:     "replicate",
				ProviderName:   "Replicate",
				Category:       "unified",
				ModelName:      "wan-video/wan-2.1-1.3b",
				DisplayName:    "Replicate (Wan / LTX)",
				Description:    "Official Replicate Predictions API adapter. Pay-as-you-go GPU billing required.",
				BillingTier:    BillingPaidOnly,
				PricingSummary: "Paid API (pay-as-you-go)",
				DocsURL:        "https://replicate.com/docs",
				RequiresKeyID:  "replicate",
				Resolutions:    []string{"480p", "720p"},
				MaxDurationSec: 10,
				SupportsAudio:  false,
				Priority:       54,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				ConfigNote:     "Paid Replicate API billing required.",
			},
			caps: ModelCapabilities{Operations: []Operation{OpTextToVideo, OpImageToVideo}},
			builder: func(req GenerationRequest) (providers.VideoProvider, error) {
				return providers.NewReplicateProvider(req.APIKey)
			},
		},
		&disabledAdapter{
			meta: ModelMetadata{
				ID:             "openai/sora-2",
				ProviderID:     "sora",
				ProviderName:   "OpenAI",
				Category:       "official",
				ModelName:      "sora-2",
				DisplayName:    "OpenAI Sora 2",
				Description:    "Retired permanently on September 24, 2026 (all API endpoints return 410 Gone).",
				BillingTier:    BillingRetired,
				PricingSummary: "Retired / Unavailable",
				Resolutions:    []string{},
				MaxDurationSec: 0,
				SupportsAudio:  false,
				Priority:       999,
				VerifiedFree:   false,
				IsGenerativeAI: true,
				Retired:        true,
				ConfigNote:     "OpenAI Sora API was permanently shut down on Sep 24, 2026. Disabled and unsupported.",
			},
			caps: ModelCapabilities{Operations: []Operation{}},
		},
	}

	byID := make(map[string]ModelAdapter, len(all))
	for _, a := range all {
		byID[a.Metadata().ID] = a
	}
	return &Registry{
		billingMode: mode,
		ordered:     all,
		byID:        byID,
	}
}

// RegistryConfigFromConfig constructs RegistryConfig from backend config.Config.
func RegistryConfigFromConfig(cfg *config.Config) RegistryConfig {
	return RegistryConfig{
		BillingMode:       cfg.AIBillingMode,
		StorageRoot:       cfg.MediaStoragePath,
		InferenceBaseURL:  cfg.InferenceBaseURL,
		InferenceAPIToken: cfg.InferenceAPIToken,
		FalBaseURL:        cfg.FalBaseURL,
		GeminiBaseURL:     cfg.GeminiBaseURL,
		GeminiVeoModel:    cfg.GeminiVeoModel,
	}
}

// BillingMode returns the active billing mode ("FREE_ONLY" or "ALLOW_PAID").
func (r *Registry) BillingMode() string { return r.billingMode }

// IsFreeOnly reports whether paid providers are strictly blocked.
func (r *Registry) IsFreeOnly() bool { return strings.EqualFold(r.billingMode, "FREE_ONLY") }

// Get looks up an adapter by model ID.
func (r *Registry) Get(modelID string) (ModelAdapter, bool) {
	a, ok := r.byID[strings.TrimSpace(modelID)]
	return a, ok
}

// All returns every registered adapter in deterministic order.
func (r *Registry) All() []ModelAdapter {
	out := make([]ModelAdapter, len(r.ordered))
	copy(out, r.ordered)
	return out
}

// NewCustomRegistryForTest builds a Registry containing only the given adapters.
func NewCustomRegistryForTest(billingMode string, items ...ModelAdapter) *Registry {
	byID := make(map[string]ModelAdapter, len(items))
	for _, a := range items {
		byID[a.Metadata().ID] = a
	}
	return &Registry{
		billingMode: billingMode,
		ordered:     items,
		byID:        byID,
	}
}

// IsAllowedByBilling reports whether a model may execute under the active billing mode.
func (r *Registry) IsAllowedByBilling(a ModelAdapter) bool {
	m := a.Metadata()
	if m.Retired {
		return false
	}
	if r.IsFreeOnly() && m.BillingTier == BillingPaidOnly {
		return false
	}
	return true
}

// KeyStateLookup returns whether a given provider key ID is configured plus source/hint.
type KeyStateLookup map[string]struct {
	Configured bool
	Source     string
	Hint       string
}

// ListCatalog builds the full capability + live availability snapshot.
func (r *Registry) ListCatalog(ctx context.Context, keys KeyStateLookup) []ModelCatalogEntry {
	out := make([]ModelCatalogEntry, 0, len(r.ordered))
	for _, a := range r.ordered {
		meta := a.Metadata()
		keyCfg := false
		keySrc := "none"
		keyHint := ""
		if meta.RequiresKeyID != "" {
			if st, ok := keys[meta.RequiresKeyID]; ok {
				keyCfg = st.Configured
				keySrc = st.Source
				keyHint = st.Hint
			}
		} else if meta.BillingTier == BillingFreeLocal {
			keyCfg = true
			keySrc = "local"
		}
		avail := a.CheckAvailability(ctx, r.billingMode, keyCfg)
		avail.KeySource = keySrc
		avail.KeyHint = keyHint
		out = append(out, ModelCatalogEntry{
			Metadata:     meta,
			Capabilities: a.Capabilities(),
			Availability: avail,
		})
	}
	return out
}
