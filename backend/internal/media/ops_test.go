package media

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed on PATH")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed on PATH")
	}
}

func makeSyntheticClip(t *testing.T, path, color string, durationSec string, withAudio bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	args := []string{
		"-y",
		"-f", "lavfi", "-i", "color=c=" + color + ":s=320x240:r=24:d=" + durationSec,
	}
	if withAudio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d="+durationSec, "-shortest", "-c:a", "aac")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
	out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg synthetic clip failed: %v\n%s", err, string(out))
	}
}

func TestResolutionDims(t *testing.T) {
	w, h := ResolutionDims("720p", "16:9")
	if w != 1280 || h != 720 {
		t.Fatalf("expected 1280x720, got %dx%d", w, h)
	}
	w, h = ResolutionDims("480p", "9:16")
	if w != 480 || h != 852 {
		t.Fatalf("expected 480x852, got %dx%d", w, h)
	}
	w, h = ResolutionDims("1080p", "1:1")
	if w != 1080 || h != 1080 {
		t.Fatalf("expected 1080x1080, got %dx%d", w, h)
	}
}

func TestExtractLastFrameTrimAndConcatMixedAudio(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	ctx := context.Background()

	clipSilent := filepath.Join(dir, "silent.mp4")
	clipAudio := filepath.Join(dir, "audio.mp4")
	makeSyntheticClip(t, clipSilent, "blue", "2", false)
	makeSyntheticClip(t, clipAudio, "green", "2", true)

	framePath := filepath.Join(dir, "last.jpg")
	if err := ExtractLastFrame(ctx, clipSilent, framePath); err != nil {
		t.Fatalf("ExtractLastFrame: %v", err)
	}

	trimmedPath := filepath.Join(dir, "trimmed.mp4")
	trimMS, err := TrimClip(ctx, clipSilent, 0, 1000, trimmedPath)
	if err != nil {
		t.Fatalf("TrimClip: %v", err)
	}
	if trimMS < 700 || trimMS > 1500 {
		t.Fatalf("unexpected trimmed duration: %dms", trimMS)
	}

	mergedPath := filepath.Join(dir, "merged.mp4")
	mergeMS, err := ConcatClips(ctx, []string{clipSilent, clipAudio}, 640, 360, 24, mergedPath)
	if err != nil {
		t.Fatalf("ConcatClips mixed audio/silent: %v", err)
	}
	if mergeMS < 3500 || mergeMS > 4600 {
		t.Fatalf("unexpected merged duration: %dms", mergeMS)
	}
}
