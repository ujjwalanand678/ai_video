package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// InferenceProvider delegates generation to the self-hosted inference service.
// It deliberately does not fall back to FFmpeg: a failed inference request must
// be visible as a failed job rather than silently producing a placeholder.
type InferenceProvider struct {
	endpoint string
	token    string
	client   *http.Client
}

type InferenceRequest struct {
	JobID          string `json:"job_id"`
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
	Type           string `json:"type"`
	Model          string `json:"model"`
	MediaURL       string `json:"media_url,omitempty"`
	DurationSec    int    `json:"duration_sec"`
	AspectRatio    string `json:"aspect_ratio"`
	Resolution     string `json:"resolution,omitempty"`
}

type InferenceResponse struct {
	Status     string `json:"status"`
	VideoPath  string `json:"video_path"`
	DurationMS int    `json:"duration_ms"`
	ModelName  string `json:"model_name"`
}

func NewInferenceProvider(endpoint string, opts ...func(*InferenceProvider)) (*InferenceProvider, error) {
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		return nil, fmt.Errorf("inference endpoint must be an HTTP URL")
	}
	p := &InferenceProvider{endpoint: endpoint, client: &http.Client{Timeout: 15 * time.Minute}}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// WithInferenceToken attaches a Bearer token for authenticated remote GPU servers.
func WithInferenceToken(token string) func(*InferenceProvider) {
	return func(p *InferenceProvider) {
		p.token = strings.TrimSpace(token)
	}
}

func (p *InferenceProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal inference request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build inference request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.token)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("call inference service: %w", err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read inference response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("inference service returned %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var result InferenceResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode inference response: %w", err)
	}
	if result.Status != "COMPLETED" || result.VideoPath == "" {
		return nil, fmt.Errorf("inference service returned incomplete result")
	}
	return &result, nil
}
