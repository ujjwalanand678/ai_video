package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFreeOnlyBlocksPaidAndRetiredModels(t *testing.T) {
	reg := NewRegistry(RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})

	sora, ok := reg.Get("openai/sora-2")
	if !ok {
		t.Fatal("expected sora entry in catalog")
	}
	if reg.IsAllowedByBilling(sora) {
		t.Fatal("retired Sora must never be allowed")
	}
	if _, err := sora.Submit(context.Background(), GenerationRequest{}); err == nil || ClassifyError(err) != ErrClassRetired {
		t.Fatalf("expected ErrClassRetired for Sora, got %v", err)
	}

	for _, paidID := range []string{"gemini/veo-flow", "fal-ai/kling-video/v3/standard", "fal-ai/ltx-video", "pollinations/wan", "runway/gen-4.5", "kling/kling-3.0", "pika/pika-api", "luma/ray", "replicate/video"} {
		a, ok := reg.Get(paidID)
		if !ok {
			t.Fatalf("missing adapter %s", paidID)
		}
		if reg.IsAllowedByBilling(a) {
			t.Fatalf("paid model %s must be blocked in FREE_ONLY mode", paidID)
		}
		avail := a.CheckAvailability(context.Background(), "FREE_ONLY", true)
		if avail.Status != StatusPaidAccessRequired {
			t.Fatalf("expected paid_access_required for %s, got %s", paidID, avail.Status)
		}
	}
}

func TestOpenSourceModelsDisabledWithoutInferenceURL(t *testing.T) {
	reg := NewRegistry(RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	wan, ok := reg.Get("wan-2.2/ti2v-5b")
	if !ok {
		t.Fatal("missing wan-2.2 adapter")
	}
	avail := wan.CheckAvailability(context.Background(), "FREE_ONLY", false)
	if avail.Status != StatusNotConfigured {
		t.Fatalf("expected integration_not_configured without GPU server URL, got %s", avail.Status)
	}
}

func TestClassifyErrorAndFallbackEligibility(t *testing.T) {
	cases := []struct {
		err      error
		want     ErrorClass
		fallback bool
	}{
		{errors.New("HTTP 403: Exhausted balance"), ErrClassPaidRequired, false},
		{errors.New("HTTP 429: limit: 0 on Free Tier"), ErrClassPaidRequired, false},
		{errors.New("HTTP 429: rate limit exceeded"), ErrClassRateLimited, false},
		{errors.New("content policy moderation blocked"), ErrClassModerationBlocked, false},
		{errors.New("HTTP 400: invalid prompt"), ErrClassInvalidInput, false},
		{errors.New("HTTP 503: service unavailable"), ErrClassNetworkTransient, true},
		{errors.New("quota exceeded"), ErrClassQuotaExhausted, true},
		{errors.New("operation timed out"), ErrClassTimeout, true},
		{errors.New("api key is not configured"), ErrClassNotConfigured, true},
	}
	for _, tc := range cases {
		got := ClassifyError(tc.err)
		if got != tc.want {
			t.Errorf("ClassifyError(%q) = %s, want %s", tc.err, got, tc.want)
		}
		if IsFallbackEligible(got) != tc.fallback {
			t.Errorf("IsFallbackEligible(%s) = %v, want %v", got, IsFallbackEligible(got), tc.fallback)
		}
	}
}

func TestListCatalogExposesStandardizedStatuses(t *testing.T) {
	reg := NewRegistry(RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	entries := reg.ListCatalog(context.Background(), KeyStateLookup{
		"json2video": {Configured: true, Source: "user", Hint: "••••1234"},
	})
	if len(entries) < 10 {
		t.Fatalf("expected full catalog, got %d entries", len(entries))
	}
	foundJ2V := false
	foundLocal := false
	for _, e := range entries {
		if e.Metadata.ID == "json2video/flux-movie" {
			foundJ2V = true
			if e.Availability.Status != StatusAvailable || e.Availability.KeyHint != "••••1234" {
				t.Fatalf("unexpected json2video availability: %+v", e.Availability)
			}
		}
		if e.Metadata.ID == "local-ffmpeg/zoompan-v1" {
			foundLocal = true
			if e.Availability.Status != StatusAvailable {
				t.Fatalf("expected local-ffmpeg available, got %+v", e.Availability)
			}
		}
	}
	if !foundJ2V || !foundLocal {
		t.Fatalf("missing expected entries: j2v=%v local=%v", foundJ2V, foundLocal)
	}
}

func TestRemoteInferenceHealthProbe(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"ready_models": []string{"wan-2.2"},
		})
	}))
	defer srv.Close()

	reg := NewRegistry(RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir(), InferenceBaseURL: srv.URL, InferenceAPIToken: "gpu_secret_tok"})
	wan, _ := reg.Get("wan-2.2/ti2v-5b")
	ltx, _ := reg.Get("ltx-video/self-hosted")

	if got := wan.CheckAvailability(context.Background(), "FREE_ONLY", false).Status; got != StatusAvailable {
		t.Fatalf("expected wan-2.2 available when reported ready, got %s", got)
	}
	if seenAuth != "Bearer gpu_secret_tok" {
		t.Fatalf("expected bearer token header on /health probe, got %q", seenAuth)
	}
	if got := ltx.CheckAvailability(context.Background(), "FREE_ONLY", false).Status; got != StatusNotConfigured {
		t.Fatalf("expected ltx-video integration_not_configured when not in ready_models, got %s", got)
	}

	srv.Close()
	regDown := NewRegistry(RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir(), InferenceBaseURL: srv.URL})
	wanDown, _ := regDown.Get("wan-2.2/ti2v-5b")
	if got := wanDown.CheckAvailability(context.Background(), "FREE_ONLY", false).Status; got != StatusTemporarilyUnavailable {
		t.Fatalf("expected temporarily_unavailable when server unreachable, got %s", got)
	}
}
