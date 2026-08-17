package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

// HuggingFaceProvider implements the AI generation using the HuggingFace Inference API.
// Since the free tier does not support Text-to-Video models, this implements the
// approved hybrid fallback: it generates a genuine AI image via FLUX and converts it
// into a video using FFmpeg pan/zoom.
type HuggingFaceProvider struct {
	token  string
	client *http.Client
}

func NewHuggingFaceProvider(token string) *HuggingFaceProvider {
	return &HuggingFaceProvider{
		token:  token,
		client: &http.Client{Timeout: 3 * time.Minute},
	}
}

func (p *HuggingFaceProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	if p.token == "" {
		return nil, fmt.Errorf("huggingface token is not configured")
	}

	// 1. Prepare output paths
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir output: %w", err)
	}
	baseName := fmt.Sprintf("hf_%s_%d", req.JobID, time.Now().Unix())
	imagePath := filepath.Join(outDir, baseName+".jpg")
	videoPath := filepath.Join(outDir, baseName+".mp4")

	// 2. Generate Real AI Image using FLUX.1-schnell
	// (Using router.huggingface.co to bypass any local DNS blocks on api-inference)
	modelURL := "https://router.huggingface.co/hf-inference/models/black-forest-labs/FLUX.1-schnell"
	
	hfReqBody, err := json.Marshal(map[string]string{"inputs": req.Prompt + ", cinematic, highly detailed"})
	if err != nil {
		return nil, fmt.Errorf("marshal hf request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, modelURL, bytes.NewReader(hfReqBody))
	if err != nil {
		return nil, fmt.Errorf("build hf request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call hf service: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("huggingface returned %d: %s", resp.StatusCode, string(respBytes))
	}

	// Save the image
	outFile, err := os.Create(imagePath)
	if err != nil {
		return nil, fmt.Errorf("create image file: %w", err)
	}
	if _, err := io.Copy(outFile, resp.Body); err != nil {
		outFile.Close()
		return nil, fmt.Errorf("save image file: %w", err)
	}
	outFile.Close()

	// 3. Convert Image to Video using FFmpeg (Pan/Zoom effect)
	w, h := 1280, 720
	switch req.AspectRatio {
	case "9:16":
		w, h = 720, 1280
	case "1:1":
		w, h = 1080, 1080
	}
	sec := req.DurationSec
	if sec <= 0 {
		sec = 5
	}

	ffmpegArgs := []string{"-y",
		"-loop", "1",
		"-i", imagePath,
		"-vf", fmt.Sprintf("zoompan=z='min(zoom+0.0015,1.5)':d=%d:x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':s=%dx%d:fps=24", sec*24, w, h),
		"-c:v", "libx264", "-preset", "veryfast", "-t", fmt.Sprintf("%d", sec),
		"-pix_fmt", "yuv420p", "-movflags", "+faststart", videoPath,
	}

	if err := worker.RunFFmpeg(ctx, 120*time.Second, ffmpegArgs...); err != nil {
		return nil, fmt.Errorf("ffmpeg video generation: %w", err)
	}

	ms, err := worker.FFProbeDuration(ctx, videoPath)
	if err != nil {
		ms = sec * 1000
	}

	// Clean up the temporary AI image
	_ = os.Remove(imagePath)

	return &InferenceResponse{
		Status:     "COMPLETED",
		VideoPath:  videoPath,
		DurationMS: ms,
		ModelName:  "huggingface-flux-ffmpeg",
	}, nil
}
