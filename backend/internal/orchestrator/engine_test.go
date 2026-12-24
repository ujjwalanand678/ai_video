package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
)

// fakeAdapter implements adapters.ModelAdapter for deterministic Execute() tests.
type fakeAdapter struct {
	meta       adapters.ModelMetadata
	caps       adapters.ModelCapabilities
	submitErr  error
	videoPath  string
	calls      int
}

func (f *fakeAdapter) Metadata() adapters.ModelMetadata         { return f.meta }
func (f *fakeAdapter) Capabilities() adapters.ModelCapabilities { return f.caps }
func (f *fakeAdapter) CheckAvailability(_ context.Context, _ string, _ bool) adapters.AvailabilityInfo {
	return adapters.AvailabilityInfo{Status: adapters.StatusAvailable, KeyConfigured: true}
}
func (f *fakeAdapter) Submit(_ context.Context, req adapters.GenerationRequest) (*adapters.SubmissionRef, error) {
	f.calls++
	if f.submitErr != nil {
		return nil, f.submitErr
	}
	return &adapters.SubmissionRef{ExternalID: req.JobID, VideoPath: f.videoPath, ModelName: f.meta.ID, DurationMS: 5000}, nil
}
func (f *fakeAdapter) GetStatus(_ context.Context, _ *adapters.SubmissionRef) (*adapters.GenerationStatus, error) {
	return &adapters.GenerationStatus{State: "COMPLETED", Progress: 100}, nil
}
func (f *fakeAdapter) GetResult(_ context.Context, ref *adapters.SubmissionRef) (*adapters.GenerationResult, error) {
	return &adapters.GenerationResult{VideoPath: ref.VideoPath, DurationMS: ref.DurationMS, ModelName: ref.ModelName, CostUSD: 0, ProviderUsed: f.meta.ID}, nil
}
func (f *fakeAdapter) Cancel(_ context.Context, _ *adapters.SubmissionRef) error { return nil }

func TestSelectCandidatesBlocksPaidWhenAutoSwitchOff(t *testing.T) {
	reg := adapters.NewRegistry(adapters.RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	eng := New(reg)

	_, err := eng.SelectCandidates(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hello"},
		PreferredModel: "gemini/veo-flow",
		AutoSwitch:     false,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassPaidRequired {
		t.Fatalf("expected paid_required error, got %v", err)
	}
}

func TestAutoSwitchFallsBackFromPaidToFreeOnly(t *testing.T) {
	reg := adapters.NewRegistry(adapters.RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	eng := New(reg)

	candidates, err := eng.SelectCandidates(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hello"},
		PreferredModel: "gemini/veo-flow",
		AutoSwitch:     true,
		KeyLookup:      adapters.KeyStateLookup{},
	})
	if err != nil {
		t.Fatalf("SelectCandidates: %v", err)
	}
	if len(candidates) == 0 {
		t.Fatal("expected at least one free fallback candidate")
	}
	for _, c := range candidates {
		if c.Metadata().BillingTier == adapters.BillingPaidOnly || c.Metadata().Retired {
			t.Fatalf("paid/retired model leaked into fallback candidates: %s", c.Metadata().ID)
		}
	}
	if candidates[0].Metadata().ID != "local-ffmpeg/zoompan-v1" {
		t.Fatalf("expected local-ffmpeg fallback, got %s", candidates[0].Metadata().ID)
	}
}

func TestAutoSwitchNeverRetriesModerationOrInvalid(t *testing.T) {
	if adapters.IsFallbackEligible(adapters.ErrClassModerationBlocked) {
		t.Fatal("moderation errors must never trigger fallback")
	}
	if adapters.IsFallbackEligible(adapters.ErrClassInvalidInput) {
		t.Fatal("invalid input errors must never trigger fallback")
	}
	if adapters.IsFallbackEligible(adapters.ErrClassRateLimited) {
		t.Fatal("rate limit errors must never bypass limits via fallback")
	}
	if adapters.IsFallbackEligible(adapters.ErrClassPaidRequired) {
		t.Fatal("paid_required must not blindly retry unless orchestrated explicitly")
	}
}

func TestRetiredSoraAlwaysRejectedEvenWithAutoSwitch(t *testing.T) {
	reg := adapters.NewRegistry(adapters.RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	eng := New(reg)

	_, err := eng.SelectCandidates(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hello"},
		PreferredModel: "openai/sora-2",
		AutoSwitch:     true,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassRetired {
		t.Fatalf("expected retired error for Sora, got %v", err)
	}
}

func TestDoubleLockPaidAuthorizationGuard(t *testing.T) {
	// Lock 1: FREE_ONLY blocks paid models even when AllowPaidOverride=true.
	freeReg := adapters.NewRegistry(adapters.RegistryConfig{BillingMode: "FREE_ONLY", StorageRoot: t.TempDir()})
	freeEng := New(freeReg)
	_, err := freeEng.SelectCandidates(context.Background(), ExecutionInput{
		Request:           adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hi"},
		PreferredModel:    "runway/gen-4.5",
		AutoSwitch:        false,
		AllowPaidOverride: true,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassPaidRequired {
		t.Fatalf("FREE_ONLY must ignore AllowPaidOverride, got %v", err)
	}

	// Lock 2: ALLOW_PAID still blocks paid models unless AllowPaidOverride=true.
	paidReg := adapters.NewRegistry(adapters.RegistryConfig{BillingMode: "ALLOW_PAID", StorageRoot: t.TempDir()})
	paidEng := New(paidReg)
	_, err = paidEng.SelectCandidates(context.Background(), ExecutionInput{
		Request:           adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hi"},
		PreferredModel:    "runway/gen-4.5",
		AutoSwitch:        false,
		AllowPaidOverride: false,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassPaidRequired {
		t.Fatalf("ALLOW_PAID must still require explicit AllowPaidOverride, got %v", err)
	}

	// Never auto-select paid models as fallback candidates even in ALLOW_PAID mode.
	cands, err := paidEng.SelectCandidates(context.Background(), ExecutionInput{
		Request:           adapters.GenerationRequest{Operation: adapters.OpTextToVideo, Prompt: "hi"},
		PreferredModel:    "runway/gen-4.5",
		AutoSwitch:        true,
		AllowPaidOverride: true,
	})
	if err != nil {
		t.Fatalf("SelectCandidates: %v", err)
	}
	for i := 1; i < len(cands); i++ {
		if cands[i].Metadata().BillingTier == adapters.BillingPaidOnly {
			t.Fatalf("paid model leaked into fallback slot: %s", cands[i].Metadata().ID)
		}
	}
}

func TestExecuteFallbackAndNoRetryRules(t *testing.T) {
	// 1. Transient error on preferred adapter falls back automatically via Execute().
	primary := &fakeAdapter{
		meta:      adapters.ModelMetadata{ID: "mock/primary", ProviderID: "mock", BillingTier: adapters.BillingFreeTrial, Priority: 1},
		caps:      adapters.ModelCapabilities{Operations: []adapters.Operation{adapters.OpTextToVideo}},
		submitErr: adapters.NewProviderError(adapters.ErrClassNetworkTransient, "HTTP 503 temporary outage", errors.New("503")),
	}
	backup := &fakeAdapter{
		meta:      adapters.ModelMetadata{ID: "mock/backup", ProviderID: "mock-b", BillingTier: adapters.BillingFreeLocal, Priority: 2},
		caps:      adapters.ModelCapabilities{Operations: []adapters.Operation{adapters.OpTextToVideo}},
		videoPath: "/tmp/ok.mp4",
	}
	reg := adapters.NewCustomRegistryForTest("FREE_ONLY", primary, backup)
	eng := New(reg)

	out, err := eng.Execute(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{JobID: "j1", Operation: adapters.OpTextToVideo, Prompt: "wave"},
		PreferredModel: "mock/primary",
		AutoSwitch:     true,
		MaxAttempts:    3,
	})
	if err != nil {
		t.Fatalf("expected fallback success, got %v", err)
	}
	if !out.FallbackUsed || out.SelectedID != "mock/backup" || len(out.Attempts) != 2 || len(out.Switches) != 1 {
		t.Fatalf("unexpected fallback output: selected=%s attempts=%d switches=%d fallback=%v", out.SelectedID, len(out.Attempts), len(out.Switches), out.FallbackUsed)
	}

	// 2. Moderation error stops immediately with zero fallback and zero retries.
	modFail := &fakeAdapter{
		meta:      adapters.ModelMetadata{ID: "mock/mod", ProviderID: "mock", BillingTier: adapters.BillingFreeTrial, Priority: 1},
		caps:      adapters.ModelCapabilities{Operations: []adapters.Operation{adapters.OpTextToVideo}},
		submitErr: adapters.NewProviderError(adapters.ErrClassModerationBlocked, "content policy blocked", nil),
	}
	backup.calls = 0
	engMod := New(adapters.NewCustomRegistryForTest("FREE_ONLY", modFail, backup))
	outMod, err := engMod.Execute(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{JobID: "j2", Operation: adapters.OpTextToVideo, Prompt: "bad"},
		PreferredModel: "mock/mod",
		AutoSwitch:     true,
		MaxAttempts:    3,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassModerationBlocked {
		t.Fatalf("expected moderation error, got %v", err)
	}
	if len(outMod.Attempts) != 1 || len(outMod.Switches) != 0 || backup.calls != 0 {
		t.Fatalf("moderation error must not retry or fall back: attempts=%d switches=%d backupCalls=%d", len(outMod.Attempts), len(outMod.Switches), backup.calls)
	}

	// 3. Rate-limit error stops immediately without bypassing limits.
	rlFail := &fakeAdapter{
		meta:      adapters.ModelMetadata{ID: "mock/rl", ProviderID: "mock", BillingTier: adapters.BillingFreeTrial, Priority: 1},
		caps:      adapters.ModelCapabilities{Operations: []adapters.Operation{adapters.OpTextToVideo}},
		submitErr: adapters.NewProviderError(adapters.ErrClassRateLimited, "HTTP 429 rate limit", nil),
	}
	backup.calls = 0
	engRL := New(adapters.NewCustomRegistryForTest("FREE_ONLY", rlFail, backup))
	outRL, err := engRL.Execute(context.Background(), ExecutionInput{
		Request:        adapters.GenerationRequest{JobID: "j3", Operation: adapters.OpTextToVideo, Prompt: "fast"},
		PreferredModel: "mock/rl",
		AutoSwitch:     true,
		MaxAttempts:    3,
	})
	if err == nil || adapters.ClassifyError(err) != adapters.ErrClassRateLimited {
		t.Fatalf("expected rate limit error, got %v", err)
	}
	if len(outRL.Attempts) != 1 || len(outRL.Switches) != 0 || backup.calls != 0 {
		t.Fatalf("rate limit error must not bypass limits via fallback: attempts=%d backupCalls=%d", len(outRL.Attempts), backup.calls)
	}
}
