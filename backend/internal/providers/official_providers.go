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
	"strings"
	"time"
)

// Documented official paid API adapters for Runway, Luma AI, Replicate, and
// Kling AI Direct. All four are wrapped as BillingPaidOnly inside the adapter
// registry and remain strictly blocked under AI_BILLING_MODE=FREE_ONLY.

func downloadVideoToFile(ctx context.Context, client *http.Client, url, outPath string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download video failed: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 250<<20)); err != nil {
		_ = os.Remove(outPath)
		return err
	}
	return nil
}

// ── Runway Gen-4.5 (api.dev.runwayml.com) ───────────────────────────────────

type RunwayProvider struct {
	apiKey       string
	baseURL      string
	pollInterval time.Duration
	client       *http.Client
}

func NewRunwayProvider(apiKey string, opts ...func(*RunwayProvider)) (*RunwayProvider, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("runway: RUNWAY_API_KEY is not configured")
	}
	p := &RunwayProvider{
		apiKey:       key,
		baseURL:      "https://api.dev.runwayml.com",
		pollInterval: 3 * time.Second,
		client:       &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *RunwayProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	endpoint := strings.TrimRight(p.baseURL, "/") + "/v1/image_to_video"
	payload := map[string]any{
		"model":      "gen4_turbo",
		"promptText": req.Prompt,
		"duration":   5,
		"ratio":      mapRunwayRatio(req.AspectRatio),
	}
	if req.MediaURL != "" {
		payload["promptImage"] = req.MediaURL
	}
	raw, _ := json.Marshal(payload)
	hReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	hReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	hReq.Header.Set("X-Runway-Version", "2024-11-06")
	hReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(hReq)
	if err != nil {
		return nil, fmt.Errorf("runway submit failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("runway submit failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		return nil, fmt.Errorf("runway: missing task id in response")
	}

	taskURL := strings.TrimRight(p.baseURL, "/") + "/v1/tasks/" + created.ID
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(p.pollInterval):
		}
		pReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, taskURL, nil)
		pReq.Header.Set("Authorization", "Bearer "+p.apiKey)
		pReq.Header.Set("X-Runway-Version", "2024-11-06")
		pResp, err := p.client.Do(pReq)
		if err != nil {
			return nil, fmt.Errorf("runway poll failed: %w", err)
		}
		pBody, _ := io.ReadAll(io.LimitReader(pResp.Body, 1<<20))
		pResp.Body.Close()
		var st struct {
			Status  string   `json:"status"`
			Output  []string `json:"output"`
			Failure string   `json:"failure"`
		}
		if err := json.Unmarshal(pBody, &st); err != nil {
			return nil, fmt.Errorf("runway decode status: %w", err)
		}
		switch strings.ToUpper(st.Status) {
		case "SUCCEEDED":
			if len(st.Output) == 0 {
				return nil, fmt.Errorf("runway: completed without output URL")
			}
			outPath := filepath.Join(outDir, req.JobID+".mp4")
			if err := downloadVideoToFile(ctx, p.client, st.Output[0], outPath); err != nil {
				return nil, fmt.Errorf("runway download: %w", err)
			}
			return &InferenceResponse{Status: "COMPLETED", VideoPath: outPath, DurationMS: req.DurationSec * 1000, ModelName: "runway/gen-4.5"}, nil
		case "FAILED", "CANCELLED":
			return nil, fmt.Errorf("runway generation failed: %s", st.Failure)
		}
	}
}

func mapRunwayRatio(aspect string) string {
	switch aspect {
	case "9:16":
		return "720:1280"
	case "1:1":
		return "960:960"
	default:
		return "1280:720"
	}
}

// ── Luma AI Dream Machine (api.lumalabs.ai) ─────────────────────────────────

type LumaProvider struct {
	apiKey       string
	baseURL      string
	pollInterval time.Duration
	client       *http.Client
}

func NewLumaProvider(apiKey string, opts ...func(*LumaProvider)) (*LumaProvider, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("luma: LUMA_API_KEY is not configured")
	}
	p := &LumaProvider{
		apiKey:       key,
		baseURL:      "https://api.lumalabs.ai",
		pollInterval: 3 * time.Second,
		client:       &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *LumaProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	endpoint := strings.TrimRight(p.baseURL, "/") + "/dream-machine/v1/generations"
	aspect := req.AspectRatio
	if aspect == "" {
		aspect = "16:9"
	}
	payload := map[string]any{
		"prompt":       req.Prompt,
		"model":        "ray-2",
		"aspect_ratio": aspect,
	}
	raw, _ := json.Marshal(payload)
	hReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	hReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	hReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(hReq)
	if err != nil {
		return nil, fmt.Errorf("luma submit failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("luma submit failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		return nil, fmt.Errorf("luma: missing generation id")
	}

	pollURL := endpoint + "/" + created.ID
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(p.pollInterval):
		}
		pReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		pReq.Header.Set("Authorization", "Bearer "+p.apiKey)
		pResp, err := p.client.Do(pReq)
		if err != nil {
			return nil, fmt.Errorf("luma poll failed: %w", err)
		}
		pBody, _ := io.ReadAll(io.LimitReader(pResp.Body, 1<<20))
		pResp.Body.Close()
		var st struct {
			State         string `json:"state"`
			FailureReason string `json:"failure_reason"`
			Assets        struct {
				Video string `json:"video"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(pBody, &st); err != nil {
			return nil, fmt.Errorf("luma decode status: %w", err)
		}
		switch strings.ToLower(st.State) {
		case "completed":
			if st.Assets.Video == "" {
				return nil, fmt.Errorf("luma: completed without video asset")
			}
			outPath := filepath.Join(outDir, req.JobID+".mp4")
			if err := downloadVideoToFile(ctx, p.client, st.Assets.Video, outPath); err != nil {
				return nil, fmt.Errorf("luma download: %w", err)
			}
			return &InferenceResponse{Status: "COMPLETED", VideoPath: outPath, DurationMS: req.DurationSec * 1000, ModelName: "luma/ray"}, nil
		case "failed":
			return nil, fmt.Errorf("luma generation failed: %s", st.FailureReason)
		}
	}
}

// ── Replicate (api.replicate.com) ───────────────────────────────────────────

type ReplicateProvider struct {
	apiToken     string
	baseURL      string
	pollInterval time.Duration
	client       *http.Client
}

func NewReplicateProvider(apiToken string, opts ...func(*ReplicateProvider)) (*ReplicateProvider, error) {
	key := strings.TrimSpace(apiToken)
	if key == "" {
		return nil, fmt.Errorf("replicate: REPLICATE_API_TOKEN is not configured")
	}
	p := &ReplicateProvider{
		apiToken:     key,
		baseURL:      "https://api.replicate.com",
		pollInterval: 3 * time.Second,
		client:       &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *ReplicateProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "wan-video/wan-2.1-1.3b"
	}
	endpoint := fmt.Sprintf("%s/v1/models/%s/predictions", strings.TrimRight(p.baseURL, "/"), model)
	payload := map[string]any{
		"input": map[string]any{
			"prompt": req.Prompt,
		},
	}
	raw, _ := json.Marshal(payload)
	hReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	hReq.Header.Set("Authorization", "Bearer "+p.apiToken)
	hReq.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(hReq)
	if err != nil {
		return nil, fmt.Errorf("replicate submit failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("replicate submit failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var created struct {
		ID   string `json:"id"`
		URLs struct {
			Get string `json:"get"`
		} `json:"urls"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.URLs.Get == "" {
		return nil, fmt.Errorf("replicate: missing prediction poll URL")
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(p.pollInterval):
		}
		pReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, created.URLs.Get, nil)
		pReq.Header.Set("Authorization", "Bearer "+p.apiToken)
		pResp, err := p.client.Do(pReq)
		if err != nil {
			return nil, fmt.Errorf("replicate poll failed: %w", err)
		}
		pBody, _ := io.ReadAll(io.LimitReader(pResp.Body, 1<<20))
		pResp.Body.Close()
		var st struct {
			Status string `json:"status"`
			Error  string `json:"error"`
			Output any    `json:"output"`
		}
		if err := json.Unmarshal(pBody, &st); err != nil {
			return nil, fmt.Errorf("replicate decode status: %w", err)
		}
		switch strings.ToLower(st.Status) {
		case "succeeded":
			var videoURL string
			switch v := st.Output.(type) {
			case string:
				videoURL = v
			case []any:
				if len(v) > 0 {
					videoURL, _ = v[0].(string)
				}
			}
			if videoURL == "" {
				return nil, fmt.Errorf("replicate: succeeded without video URL")
			}
			outPath := filepath.Join(outDir, req.JobID+".mp4")
			if err := downloadVideoToFile(ctx, p.client, videoURL, outPath); err != nil {
				return nil, fmt.Errorf("replicate download: %w", err)
			}
			return &InferenceResponse{Status: "COMPLETED", VideoPath: outPath, DurationMS: req.DurationSec * 1000, ModelName: "replicate/" + model}, nil
		case "failed", "canceled":
			return nil, fmt.Errorf("replicate generation failed: %s", st.Error)
		}
	}
}
