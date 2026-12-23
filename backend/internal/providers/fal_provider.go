// Package providers — fal.ai Queue REST API video generation provider.
//
// Supports modern image-to-video and text-to-video models (e.g., Kling 3.0)
// with native audio generation enabled via generate_audio=true.
//
// Docs:
//   - Submit: POST {baseURL}/{model}
//   - Status: GET  {status_url}
//   - Result: GET  {response_url}
//   - Auth:   Authorization: Key <FAL_KEY>
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultFalBaseURL  = "https://queue.fal.run"
	defaultFalPollWait = 5 * time.Second
	defaultFalTimeout  = 10 * time.Minute
	maxFalErrorBytes   = 1 << 20
)

// FalProvider calls the fal.ai Queue REST API to generate AI videos with
// optional native audio (speech, SFX, ambient audio).
type FalProvider struct {
	apiKey        string
	baseURL       string
	generateAudio bool
	pollInterval  time.Duration
	client        *http.Client
}

// FalOption customizes a FalProvider instance (used by worker & tests).
type FalOption func(*FalProvider)

// WithFalBaseURL overrides the default fal.ai queue base URL.
func WithFalBaseURL(baseURL string) FalOption {
	return func(p *FalProvider) {
		if strings.TrimSpace(baseURL) != "" {
			p.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		}
	}
}

// WithFalAudio toggles native audio generation (generate_audio).
func WithFalAudio(enabled bool) FalOption {
	return func(p *FalProvider) {
		p.generateAudio = enabled
	}
}

// WithFalPollInterval overrides the status polling interval.
func WithFalPollInterval(d time.Duration) FalOption {
	return func(p *FalProvider) {
		if d > 0 {
			p.pollInterval = d
		}
	}
}

// NewFalProvider creates a fal.ai provider using FAL_KEY.
func NewFalProvider(apiKey string, opts ...FalOption) (*FalProvider, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("fal: FAL_KEY is not configured in backend/.env")
	}
	p := &FalProvider{
		apiKey:        key,
		baseURL:       defaultFalBaseURL,
		generateAudio: true,
		pollInterval:  defaultFalPollWait,
		client:        &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p, nil
}

type falQueueSubmitResponse struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
	CancelURL   string `json:"cancel_url"`
}

type falQueueStatusResponse struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type falVideoResultResponse struct {
	Video struct {
		URL         string `json:"url"`
		ContentType string `json:"content_type"`
		FileName    string `json:"file_name"`
	} `json:"video"`
	Detail any `json:"detail,omitempty"`
}

// Generate submits a job to fal.ai's queue, polls until completion, downloads
// the resulting MP4 (with native audio when enabled), and writes it to
// outDir/<job_id>.mp4.
func (p *FalProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, fmt.Errorf("fal: prompt is required")
	}
	model := strings.Trim(strings.TrimSpace(req.Model), "/")
	if model == "" {
		if req.Type == "image_to_video" {
			model = "fal-ai/kling-video/v3/standard/image-to-video"
		} else {
			model = "fal-ai/kling-video/v3/standard/text-to-video"
		}
	}

	duration := req.DurationSec
	if duration <= 0 {
		duration = 5
	}
	if duration > 15 {
		duration = 15
	}

	payload := map[string]any{
		"prompt":                req.Prompt,
		"duration":              strconv.Itoa(duration),
		"generate_audio":        p.generateAudio,
		"enable_safety_checker": true,
	}

	if req.Type == "image_to_video" {
		if req.MediaURL == "" {
			return nil, fmt.Errorf("fal: media_url is required for image_to_video")
		}
		imageInput := req.MediaURL
		if !strings.HasPrefix(imageInput, "http://") && !strings.HasPrefix(imageInput, "https://") && !strings.HasPrefix(imageInput, "data:") {
			dataURI, err := loadImageAsDataURI(req.MediaURL)
			if err != nil {
				return nil, fmt.Errorf("fal: load source image: %w", err)
			}
			imageInput = dataURI
		}
		payload["start_image_url"] = imageInput
	} else {
		aspect := req.AspectRatio
		if aspect != "16:9" && aspect != "9:16" && aspect != "1:1" {
			aspect = "16:9"
		}
		payload["aspect_ratio"] = aspect
	}

	submitURL := p.baseURL + "/" + model
	log.Printf("[fal] job %s: submitting model=%s type=%s duration=%ds audio=%v",
		req.JobID, model, req.Type, duration, p.generateAudio)

	var submitted falQueueSubmitResponse
	if err := p.doJSON(ctx, http.MethodPost, submitURL, payload, &submitted); err != nil {
		return nil, fmt.Errorf("fal: submit failed: %w", err)
	}
	if submitted.RequestID == "" {
		return nil, fmt.Errorf("fal: submit response missing request_id")
	}

	statusURL := submitted.StatusURL
	if statusURL == "" {
		statusURL = fmt.Sprintf("%s/%s/requests/%s/status", p.baseURL, model, submitted.RequestID)
	}
	responseURL := submitted.ResponseURL
	if responseURL == "" {
		responseURL = fmt.Sprintf("%s/%s/requests/%s", p.baseURL, model, submitted.RequestID)
	}

	pollCtx, cancel := context.WithTimeout(ctx, defaultFalTimeout)
	defer cancel()

	for {
		var statusResp falQueueStatusResponse
		if err := p.doJSON(pollCtx, http.MethodGet, statusURL, nil, &statusResp); err != nil {
			return nil, fmt.Errorf("fal: poll status failed: %w", err)
		}
		status := strings.ToUpper(strings.TrimSpace(statusResp.Status))
		log.Printf("[fal] job %s: request=%s status=%s", req.JobID, submitted.RequestID, status)

		switch status {
		case "COMPLETED":
			return p.fetchAndSave(pollCtx, req.JobID, model, responseURL, outDir)
		case "FAILED", "CANCELLED", "ERROR":
			if statusResp.Error != "" {
				return nil, fmt.Errorf("fal: generation %s: %s", strings.ToLower(status), statusResp.Error)
			}
			return nil, fmt.Errorf("fal: generation %s", strings.ToLower(status))
		case "IN_QUEUE", "IN_PROGRESS", "":
			select {
			case <-pollCtx.Done():
				return nil, fmt.Errorf("fal: timed out waiting for request %s: %w", submitted.RequestID, pollCtx.Err())
			case <-time.After(p.pollInterval):
			}
		default:
			select {
			case <-pollCtx.Done():
				return nil, fmt.Errorf("fal: timed out on status %q: %w", status, pollCtx.Err())
			case <-time.After(p.pollInterval):
			}
		}
	}
}

func (p *FalProvider) fetchAndSave(ctx context.Context, jobID, model, responseURL, outDir string) (*InferenceResponse, error) {
	var result falVideoResultResponse
	if err := p.doJSON(ctx, http.MethodGet, responseURL, nil, &result); err != nil {
		return nil, fmt.Errorf("fal: fetch result failed: %w", err)
	}
	if result.Video.URL == "" {
		return nil, fmt.Errorf("fal: result payload did not contain video.url")
	}

	downloadClient := &http.Client{Timeout: 5 * time.Minute}
	videoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, result.Video.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("fal: build video download request: %w", err)
	}
	resp, err := downloadClient.Do(videoReq)
	if err != nil {
		return nil, fmt.Errorf("fal: download video failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("fal: video download HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	videoBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxVideoBytes))
	if err != nil {
		return nil, fmt.Errorf("fal: read video bytes: %w", err)
	}
	if !looksLikeMP4(videoBytes) {
		return nil, fmt.Errorf("fal: downloaded payload is not a valid MP4/WebM video (%d bytes)", len(videoBytes))
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("fal: create output dir: %w", err)
	}
	outPath := filepath.Join(outDir, jobID+".mp4")
	if err := os.WriteFile(outPath, videoBytes, 0o644); err != nil {
		return nil, fmt.Errorf("fal: write video file: %w", err)
	}

	log.Printf("[fal] job %s: video saved (%d bytes, model=%s)", jobID, len(videoBytes), model)
	return &InferenceResponse{
		Status:    "COMPLETED",
		VideoPath: outPath,
		ModelName: model,
	}, nil
}

func (p *FalProvider) doJSON(ctx context.Context, method, url string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Key "+p.apiKey)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxFalErrorBytes))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
