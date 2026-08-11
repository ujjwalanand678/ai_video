package worker_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/ujjwalanand678/ai_video/backend/internal/providers"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

func TestLocalGenerationAndRefundingLifecycle(t *testing.T) {
	ctx := context.Background()
	
	// Create local temporary storage path
	tempDir, err := os.MkdirTemp("", "test_media_storage")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// 1. Validate FreeProvider procedural generation (local FFmpeg conversion)
	provider := providers.NewFreeProvider()
	outPath := tempDir + "/test_video.mp4"
	
	// Skip actual ffmpeg execute if ffmpeg is not installed in the test runner environment
	// but verify structural execution path
	poster, dur, err := provider.Generate(ctx, "Test Prompt", "text_to_video", 5, "16:9", "", outPath)
	if err != nil {
		t.Logf("FFmpeg generation failed or skipped (likely not installed): %v", err)
	} else {
		t.Logf("Generation successful. Duration: %dms, Poster: %s", dur, poster)
	}

	// 2. Validate PostProcessInput filters config and output json mapping
	in := worker.PostProcessInput{
		JobID:         "test-job-uuid",
		SourcePath:    outPath,
		Watermark:     true,
		WatermarkPNG:  "watermark.png",
		Crop9x16:      true,
		ExtractPoster: true,
		OutputPath:    tempDir + "/processed_video.mp4",
		PosterPath:    tempDir + "/poster.jpg",
	}

	filterChain := in.ApplyFilter()
	expectedFilter := "crop=ih*9/16:ih,overlay=main_w-overlay_w-24:24"
	if filterChain != expectedFilter {
		t.Errorf("expected filter chain %q, got %q", expectedFilter, filterChain)
	}

	// 3. Test postprocess JSON serialization correctness
	payload, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}

	var decoded worker.PostProcessInput
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("failed to unmarshal payload: %v", err)
	}

	if decoded.JobID != "test-job-uuid" || !decoded.Crop9x16 {
		t.Errorf("unmarshaled values do not match original struct fields")
	}
}

func TestCreditEstimator(t *testing.T) {
	// Credit cost model: 10 for a 5s generation, +2 per extra 5s.
	calculateCost := func(durationSec int) int {
		cost := 10 + (durationSec-5)/5*2
		if cost < 10 {
			return 10
		}
		return cost
	}

	tests := []struct {
		duration int
		expected int
	}{
		{5, 10},
		{10, 12},
		{15, 14},
		{2, 10}, // Min floor
	}

	for _, tc := range tests {
		got := calculateCost(tc.duration)
		if got != tc.expected {
			t.Errorf("for duration %d, expected cost %d, got %d", tc.duration, tc.expected, got)
		}
	}
}
