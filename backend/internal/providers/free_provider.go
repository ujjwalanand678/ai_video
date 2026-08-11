// Package providers implements the free-source generation layer (Phase 3).
// All generation uses local FFmpeg — no paid APIs, no external keys.
package providers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

// Generator is implemented by free-source providers.
type Generator interface {
	Generate(ctx context.Context, prompt, jobType string, durationSec int, aspectRatio, sourceMediaPath, outPath string) (posterPath string, durationMS int, err error)
}

// FreeProvider is the local-ffmpeg procedural generator.
type FreeProvider struct{}

// NewFreeProvider builds the free provider.
func NewFreeProvider() *FreeProvider { return &FreeProvider{} }

// ErrInvalidJob is returned for unsupported free generation types.
var ErrInvalidJob = errors.New("unsupported job type for free provider")

// Generate writes a procedural MP4 via FFmpeg.
func (p *FreeProvider) Generate(ctx context.Context, prompt, jobType string, durationSec int, aspectRatio, sourceMediaPath, outPath string) (string, int, error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", 0, fmt.Errorf("mkdir output: %w", err)
	}
	w, h := 1280, 720
	switch aspectRatio {
	case "9:16":
		w, h = 720, 1280
	case "1:1":
		w, h = 1080, 1080
	}
	sec := durationSec
	if sec <= 0 {
		sec = 5
	}
	if prompt == "" {
		prompt = "AI Video Generator"
	}
	prompt = escapeFilterText(prompt)

	var args []string
	switch jobType {
	case "text_to_video":
		args = []string{"-y", "-f", "lavfi",
			"-i", fmt.Sprintf("color=c=0x1a1a2e:s=%dx%d:d=%d", w, h, sec),
			"-vf", fmt.Sprintf("drawtext=text='%s':fontcolor=white:fontsize=48:x=(w-text_w)/2:y=(h-text_h)/2", prompt),
			"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
			"-pix_fmt", "yuv420p", "-movflags", "+faststart", outPath}

	case "image_to_video":
		if sourceMediaPath != "" {
			// Issue C Fix: Add -loop 1 for static image inputs before -i flag
			args = []string{"-y",
				"-loop", "1",
				"-i", sourceMediaPath,
				"-vf", fmt.Sprintf("zoompan=z='min(zoom+0.0015,1.5)':d=%d:x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':s=%dx%d:fps=24,drawtext=text='%s':fontcolor=white:fontsize=36:x=(w-text_w)/2:y=h-60", sec*24, w, h, prompt),
				"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
				"-pix_fmt", "yuv420p", "-movflags", "+faststart", outPath}
		} else {
			args = []string{"-y", "-f", "lavfi",
				"-i", fmt.Sprintf("gradients=s=%dx%d:d=%d", w, h, sec),
				"-vf", fmt.Sprintf("zoompan=z='min(zoom+0.0015,1.5)':d=%d:x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':s=%dx%d:fps=24", sec*24, w, h),
				"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
				"-pix_fmt", "yuv420p", "-movflags", "+faststart", outPath}
		}

	case "video_to_video":
		if sourceMediaPath != "" {
			args = []string{"-y",
				"-i", sourceMediaPath,
				"-vf", fmt.Sprintf("scale=%d:%d,hue=s=1.5:h=10,drawtext=text='%s':fontcolor=white:fontsize=36:x=(w-text_w)/2:y=h-60", w, h, prompt),
				"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
				"-pix_fmt", "yuv420p", "-movflags", "+faststart", outPath}
		} else {
			args = []string{"-y", "-f", "lavfi",
				"-i", fmt.Sprintf("color=c=0x2a1a2e:s=%dx%d:d=%d", w, h, sec),
				"-vf", fmt.Sprintf("zoompan=z='min(zoom+0.001):d=%d:x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':s=%dx%d:fps=24", sec*24, w, h),
				"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
				"-pix_fmt", "yuv420p", "-movflags", "+faststart", outPath}
		}

	default:
		return "", 0, ErrInvalidJob
	}

	if err := worker.RunFFmpeg(ctx, 120*time.Second, args...); err != nil {
		return "", 0, fmt.Errorf("free provider generate: %w", err)
	}

	ms, err := worker.FFProbeDuration(ctx, outPath)
	if err != nil {
		ms = sec * 1000
	}
	return "", ms, nil
}

// escapeFilterText escapes characters that are special in drawtext text.
func escapeFilterText(s string) string {
	out := ""
	for _, r := range s {
		switch r {
		case ':', '\'', '\\':
			out += "\\" + string(r)
		default:
			out += string(r)
		}
	}
	return out
}