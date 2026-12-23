// Package providers — Official Google Gemini API video generation provider.
//
// Supports Google's current native video + synchronized audio model:
//   - gemini-omni-1.2-flash (POST {baseURL}/interactions)
// And retains legacy Veo support if a veo-* model ID is explicitly configured:
//   - veo-* (POST {baseURL}/models/{model}:predictLongRunning)
//
// Uses x-goog-api-key: <GEMINI_API_KEY> (never scrapes consumer Flow cookies).
package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultGeminiBaseURL  = "https://generativelanguage.googleapis.com/v1beta"
	defaultGeminiVeoModel = "gemini-omni-1.2-flash"
	defaultGeminiPollWait = 5 * time.Second
	defaultGeminiTimeout  = 10 * time.Minute
	maxGeminiErrorBytes   = 1 << 20
	maxGeminiBodyBytes    = 200 << 20
)

// GeminiProvider invokes the official Gemini API video generation endpoints.
type GeminiProvider struct {
	apiKey       string
	baseURL      string
	defaultModel string
	pollInterval time.Duration
	client       *http.Client
}

// GeminiOption customizes a GeminiProvider instance.
type GeminiOption func(*GeminiProvider)

// WithGeminiBaseURL overrides the Gemini API base URL.
func WithGeminiBaseURL(baseURL string) GeminiOption {
	return func(p *GeminiProvider) {
		if strings.TrimSpace(baseURL) != "" {
			p.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		}
	}
}

// WithGeminiDefaultModel overrides the default video model name.
func WithGeminiDefaultModel(model string) GeminiOption {
	return func(p *GeminiProvider) {
		if strings.TrimSpace(model) != "" {
			p.defaultModel = strings.TrimSpace(model)
		}
	}
}

// WithGeminiPollInterval overrides the long-running operation poll interval.
func WithGeminiPollInterval(d time.Duration) GeminiOption {
	return func(p *GeminiProvider) {
		if d > 0 {
			p.pollInterval = d
		}
	}
}

// NewGeminiProvider builds a Gemini video provider using GEMINI_API_KEY.
func NewGeminiProvider(apiKey string, opts ...GeminiOption) (*GeminiProvider, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("gemini: GEMINI_API_KEY is not configured")
	}
	p := &GeminiProvider{
		apiKey:       key,
		baseURL:      defaultGeminiBaseURL,
		defaultModel: defaultGeminiVeoModel,
		pollInterval: defaultGeminiPollWait,
		client:       &http.Client{Timeout: 60 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p, nil
}

// Generate dispatches to the Interactions API for gemini-omni-* models or
// predictLongRunning for legacy veo-* models.
func (p *GeminiProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, fmt.Errorf("gemini: prompt is required")
	}
	model := strings.TrimPrefix(strings.TrimSpace(req.Model), "models/")
	if model == "" {
		model = strings.TrimPrefix(p.defaultModel, "models/")
	}
	if strings.HasPrefix(strings.ToLower(model), "veo-") {
		return p.generateVeo(ctx, model, req, outDir)
	}
	return p.generateOmniInteraction(ctx, model, req, outDir)
}

func (p *GeminiProvider) generateOmniInteraction(ctx context.Context, model string, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	duration := req.DurationSec
	if duration < 3 {
		duration = 5
	}
	if duration > 15 {
		duration = 15
	}

	var input any = req.Prompt
	if req.Type == "image_to_video" && req.MediaURL != "" {
		dataURI, err := loadImageAsDataURI(req.MediaURL)
		if err != nil {
			return nil, fmt.Errorf("gemini: load source image: %w", err)
		}
		mimeType, rawB64, err := splitDataURI(dataURI)
		if err != nil {
			return nil, fmt.Errorf("gemini: invalid image encoding: %w", err)
		}
		input = []map[string]any{
			{
				"type":      "image",
				"data":      rawB64,
				"mime_type": mimeType,
			},
			{
				"type": "text",
				"text": req.Prompt,
			},
		}
	}

	payload := map[string]any{
		"model": model,
		"input": input,
		"response_format": map[string]any{
			"type":       "video",
			"resolution": "720p",
			"duration":   fmt.Sprintf("%ds", duration),
		},
	}

	endpoint := p.baseURL + "/interactions"
	log.Printf("[gemini] job %s: submitting interaction model=%s type=%s duration=%ds",
		req.JobID, model, req.Type, duration)

	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("gemini: marshal request: %w", err)
	}

	genClient := &http.Client{Timeout: defaultGeminiTimeout}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("gemini: build request: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := genClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: interaction request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxGeminiBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("gemini: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := string(respBytes)
		if len(snippet) > 1000 {
			snippet = snippet[:1000]
		}
		return nil, fmt.Errorf("gemini: interaction failed: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(snippet))
	}

	var parsed map[string]any
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("gemini: decode interaction response: %w", err)
	}

	videoBytes, videoURI, err := extractOmniVideo(parsed)
	if err != nil {
		return nil, fmt.Errorf("gemini: %w", err)
	}
	if len(videoBytes) > 0 {
		return saveGeminiMP4(videoBytes, req.JobID, model, outDir)
	}
	return p.downloadAndSave(ctx, req.JobID, model, videoURI, outDir)
}

func extractOmniVideo(root map[string]any) (videoBytes []byte, videoURI string, err error) {
	if rawOut, ok := root["output_video"]; ok {
		if b, u, found := extractVideoValue(rawOut); found {
			return b, u, nil
		}
	}
	// Search outputs/steps/candidates for inline video data or a video URI.
	for _, key := range []string{"outputs", "steps", "candidates"} {
		if v, ok := root[key]; ok {
			if b, u, found := findVideoRecursive(v); found {
				return b, u, nil
			}
		}
	}
	return nil, "", fmt.Errorf("interaction completed without a video payload")
}

func extractVideoValue(v any) (videoBytes []byte, videoURI string, found bool) {
	switch val := v.(type) {
	case string:
		s := strings.TrimSpace(val)
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return nil, s, true
		}
		if decoded, err := base64.StdEncoding.DecodeString(s); err == nil && looksLikeMP4(decoded) {
			return decoded, "", true
		}
	case map[string]any:
		if data, ok := val["data"].(string); ok && strings.TrimSpace(data) != "" {
			if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data)); err == nil && looksLikeMP4(decoded) {
				return decoded, "", true
			}
		}
		for _, uriKey := range []string{"uri", "url"} {
			if u, ok := val[uriKey].(string); ok && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
				return nil, u, true
			}
		}
	}
	return nil, "", false
}

func findVideoRecursive(v any) (videoBytes []byte, videoURI string, found bool) {
	switch node := v.(type) {
	case map[string]any:
		mime, _ := node["mime_type"].(string)
		if mime == "" {
			mime, _ = node["mimeType"].(string)
		}
		nodeType, _ := node["type"].(string)
		if strings.HasPrefix(strings.ToLower(mime), "video/") || strings.EqualFold(nodeType, "video") {
			if b, u, ok := extractVideoValue(node); ok {
				return b, u, true
			}
		}
		for _, child := range node {
			if b, u, ok := findVideoRecursive(child); ok {
				return b, u, true
			}
		}
	case []any:
		for _, item := range node {
			if b, u, ok := findVideoRecursive(item); ok {
				return b, u, true
			}
		}
	}
	return nil, "", false
}

type geminiOperation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
	Response *struct {
		GenerateVideoResponse struct {
			GeneratedSamples []struct {
				Video struct {
					URI string `json:"uri"`
				} `json:"video"`
			} `json:"generatedSamples"`
		} `json:"generateVideoResponse"`
	} `json:"response,omitempty"`
}

func (p *GeminiProvider) generateVeo(ctx context.Context, model string, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	instance := map[string]any{
		"prompt": req.Prompt,
	}
	if req.Type == "image_to_video" && req.MediaURL != "" {
		dataURI, err := loadImageAsDataURI(req.MediaURL)
		if err != nil {
			return nil, fmt.Errorf("gemini: load source image: %w", err)
		}
		mimeType, rawB64, err := splitDataURI(dataURI)
		if err != nil {
			return nil, fmt.Errorf("gemini: invalid image encoding: %w", err)
		}
		instance["image"] = map[string]string{
			"bytesBase64Encoded": rawB64,
			"mimeType":           mimeType,
		}
	}

	aspect := req.AspectRatio
	if aspect != "16:9" && aspect != "9:16" {
		aspect = "16:9"
	}
	duration := clampVeoDuration(req.DurationSec)

	payload := map[string]any{
		"instances": []map[string]any{instance},
		"parameters": map[string]any{
			"aspectRatio":     aspect,
			"durationSeconds": duration,
			"resolution":      "720p",
		},
	}

	submitURL := fmt.Sprintf("%s/models/%s:predictLongRunning", p.baseURL, model)
	log.Printf("[gemini] job %s: submitting model=%s type=%s duration=%ds aspect=%s",
		req.JobID, model, req.Type, duration, aspect)

	var op geminiOperation
	if err := p.doJSON(ctx, http.MethodPost, submitURL, payload, &op); err != nil {
		return nil, fmt.Errorf("gemini: submit failed: %w", err)
	}
	if op.Name == "" {
		return nil, fmt.Errorf("gemini: submit response missing operation name")
	}

	pollCtx, cancel := context.WithTimeout(ctx, defaultGeminiTimeout)
	defer cancel()

	pollURL := fmt.Sprintf("%s/%s", p.baseURL, strings.TrimPrefix(op.Name, "/"))
	for !op.Done {
		select {
		case <-pollCtx.Done():
			return nil, fmt.Errorf("gemini: timed out waiting for %s: %w", op.Name, pollCtx.Err())
		case <-time.After(p.pollInterval):
		}

		op = geminiOperation{}
		if err := p.doJSON(pollCtx, http.MethodGet, pollURL, nil, &op); err != nil {
			return nil, fmt.Errorf("gemini: poll operation failed: %w", err)
		}
		log.Printf("[gemini] job %s: op=%s done=%v", req.JobID, op.Name, op.Done)
	}

	if op.Error != nil {
		return nil, fmt.Errorf("gemini: generation failed (%d): %s", op.Error.Code, op.Error.Message)
	}
	if op.Response == nil || len(op.Response.GenerateVideoResponse.GeneratedSamples) == 0 {
		return nil, fmt.Errorf("gemini: operation completed with no generated video samples")
	}

	videoURI := strings.TrimSpace(op.Response.GenerateVideoResponse.GeneratedSamples[0].Video.URI)
	if videoURI == "" {
		return nil, fmt.Errorf("gemini: generated sample missing video uri")
	}

	return p.downloadAndSave(pollCtx, req.JobID, model, videoURI, outDir)
}

func (p *GeminiProvider) downloadAndSave(ctx context.Context, jobID, model, videoURI, outDir string) (*InferenceResponse, error) {
	dlClient := &http.Client{Timeout: 5 * time.Minute}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURI, nil)
	if err != nil {
		return nil, fmt.Errorf("gemini: build download request: %w", err)
	}
	httpReq.Header.Set("x-goog-api-key", p.apiKey)

	resp, err := dlClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("gemini: download video failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("gemini: video download HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}

	videoBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxVideoBytes))
	if err != nil {
		return nil, fmt.Errorf("gemini: read video bytes: %w", err)
	}
	return saveGeminiMP4(videoBytes, jobID, model, outDir)
}

func saveGeminiMP4(videoBytes []byte, jobID, model, outDir string) (*InferenceResponse, error) {
	if !looksLikeMP4(videoBytes) {
		return nil, fmt.Errorf("gemini: downloaded file is not a valid MP4/WebM video (%d bytes)", len(videoBytes))
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("gemini: create output dir: %w", err)
	}
	outPath := filepath.Join(outDir, jobID+".mp4")
	if err := os.WriteFile(outPath, videoBytes, 0o644); err != nil {
		return nil, fmt.Errorf("gemini: write video file: %w", err)
	}
	log.Printf("[gemini] job %s: video saved (%d bytes, model=%s)", jobID, len(videoBytes), model)
	return &InferenceResponse{
		Status:    "COMPLETED",
		VideoPath: outPath,
		ModelName: "gemini/" + model,
	}, nil
}

func (p *GeminiProvider) doJSON(ctx context.Context, method, url string, body any, out any) error {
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
	httpReq.Header.Set("x-goog-api-key", p.apiKey)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxGeminiErrorBytes))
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

func splitDataURI(dataURI string) (mimeType, rawBase64 string, err error) {
	if !strings.HasPrefix(dataURI, "data:") {
		return "", "", fmt.Errorf("expected data URI")
	}
	rest := strings.TrimPrefix(dataURI, "data:")
	parts := strings.SplitN(rest, ";base64,", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("malformed base64 data URI")
	}
	return parts[0], parts[1], nil
}

// clampVeoDuration maps NEXA duration choices to Veo's supported values (4, 6, 8s).
func clampVeoDuration(sec int) int {
	switch {
	case sec <= 4:
		return 4
	case sec <= 6:
		return 6
	default:
		return 8
	}
}
