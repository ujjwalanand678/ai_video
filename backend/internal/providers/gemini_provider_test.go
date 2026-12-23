package providers

import (
	"context"
	"encoding/base64"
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

func TestNewGeminiProviderRequiresKey(t *testing.T) {
	if _, err := NewGeminiProvider("   "); err == nil {
		t.Fatal("expected error when GEMINI_API_KEY is blank")
	}
}

func TestGeminiOmniInteractionFlow(t *testing.T) {
	fakeMP4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}
	var gotAuth string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/interactions" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("x-goog-api-key")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output_video": map[string]any{
				"data":      base64.StdEncoding.EncodeToString(fakeMP4),
				"mime_type": "video/mp4",
			},
		})
	}))
	defer srv.Close()

	p, err := NewGeminiProvider("gem-omni-key", WithGeminiBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewGeminiProvider: %v", err)
	}
	outDir := t.TempDir()
	res, err := p.Generate(context.Background(), InferenceRequest{
		JobID:       "job_omni",
		Prompt:      "Morning sunrise with birds",
		Type:        "text_to_video",
		DurationSec: 5,
		AspectRatio: "16:9",
	}, outDir)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotAuth != "gem-omni-key" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if gotBody["model"] != "gemini-omni-1.2-flash" {
		t.Fatalf("unexpected model: %#v", gotBody["model"])
	}
	if res.Status != "COMPLETED" || res.VideoPath != filepath.Join(outDir, "job_omni.mp4") {
		t.Fatalf("unexpected response: %+v", res)
	}
	b, err := os.ReadFile(res.VideoPath)
	if err != nil || len(b) != len(fakeMP4) {
		t.Fatalf("saved mp4 mismatch: err=%v len=%d", err, len(b))
	}
}

func TestGeminiProviderVeoFlow(t *testing.T) {
	var polls int32
	var submitAuth string
	var downloadAuth string
	fakeMP4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/models/veo-3.1-generate-preview:predictLongRunning":
			submitAuth = r.Header.Get("x-goog-api-key")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "operations/op_123",
				"done": false,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/operations/op_123":
			if atomic.AddInt32(&polls, 1) < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"name": "operations/op_123",
					"done": false,
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "operations/op_123",
				"done": true,
				"response": map[string]any{
					"generateVideoResponse": map[string]any{
						"generatedSamples": []map[string]any{
							{"video": map[string]any{"uri": srv.URL + "/download.mp4"}},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/download.mp4":
			downloadAuth = r.Header.Get("x-goog-api-key")
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(fakeMP4)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := NewGeminiProvider("gem-test-key", WithGeminiBaseURL(srv.URL), WithGeminiDefaultModel("veo-3.1-generate-preview"), WithGeminiPollInterval(5*time.Millisecond))
	if err != nil {
		t.Fatalf("NewGeminiProvider: %v", err)
	}

	outDir := t.TempDir()
	res, err := p.Generate(context.Background(), InferenceRequest{
		JobID:       "job_veo",
		Prompt:      "Morning village view with birds",
		Type:        "text_to_video",
		DurationSec: 5,
		AspectRatio: "16:9",
	}, outDir)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if submitAuth != "gem-test-key" || downloadAuth != "gem-test-key" {
		t.Fatalf("unexpected auth headers: submit=%q download=%q", submitAuth, downloadAuth)
	}
	if res.Status != "COMPLETED" || res.VideoPath != filepath.Join(outDir, "job_veo.mp4") {
		t.Fatalf("unexpected response: %+v", res)
	}
}

func TestGeminiProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"code": 403, "message": "billing required"},
		})
	}))
	defer srv.Close()

	p, err := NewGeminiProvider("gem-test-key", WithGeminiBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewGeminiProvider: %v", err)
	}
	_, err = p.Generate(context.Background(), InferenceRequest{
		JobID:  "job_err",
		Prompt: "hello",
		Type:   "text_to_video",
	}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "billing required") {
		t.Fatalf("expected billing error, got %v", err)
	}
}

func TestClampVeoDuration(t *testing.T) {
	if clampVeoDuration(3) != 4 || clampVeoDuration(5) != 6 || clampVeoDuration(10) != 8 {
		t.Fatal("unexpected duration clamping")
	}
}
