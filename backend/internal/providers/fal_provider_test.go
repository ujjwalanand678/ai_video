package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewFalProviderRequiresKey(t *testing.T) {
	if _, err := NewFalProvider("   "); err == nil {
		t.Fatal("expected error when FAL_KEY is blank")
	}
}

func TestFalProviderImageToVideoFlow(t *testing.T) {
	var polls int32
	var receivedBody map[string]any
	var receivedAuth string

	fakeMP4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/fal-ai/kling-video/v3/standard/image-to-video":
			receivedAuth = r.Header.Get("Authorization")
			if err := json.NewDecoder(r.Body).Decode(&receivedBody); err != nil {
				t.Errorf("decode submit body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id":   "req_123",
				"status_url":   srv.URL + "/status",
				"response_url": srv.URL + "/result",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/status":
			n := atomic.AddInt32(&polls, 1)
			status := "IN_PROGRESS"
			if n >= 2 {
				status = "COMPLETED"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": status})
		case r.Method == http.MethodGet && r.URL.Path == "/result":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"video": map[string]any{"url": srv.URL + "/video.mp4"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/video.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(fakeMP4)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := NewFalProvider("test-key-xyz", WithFalBaseURL(srv.URL), WithFalAudio(true), WithFalPollInterval(5*time.Millisecond))
	if err != nil {
		t.Fatalf("NewFalProvider: %v", err)
	}

	outDir := t.TempDir()
	res, err := p.Generate(context.Background(), InferenceRequest{
		JobID:       "job_abc",
		Prompt:      "The woman raises her arm and says hello",
		Type:        "image_to_video",
		Model:       "fal-ai/kling-video/v3/standard/image-to-video",
		MediaURL:    "data:image/png;base64,iVBORw0KGgo=",
		DurationSec: 5,
		AspectRatio: "16:9",
	}, outDir)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if receivedAuth != "Key test-key-xyz" {
		t.Fatalf("unexpected auth header: %q", receivedAuth)
	}
	if receivedBody["generate_audio"] != true {
		t.Fatalf("expected generate_audio=true, got %#v", receivedBody["generate_audio"])
	}
	if receivedBody["start_image_url"] != "data:image/png;base64,iVBORw0KGgo=" {
		t.Fatalf("unexpected start_image_url: %#v", receivedBody["start_image_url"])
	}
	if res.Status != "COMPLETED" || res.VideoPath != filepath.Join(outDir, "job_abc.mp4") {
		t.Fatalf("unexpected response: %+v", res)
	}
	data, err := os.ReadFile(res.VideoPath)
	if err != nil || len(data) != len(fakeMP4) {
		t.Fatalf("saved mp4 mismatch: err=%v len=%d", err, len(data))
	}
}

func TestFalProviderReturnsFailureStatus(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id":   "req_fail",
				"status_url":   srv.URL + "/status",
				"response_url": srv.URL + "/result",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "FAILED",
			"error":  "upstream gpu error",
		})
	}))
	defer srv.Close()

	p, err := NewFalProvider("test-key", WithFalBaseURL(srv.URL), WithFalPollInterval(5*time.Millisecond))
	if err != nil {
		t.Fatalf("NewFalProvider: %v", err)
	}
	_, err = p.Generate(context.Background(), InferenceRequest{
		JobID:  "job_fail",
		Prompt: "hello",
		Type:   "text_to_video",
	}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "upstream gpu error") {
		t.Fatalf("expected failure error message, got %v", err)
	}
}
