// Package providers — JSON2Video REST API v2 provider.
//
// Creates an AI scene video using JSON2Video's async /v2/movies pipeline:
//   - Submit: POST {baseURL}/v2/movies
//   - Poll:   GET  {baseURL}/v2/movies?project={id}
//   - Auth:   x-api-key: <JSON2VIDEO_API_KEY>
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultJSON2VideoBaseURL  = "https://api.json2video.com"
	defaultJSON2VideoPollWait = 4 * time.Second
	defaultJSON2VideoTimeout  = 6 * time.Minute
	maxJSON2VideoErrorBytes   = 1 << 20
)

// JSON2VideoProvider renders videos via JSON2Video API v2.
type JSON2VideoProvider struct {
	apiKey       string
	baseURL      string
	pollInterval time.Duration
	client       *http.Client
}

// JSON2VideoOption customizes a JSON2VideoProvider instance.
type JSON2VideoOption func(*JSON2VideoProvider)

// WithJSON2VideoBaseURL overrides the default API base URL.
func WithJSON2VideoBaseURL(baseURL string) JSON2VideoOption {
	return func(p *JSON2VideoProvider) {
		if strings.TrimSpace(baseURL) != "" {
			p.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		}
	}
}

// WithJSON2VideoPollInterval overrides the polling interval.
func WithJSON2VideoPollInterval(d time.Duration) JSON2VideoOption {
	return func(p *JSON2VideoProvider) {
		if d > 0 {
			p.pollInterval = d
		}
	}
}

// NewJSON2VideoProvider creates a provider authenticated via x-api-key.
func NewJSON2VideoProvider(apiKey string, opts ...JSON2VideoOption) (*JSON2VideoProvider, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("json2video: API key is not configured — add it in Settings → AI Provider API Keys")
	}
	p := &JSON2VideoProvider{
		apiKey:       key,
		baseURL:      defaultJSON2VideoBaseURL,
		pollInterval: defaultJSON2VideoPollWait,
		client:       &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p, nil
}

type json2VideoSubmitResponse struct {
	Success bool   `json:"success"`
	Project string `json:"project"`
	Message string `json:"message,omitempty"`
}

type json2VideoStatusResponse struct {
	Success bool   `json:"success"`
	Status  string `json:"status,omitempty"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"`
	Movie   *struct {
		Status  string `json:"status"`
		URL     string `json:"url"`
		Message string `json:"message,omitempty"`
	} `json:"movie,omitempty"`
}

// Generate submits a /v2/movies render, polls until status is "done",
// downloads the MP4, and writes it to outDir/<job_id>.mp4.
func (p *JSON2VideoProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, fmt.Errorf("json2video: prompt is required")
	}

	duration := req.DurationSec
	if duration <= 0 {
		duration = 5
	}
	if duration > 15 {
		duration = 15
	}

	resolution := "hd"
	switch req.AspectRatio {
	case "9:16":
		resolution = "instagram-story"
	case "1:1":
		resolution = "squared"
	}

	element := map[string]any{
		"type":     "image",
		"model":    "flux-schnell",
		"prompt":   req.Prompt,
		"resize":   "cover",
		"position": "center-center",
		"zoom":     1,
	}

	payload := map[string]any{
		"resolution": resolution,
		"quality":    "medium",
		"scenes": []map[string]any{
			{
				"duration": duration,
				"elements": []map[string]any{element},
			},
		},
	}

	submitURL := p.baseURL + "/v2/movies"
	log.Printf("[json2video] job %s: submitting resolution=%s duration=%ds", req.JobID, resolution, duration)

	var submitted json2VideoSubmitResponse
	if err := p.doJSON(ctx, http.MethodPost, submitURL, payload, &submitted); err != nil {
		return nil, fmt.Errorf("json2video: submit failed: %w", err)
	}
	if !submitted.Success || strings.TrimSpace(submitted.Project) == "" {
		if submitted.Message != "" {
			return nil, fmt.Errorf("json2video: submit rejected: %s", submitted.Message)
		}
		return nil, fmt.Errorf("json2video: submit response missing project id")
	}

	pollCtx, cancel := context.WithTimeout(ctx, defaultJSON2VideoTimeout)
	defer cancel()

	statusURL := fmt.Sprintf("%s/v2/movies?project=%s", p.baseURL, url.QueryEscape(submitted.Project))
	for {
		var st json2VideoStatusResponse
		if err := p.doJSON(pollCtx, http.MethodGet, statusURL, nil, &st); err != nil {
			return nil, fmt.Errorf("json2video: poll failed: %w", err)
		}

		status := st.Status
		videoURL := st.URL
		errMsg := st.Message
		if st.Movie != nil {
			if st.Movie.Status != "" {
				status = st.Movie.Status
			}
			if st.Movie.URL != "" {
				videoURL = st.Movie.URL
			}
			if st.Movie.Message != "" {
				errMsg = st.Movie.Message
			}
		}

		status = strings.ToLower(strings.TrimSpace(status))
		log.Printf("[json2video] job %s: project=%s status=%s", req.JobID, submitted.Project, status)

		switch status {
		case "done", "completed":
			if strings.TrimSpace(videoURL) == "" {
				return nil, fmt.Errorf("json2video: render completed without a video url")
			}
			return p.downloadAndSave(pollCtx, req.JobID, videoURL, outDir)
		case "error", "failed":
			if errMsg != "" {
				return nil, fmt.Errorf("json2video: render failed: %s", errMsg)
			}
			return nil, fmt.Errorf("json2video: render failed")
		default:
			select {
			case <-pollCtx.Done():
				return nil, fmt.Errorf("json2video: timed out waiting for project %s: %w", submitted.Project, pollCtx.Err())
			case <-time.After(p.pollInterval):
			}
		}
	}
}

func (p *JSON2VideoProvider) downloadAndSave(ctx context.Context, jobID, videoURL, outDir string) (*InferenceResponse, error) {
	dlClient := &http.Client{Timeout: 5 * time.Minute}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("json2video: build download request: %w", err)
	}
	resp, err := dlClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("json2video: download video failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("json2video: video download HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	videoBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxVideoBytes))
	if err != nil {
		return nil, fmt.Errorf("json2video: read video bytes: %w", err)
	}
	if !looksLikeMP4(videoBytes) {
		return nil, fmt.Errorf("json2video: downloaded payload is not a valid MP4/WebM video (%d bytes)", len(videoBytes))
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("json2video: create output dir: %w", err)
	}
	outPath := filepath.Join(outDir, jobID+".mp4")
	if err := os.WriteFile(outPath, videoBytes, 0o644); err != nil {
		return nil, fmt.Errorf("json2video: write video file: %w", err)
	}

	log.Printf("[json2video] job %s: video saved (%d bytes)", jobID, len(videoBytes))
	return &InferenceResponse{
		Status:    "COMPLETED",
		VideoPath: outPath,
		ModelName: "json2video/flux-schnell",
	}, nil
}

func (p *JSON2VideoProvider) doJSON(ctx context.Context, method, endpoint string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		reader = bytes.NewReader(encoded)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	httpReq.Header.Set("x-api-key", p.apiKey)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxJSON2VideoErrorBytes))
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
