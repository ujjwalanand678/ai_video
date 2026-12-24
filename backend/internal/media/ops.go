// Package media provides real FFmpeg video operations for cross-model video
// continuation, clip trimming, final-frame extraction, and multi-clip merging.
package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

// ResolutionDims returns even pixel dimensions for a resolution + aspect ratio.
func ResolutionDims(resolution, aspectRatio string) (w, h int) {
	base := 720
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "480p":
		base = 480
	case "1080p":
		base = 1080
	default:
		base = 720
	}
	switch aspectRatio {
	case "9:16":
		return base, (base * 16 / 9) &^ 1
	case "1:1":
		return base, base
	default:
		return (base * 16 / 9) &^ 1, base
	}
}

// ExtractLastFrame extracts the final video frame as a JPEG image for
// cross-model continuation. Falls back to the first frame for ultra-short clips.
func ExtractLastFrame(ctx context.Context, videoPath, outJPG string) error {
	if err := os.MkdirAll(filepath.Dir(outJPG), 0o755); err != nil {
		return fmt.Errorf("create frame dir: %w", err)
	}
	err := worker.RunFFmpeg(ctx, 30*time.Second,
		"-y", "-sseof", "-0.1", "-i", videoPath, "-frames:v", "1", "-q:v", "2", outJPG,
	)
	if err != nil {
		// Fallback for very short clips where -sseof exceeds duration.
		if fbErr := worker.RunFFmpeg(ctx, 30*time.Second,
			"-y", "-i", videoPath, "-frames:v", "1", "-q:v", "2", outJPG,
		); fbErr != nil {
			return fmt.Errorf("extract last frame: %w", err)
		}
	}
	if _, statErr := os.Stat(outJPG); statErr != nil {
		return fmt.Errorf("extracted frame missing: %w", statErr)
	}
	return nil
}

// TrimClip trims inputPath from startMS to endMS (if endMS <= 0, trims to end).
func TrimClip(ctx context.Context, inputPath string, startMS, endMS int, outPath string) (int, error) {
	if startMS < 0 {
		startMS = 0
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, fmt.Errorf("create trim dir: %w", err)
	}

	args := []string{"-y", "-ss", fmt.Sprintf("%.3f", float64(startMS)/1000.0), "-i", inputPath}
	if endMS > startMS {
		args = append(args, "-t", fmt.Sprintf("%.3f", float64(endMS-startMS)/1000.0))
	}
	if worker.FFProbeHasAudio(ctx, inputPath) {
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", outPath)
	} else {
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-an", "-movflags", "+faststart", outPath)
	}

	if err := worker.RunFFmpeg(ctx, 120*time.Second, args...); err != nil {
		return 0, fmt.Errorf("trim clip: %w", err)
	}
	durMS, err := worker.FFProbeDuration(ctx, outPath)
	if err != nil {
		return 0, err
	}
	return durMS, nil
}

// ConcatClips normalizes and concatenates multiple video clips into a single
// MP4 file using FFmpeg's concat filter, safely handling mixed resolutions and
// audio/silent clip combinations.
func ConcatClips(ctx context.Context, clipPaths []string, width, height, fps int, outPath string) (int, error) {
	if len(clipPaths) == 0 {
		return 0, fmt.Errorf("at least one clip is required to merge")
	}
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}
	if fps <= 0 {
		fps = 24
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, fmt.Errorf("create merge dir: %w", err)
	}

	anyAudio := false
	hasAudio := make([]bool, len(clipPaths))
	for i, p := range clipPaths {
		hasAudio[i] = worker.FFProbeHasAudio(ctx, p)
		if hasAudio[i] {
			anyAudio = true
		}
	}

	args := []string{"-y"}
	for _, p := range clipPaths {
		args = append(args, "-i", p)
	}

	var filters []string
	var concatInputs strings.Builder
	for i := range clipPaths {
		vf := fmt.Sprintf("[%d:v]scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=%d,format=yuv420p[v%d]",
			i, width, height, width, height, fps, i)
		filters = append(filters, vf)
		if anyAudio {
			if hasAudio[i] {
				filters = append(filters, fmt.Sprintf("[%d:a]aresample=44100,aformat=sample_fmts=fltp:channel_layouts=stereo[a%d]", i, i))
			} else {
				// Generate matching silence for silent segments.
				durMS, err := worker.FFProbeDuration(ctx, clipPaths[i])
				if err != nil || durMS <= 0 {
					durMS = 5000
				}
				filters = append(filters, fmt.Sprintf("anullsrc=channel_layout=stereo:sample_rate=44100:d=%.3f[a%d]", float64(durMS)/1000.0, i))
			}
			concatInputs.WriteString(fmt.Sprintf("[v%d][a%d]", i, i))
		} else {
			concatInputs.WriteString(fmt.Sprintf("[v%d]", i))
		}
	}

	if anyAudio {
		filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[outv][outa]", concatInputs.String(), len(clipPaths)))
		args = append(args, "-filter_complex", strings.Join(filters, ";"),
			"-map", "[outv]", "-map", "[outa]",
			"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-movflags", "+faststart", outPath)
	} else {
		filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[outv]", concatInputs.String(), len(clipPaths)))
		args = append(args, "-filter_complex", strings.Join(filters, ";"),
			"-map", "[outv]",
			"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
			"-an", "-movflags", "+faststart", outPath)
	}

	if err := worker.RunFFmpeg(ctx, 180*time.Second, args...); err != nil {
		return 0, fmt.Errorf("concat clips: %w", err)
	}
	durMS, err := worker.FFProbeDuration(ctx, outPath)
	if err != nil {
		return 0, err
	}
	return durMS, nil
}
