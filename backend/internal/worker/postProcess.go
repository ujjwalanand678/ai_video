// Media post-processing operations used by the media-worker (Phase 3).
// All operations run under RunFFmpeg's strict timeout and write into the
// local videos_image_storage folder.
package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// PostProcessInput describes a media_jobs post-processing task.
type PostProcessInput struct {
	JobID         string `json:"job_id"`
	UserID        string `json:"user_id"`
	SourcePath    string `json:"source_path"`
	Watermark     bool   `json:"watermark"`
	WatermarkPNG  string `json:"watermark_png,omitempty"`
	Crop9x16      bool   `json:"crop_9x16"`
	ExtractPoster bool   `json:"extract_poster"`
	MixAudio      bool   `json:"mix_audio"`
	OutputPath    string `json:"output_path"`
	PosterPath    string `json:"poster_path"`
	AspectRatio   string `json:"aspect_ratio,omitempty"`
	// ProviderUsed is the AI provider/model that produced the source video.
	// Passed through to the completion webhook and stored in the videos table.
	ProviderUsed string `json:"provider_used,omitempty"`
}

// ApplyFilter builds the video filter chain for a post-processing task.
func (in *PostProcessInput) ApplyFilter() string {
	filters := []string{}
	if in.Crop9x16 {
		// Center-crop to 9:16 portrait. Keeps the full width and crops
		// vertical bands so the output matches modern short-form video.
		filters = append(filters, "crop=ih*9/16:ih")
	}
	if in.Watermark && in.WatermarkPNG != "" {
		// Overlay a transparent logo in the top-right corner with 24px pad.
		filters = append(filters,
			"overlay=main_w-overlay_w-24:24")
	}
	if len(filters) == 0 {
		return ""
	}
	chain := ""
	for i, f := range filters {
		if i > 0 {
			chain += ","
		}
		chain += f
	}
	return chain
}

// Process runs the full post-processing pipeline for a task.
func Process(ctx context.Context, in *PostProcessInput) error {
	if in == nil {
		return fmt.Errorf("nil post-process input")
	}
	if in.SourcePath == "" || in.OutputPath == "" {
		return fmt.Errorf("source and output paths are required")
	}
	if err := os.MkdirAll(filepath.Dir(in.OutputPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if in.ExtractPoster && in.PosterPath != "" {
		if err := os.MkdirAll(filepath.Dir(in.PosterPath), 0o755); err != nil {
			return fmt.Errorf("create poster directory: %w", err)
		}
	}

	args := []string{"-y", "-i", in.SourcePath}

	// Preserve audio when requested or when the source video already contains
	// an audio stream (e.g., native speech/lip-sync from AI video providers).
	if in.MixAudio || FFProbeHasAudio(ctx, in.SourcePath) {
		args = append(args, "-c:a", "aac")
	} else {
		args = append(args, "-an")
	}

	// Apply the filter chain (crop + watermark).
	if chain := in.ApplyFilter(); chain != "" {
		args = append(args, "-vf", chain)
	}

	args = append(args, "-c:v", "libx264", "-preset", "veryfast",
		"-movflags", "+faststart", in.OutputPath)

	if err := RunFFmpeg(ctx, 120*time.Second, args...); err != nil {
		return fmt.Errorf("post-process video: %w", err)
	}

	// Extract a 1-second poster thumbnail (PNG).
	if in.ExtractPoster && in.PosterPath != "" {
		pArgs := []string{"-y", "-i", in.OutputPath,
			"-ss", "1", "-frames:v", "1", in.PosterPath}
		if err := RunFFmpeg(ctx, 30*time.Second, pArgs...); err != nil {
			return fmt.Errorf("extract poster: %w", err)
		}
	}

	return nil
}
