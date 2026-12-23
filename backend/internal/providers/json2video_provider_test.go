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

func TestNewJSON2VideoProviderRequiresKey(t *testing.T) {
	if _, err := NewJSON2VideoProvider("  "); err == nil {
		t.Fatal("expected error when API key is blank")
	}
}

func TestJSON2VideoFlow(t *testing.T) {
	var polls int32
	var gotKey string
	var gotBody map[string]any
	fakeMP4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v2/movies":
			gotKey = r.Header.Get("x-api-key")
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Errorf("decode body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"project": "proj_123",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/movies":
			if r.URL.Query().Get("project") != "proj_123" {
				t.Errorf("unexpected project query: %q", r.URL.Query().Get("project"))
			}
			status := "running"
			movieURL := ""
			if atomic.AddInt32(&polls, 1) >= 2 {
				status = "done"
				movieURL = srv.URL + "/render.mp4"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"movie": map[string]any{
					"status": status,
					"url":    movieURL,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/render.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(fakeMP4)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := NewJSON2VideoProvider("j2v-test-key", WithJSON2VideoBaseURL(srv.URL), WithJSON2VideoPollInterval(5*time.Millisecond))
	if err != nil {
		t.Fatalf("NewJSON2VideoProvider: %v", err)
	}

	outDir := t.TempDir()
	res, err := p.Generate(context.Background(), InferenceRequest{
		JobID:       "job_j2v",
		Prompt:      "Morning sunrise over village",
		Type:        "text_to_video",
		DurationSec: 5,
		AspectRatio: "16:9",
	}, outDir)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotKey != "j2v-test-key" {
		t.Fatalf("unexpected x-api-key header: %q", gotKey)
	}
	if gotBody["resolution"] != "hd" {
		t.Fatalf("unexpected resolution: %#v", gotBody["resolution"])
	}
	if res.Status != "COMPLETED" || res.VideoPath != filepath.Join(outDir, "job_j2v.mp4") {
		t.Fatalf("unexpected response: %+v", res)
	}
	b, err := os.ReadFile(res.VideoPath)
	if err != nil || len(b) != len(fakeMP4) {
		t.Fatalf("saved mp4 mismatch: err=%v len=%d", err, len(b))
	}
}

func TestJSON2VideoErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "project": "proj_err"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"movie": map[string]any{
				"status":  "error",
				"message": "quota exceeded",
			},
		})
	}))
	defer srv.Close()

	p, err := NewJSON2VideoProvider("j2v-test-key", WithJSON2VideoBaseURL(srv.URL), WithJSON2VideoPollInterval(5*time.Millisecond))
	if err != nil {
		t.Fatalf("NewJSON2VideoProvider: %v", err)
	}
	_, err = p.Generate(context.Background(), InferenceRequest{
		JobID:  "job_err",
		Prompt: "hello",
		Type:   "text_to_video",
	}, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("expected quota error, got %v", err)
	}
}
