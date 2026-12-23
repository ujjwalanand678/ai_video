// Package worker implements the FFmpeg execution and post-processing layer
// used by the generation worker and the decoupled media-worker (Phase 3).
package worker

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// RunFFmpeg executes an ffmpeg command with a strict timeout to prevent
// runaway processes. Args should NOT include the leading "ffmpeg" binary.
func RunFFmpeg(ctx context.Context, timeout time.Duration, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("ffmpeg timed out after %s: %s", timeout, truncate(string(out), 500))
	}
	if err != nil {
		return fmt.Errorf("ffmpeg error: %w: %s", err, truncate(string(out), 500))
	}
	return nil
}

// FFProbeDuration returns the duration in milliseconds of a media file using
// ffprobe's compact JSON output.
func FFProbeDuration(ctx context.Context, path string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}

	var d float64
	if _, err := fmt.Sscanf(string(out), "%f", &d); err != nil {
		return 0, fmt.Errorf("parse duration %q: %w", string(out), err)
	}
	return int(d * 1000), nil
}

// FFProbeHasAudio reports whether the media file contains at least one audio stream.
func FFProbeHasAudio(ctx context.Context, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "stream=codec_type",
		"-of", "csv=p=0",
		path)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return len(out) > 0
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}