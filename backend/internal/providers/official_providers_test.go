package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunwayProviderMockFlow(t *testing.T) {
	polls := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/image_to_video":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "rw_123"})
		case "/v1/tasks/rw_123":
			polls++
			if polls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "SUCCEEDED", "output": []string{srv.URL + "/video.mp4"}})
		case "/video.mp4":
			_, _ = w.Write([]byte("fake-mp4-bytes-rw"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := NewRunwayProvider("test_rw_key", func(r *RunwayProvider) {
		r.baseURL = srv.URL
		r.pollInterval = 5 * time.Millisecond
	})
	if err != nil {
		t.Fatalf("NewRunwayProvider: %v", err)
	}
	res, err := p.Generate(context.Background(), InferenceRequest{JobID: "rw_job", Prompt: "wave", DurationSec: 5, AspectRatio: "16:9"}, t.TempDir())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Status != "COMPLETED" || res.ModelName != "runway/gen-4.5" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestLumaProviderMockFlow(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dream-machine/v1/generations":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "lm_1"})
		case "/dream-machine/v1/generations/lm_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "completed", "assets": map[string]string{"video": srv.URL + "/out.mp4"}})
		case "/out.mp4":
			_, _ = w.Write([]byte("fake-mp4-bytes-lm"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := NewLumaProvider("test_lm_key", func(l *LumaProvider) {
		l.baseURL = srv.URL
		l.pollInterval = 5 * time.Millisecond
	})
	if err != nil {
		t.Fatalf("NewLumaProvider: %v", err)
	}
	res, err := p.Generate(context.Background(), InferenceRequest{JobID: "lm_job", Prompt: "sunset", DurationSec: 5}, t.TempDir())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Status != "COMPLETED" || res.ModelName != "luma/ray" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestReplicateProviderMockFlow(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models/wan-video/wan-2.1-1.3b/predictions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   "rp_1",
				"urls": map[string]string{"get": srv.URL + "/v1/predictions/rp_1"},
			})
		case "/v1/predictions/rp_1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "succeeded",
				"output": srv.URL + "/rp.mp4",
			})
		case "/rp.mp4":
			_, _ = w.Write([]byte("fake-mp4-bytes-rp"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := NewReplicateProvider("test_rp_key", func(rp *ReplicateProvider) {
		rp.baseURL = srv.URL
		rp.pollInterval = 5 * time.Millisecond
	})
	if err != nil {
		t.Fatalf("NewReplicateProvider: %v", err)
	}
	res, err := p.Generate(context.Background(), InferenceRequest{JobID: "rp_job", Prompt: "ocean", DurationSec: 5}, t.TempDir())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.Status != "COMPLETED" {
		t.Fatalf("unexpected result: %+v", res)
	}
}
