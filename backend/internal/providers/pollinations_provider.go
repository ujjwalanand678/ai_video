// Package providers — Pollinations AI video generation provider.
//
// This provider implements the VideoProvider interface by calling the
// Pollinations AI API (https://gen.pollinations.ai/v1/images/generations).
//
// Model selected: "wan"
//   - Confirmed available via GET https://gen.pollinations.ai/v1/models (2026-08-14)
//   - input_modalities: ["text", "image"]  output_modalities: ["video"]
//   - Supports text-to-video (prompt only) and image-to-video (prompt + image)
//
// The API key must be supplied via POLLINATIONS_API_KEY environment variable.
// It is NEVER logged, NEVER returned in API responses, NEVER stored in the DB.
package providers

import (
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
	pollinationsBaseURL = "https://gen.pollinations.ai"
	pollinationsModel   = "wan"

	// pollinationsTimeout gives ample time for video diffusion (typically 2-8 min).
	pollinationsTimeout = 15 * time.Minute

	// Max size of response to read (200 MB).
	maxVideoBytes = 200 << 20
)

// PollinationsProvider calls the Pollinations AI video generation API.
// The API key is stored only in-memory and sourced from the environment.
type PollinationsProvider struct {
	apiKey  string
	baseURL string
	client  *http.Client
}

// pollinationsRequest mirrors the /v1/images/generations request schema.
type pollinationsRequest struct {
	Model          string `json:"model"`
	Prompt         string `json:"prompt"`
	Size           string `json:"size,omitempty"`
	ResponseFormat string `json:"response_format,omitempty"`
	// Image is used for image-to-video: a data URI (data:image/jpeg;base64,...)
	// or an accessible HTTPS URL. Only sent when non-empty.
	Image string `json:"image,omitempty"`
}

// pollinationsResponse mirrors the success response from /v1/images/generations.
type pollinationsResponse struct {
	Created int64 `json:"created"`
	Data    []struct {
		URL     string `json:"url"`
		B64JSON string `json:"b64_json"`
	} `json:"data"`
}

// NewPollinationsProvider creates a provider using the supplied API key.
func NewPollinationsProvider(apiKey string) (*PollinationsProvider, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("pollinations: POLLINATIONS_API_KEY is not set")
	}
	return &PollinationsProvider{
		apiKey:  apiKey,
		baseURL: pollinationsBaseURL,
		client:  &http.Client{Timeout: pollinationsTimeout},
	}, nil
}

// Generate implements VideoProvider. It calls the Pollinations /v1/images/generations
// endpoint with the "wan" model, parses the JSON response, downloads the video from the
// returned URL, and saves it to outDir/<job_id>.mp4.
func (p *PollinationsProvider) Generate(ctx context.Context, req InferenceRequest, outDir string) (*InferenceResponse, error) {
	if req.Prompt == "" {
		return nil, fmt.Errorf("pollinations: prompt is required")
	}

	w, h := aspectToDimensions(req.AspectRatio)
	sizeStr := fmt.Sprintf("%dx%d", w, h)

	apiReq := pollinationsRequest{
		Model:          pollinationsModel,
		Prompt:         req.Prompt,
		Size:           sizeStr,
		ResponseFormat: "url",
	}

	if req.MediaURL != "" {
		dataURI, err := loadImageAsDataURI(req.MediaURL)
		if err != nil {
			log.Printf("[pollinations] job %s: image load error: %v", req.JobID, err)
			return nil, fmt.Errorf("pollinations: could not load source image for image-to-video: %w", err)
		}
		apiReq.Image = dataURI
		log.Printf("[pollinations] job %s: image-to-video mode", req.JobID)
	} else {
		log.Printf("[pollinations] job %s: text-to-video mode", req.JobID)
	}

	bodyBytes, err := json.Marshal(apiReq)
	if err != nil {
		return nil, fmt.Errorf("pollinations: marshal request: %w", err)
	}

	endpoint := p.baseURL + "/v1/images/generations"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("pollinations: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	log.Printf("[pollinations] job %s: submitting to %s model=%s size=%s", req.JobID, endpoint, pollinationsModel, sizeStr)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("pollinations: HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("pollinations: read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("pollinations: API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var apiResp pollinationsResponse
	if err := json.Unmarshal(responseBody, &apiResp); err != nil {
		return nil, fmt.Errorf("pollinations: decode response JSON: %w", err)
	}

	if len(apiResp.Data) == 0 || apiResp.Data[0].URL == "" {
		return nil, fmt.Errorf("pollinations: API response contains no URL (got: %s)", string(responseBody))
	}

	videoURL := apiResp.Data[0].URL
	log.Printf("[pollinations] job %s: generation success, downloading video from %s", req.JobID, videoURL)

	// Fetch actual video bytes from the URL.
	videoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, videoURL, nil)
	if err != nil {
		return nil, fmt.Errorf("pollinations: build video download request: %w", err)
	}

	videoResp, err := p.client.Do(videoReq)
	if err != nil {
		return nil, fmt.Errorf("pollinations: video download failed: %w", err)
	}
	defer videoResp.Body.Close()

	if videoResp.StatusCode < 200 || videoResp.StatusCode >= 300 {
		videoErrBody, _ := io.ReadAll(io.LimitReader(videoResp.Body, 512))
		return nil, fmt.Errorf("pollinations: video download returned HTTP %d: %s", videoResp.StatusCode, strings.TrimSpace(string(videoErrBody)))
	}

	videoBytes, err := io.ReadAll(io.LimitReader(videoResp.Body, maxVideoBytes))
	if err != nil {
		return nil, fmt.Errorf("pollinations: read video bytes: %w", err)
	}
	if len(videoBytes) == 0 {
		return nil, fmt.Errorf("pollinations: downloaded video is empty")
	}

	if !looksLikeMP4(videoBytes) {
		snippet := string(videoBytes)
		if len(snippet) > 256 {
			snippet = snippet[:256]
		}
		return nil, fmt.Errorf("pollinations: downloaded file is not a valid video (got: %q)", snippet)
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("pollinations: create output dir: %w", err)
	}
	outPath := filepath.Join(outDir, req.JobID+".mp4")
	if err := os.WriteFile(outPath, videoBytes, 0o644); err != nil {
		return nil, fmt.Errorf("pollinations: write video file: %w", err)
	}

	log.Printf("[pollinations] job %s: video saved (%d bytes)", req.JobID, len(videoBytes))

	return &InferenceResponse{
		Status:    "COMPLETED",
		VideoPath: outPath,
		ModelName: pollinationsModel,
	}, nil
}

// aspectToDimensions converts a "W:H" ratio string into pixel dimensions.
func aspectToDimensions(ratio string) (w, h int) {
	switch ratio {
	case "9:16":
		return 720, 1280
	case "1:1":
		return 720, 720
	case "4:3":
		return 960, 720
	case "21:9":
		return 1280, 548
	default:
		return 1280, 720
	}
}

// loadImageAsDataURI reads an image file and returns a base64 data URI.
// mediaURL is a path like "/uploads/abc123.jpg"; resolved against MEDIA_STORAGE_PATH.
func loadImageAsDataURI(mediaURL string) (string, error) {
	storagePath := os.Getenv("MEDIA_STORAGE_PATH")
	if storagePath == "" {
		storagePath = "./videos_image_storage"
	}

	rel := strings.TrimPrefix(mediaURL, "/")
	absPath := filepath.Join(storagePath, rel)
	cleanedStorage := filepath.Clean(storagePath)
	cleanedAbs := filepath.Clean(absPath)
	if !strings.HasPrefix(cleanedAbs+string(os.PathSeparator), cleanedStorage+string(os.PathSeparator)) {
		return "", fmt.Errorf("media URL escapes storage root")
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", fmt.Errorf("read image file: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("image file is empty")
	}

	mime := detectMIME(data)
	encoded := base64.StdEncoding.EncodeToString(data)
	return "data:" + mime + ";base64," + encoded, nil
}

// detectMIME returns a MIME type string from the first bytes of data.
func detectMIME(data []byte) string {
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return "image/png"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	return "image/jpeg"
}

// looksLikeMP4 performs a minimal sanity check on the response body.
func looksLikeMP4(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	boxType := string(b[4:8])
	switch boxType {
	case "ftyp", "mdat", "moov", "wide", "free", "pnot":
		return true
	}
	// WebM / EBML header
	if len(b) >= 4 && b[0] == 0x1a && b[1] == 0x45 && b[2] == 0xdf && b[3] == 0xa3 {
		return true
	}
	return false
}