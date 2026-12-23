// Command worker is the queue consumer. It routes jobs to the configured
// self-hosted inference service, then pushes completed MP4s to post-processing.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/providers"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

const blockDur = 10 * time.Second

type videoJob struct {
	JobID    string `json:"job_id"`
	UserID   string `json:"user_id"`
	Type     string `json:"type"`
	Prompt   string `json:"prompt"`
	MediaURL string `json:"media_url"`
	Settings struct {
		DurationSec int    `json:"duration_sec"`
		AspectRatio string `json:"aspect_ratio"`
		Model       string `json:"model"`
	} `json:"settings"`
}

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rdb, err := queue.New(ctx, cfg.RedisURL)
	if err != nil {
		log.Fatalf("[worker] redis: %v", err)
	}
	defer rdb.Close()
	db, err := database.Connect(ctx, cfg.DBDSN)
	if err != nil {
		log.Fatalf("[worker] database: %v", err)
	}
	defer db.Close()
	jobs := services.NewJobService(db.Pool, rdb)
	var pkSvc *services.ProviderKeyService
	if cfg.WebhookSecret != "" {
		if svc, pkErr := services.NewProviderKeyService(db.Pool, cfg.WebhookSecret, map[string]string{
			"gemini":       cfg.GeminiAPIKey,
			"json2video":   cfg.JSON2VideoAPIKey,
			"fal_ai":       cfg.FalKey,
			"pollinations": cfg.PollinationsAPIKey,
			"huggingface":  os.Getenv("HUGGINGFACE_TOKEN"),
		}); pkErr == nil {
			pkSvc = svc
		} else {
			log.Printf("[worker] warning: provider key service disabled: %v", pkErr)
		}
	}

	log.Println("[worker] consumer started (self-hosted inference routing)")

	for {
		select {
		case <-ctx.Done():
			log.Println("[worker] shutting down")
			return
		default:
		}
		payload, err := rdb.PopVideoJob(ctx, blockDur)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[worker] pop: %v", err)
			continue
		}
		var job videoJob
		if err := json.Unmarshal([]byte(payload), &job); err != nil {
			log.Printf("[worker] decode job: %v", err)
			continue
		}
		if err := jobs.MarkProcessing(ctx, job.JobID); err != nil {
			log.Printf("[worker] cannot start job %s: %v", job.JobID, err)
			continue
		}
		publishJobEvent(ctx, rdb, "job.started", job.JobID, 0, "", "")
		if err := process(ctx, &job, cfg, rdb, pkSvc); err != nil {
			log.Printf("[worker] job %s failed: %v", job.JobID, err)
			if dbErr := jobs.MarkFailed(ctx, job.JobID, err.Error()); dbErr != nil {
				log.Printf("[worker] persist failure: %v", dbErr)
			}
			publishJobEvent(ctx, rdb, "job.failed", job.JobID, 0, "", err.Error())
		}
	}
}

// publishJobEvent pushes a lifecycle event onto the jobs_events Redis Pub/Sub
// channel so every API pod fans it out to subscribed WebSocket clients (Phase 4).
func publishJobEvent(ctx context.Context, rdb *queue.Redis, evType, jobID string, progress int, resultURL, errMsg string) {
	payload, err := json.Marshal(map[string]any{
		"type":          evType,
		"job_id":        jobID,
		"progress":      progress,
		"result_url":    resultURL,
		"error_message": errMsg,
	})
	if err != nil {
		log.Printf("[worker] marshal event: %v", err)
		return
	}
	if err := rdb.PublishJobEvent(ctx, string(payload)); err != nil {
		log.Printf("[worker] publish event: %v", err)
	}
}

func resolveModelRoute(cfg *config.Config, job *videoJob) (provider, model, endpoint string, generateAudio bool, err error) {
	switch strings.TrimSpace(job.Settings.Model) {
	case "local-ffmpeg/zoompan-v1":
		return "local-ffmpeg", "zoompan-v1", "", false, nil
	case "gemini/veo-flow":
		return "gemini", cfg.GeminiVeoModel, "", true, nil
	case "json2video/flux-movie":
		return "json2video", "flux-schnell", "", false, nil
	case "pollinations/wan":
		return "pollinations", "wan", "https://gen.pollinations.ai/v1/images/generations", false, nil
	case "huggingface/flux-ffmpeg":
		return "huggingface", "black-forest-labs/FLUX.1-schnell", "", false, nil
	case "fal-ai/ltx-video":
		return "fal_ai", "fal-ai/ltx-video", "", false, nil
	case "self-hosted/skyreels-v3":
		return "self-hosted", "skyreels-v3", "http://inference:8000/v1/skyreels/generate", false, nil
	case "fal-ai/kling-video/v3/standard":
		m := "fal-ai/kling-video/v3/standard/text-to-video"
		if job.Type == "image_to_video" {
			m = "fal-ai/kling-video/v3/standard/image-to-video"
		}
		return "fal_ai", m, "", true, nil
	case "fal-ai/kling-video/v3/pro":
		m := "fal-ai/kling-video/v3/pro/text-to-video"
		if job.Type == "image_to_video" {
			m = "fal-ai/kling-video/v3/pro/image-to-video"
		}
		return "fal_ai", m, "", true, nil
	}

	route, err := providers.LoadRoute(cfg.ModelConfigPath, "free_tier", job.Type)
	if err != nil {
		return "", "", "", false, err
	}
	audio := true
	if route.GenerateAudio != nil {
		audio = *route.GenerateAudio
	}
	return route.Provider, route.Model, route.Endpoint, audio, nil
}

func process(ctx context.Context, job *videoJob, cfg *config.Config, rdb *queue.Redis, pkSvc *services.ProviderKeyService) error {
	routeProvider, routeModel, routeEndpoint, routeAudio, err := resolveModelRoute(cfg, job)
	if err != nil {
		return err
	}
	duration, aspect := job.Settings.DurationSec, job.Settings.AspectRatio
	if duration <= 0 {
		duration = 5
	}
	if aspect == "" {
		aspect = "16:9"
	}
	outDir := filepath.Join(cfg.MediaStoragePath, "temp")

	var outPath, providerUsed string
	if routeProvider == "local-ffmpeg" {
		var sourceMediaPath string
		if job.MediaURL != "" {
			rel := strings.TrimPrefix(job.MediaURL, "/")
			candidate := filepath.Join(cfg.MediaStoragePath, rel)
			cleanedRoot := filepath.Clean(cfg.MediaStoragePath)
			cleanedCandidate := filepath.Clean(candidate)
			if !strings.HasPrefix(cleanedCandidate+string(os.PathSeparator), cleanedRoot+string(os.PathSeparator)) {
				return fmt.Errorf("invalid media_url: escapes storage root")
			}
			if _, statErr := os.Stat(cleanedCandidate); statErr != nil {
				return fmt.Errorf("source image not found: %w", statErr)
			}
			sourceMediaPath = cleanedCandidate
		}
		outPath = filepath.Join(outDir, job.JobID+".mp4")
		fp := providers.NewFreeProvider()
		if _, _, err := fp.Generate(ctx, job.Prompt, job.Type, duration, aspect, sourceMediaPath, outPath); err != nil {
			return err
		}
		providerUsed = "local-ffmpeg/" + routeModel
	} else {
		var gen providers.VideoProvider
		switch routeProvider {
		case "gemini":
			gemKey := cfg.GeminiAPIKey
			if pkSvc != nil {
				gemKey = pkSvc.ResolveKey(ctx, job.UserID, "gemini")
			} else if gemKey == "" {
				gemKey = os.Getenv("GEMINI_API_KEY")
			}
			p, err := providers.NewGeminiProvider(
				gemKey,
				providers.WithGeminiBaseURL(cfg.GeminiBaseURL),
				providers.WithGeminiDefaultModel(cfg.GeminiVeoModel),
			)
			if err != nil {
				return err
			}
			gen = p
		case "json2video":
			j2vKey := cfg.JSON2VideoAPIKey
			if pkSvc != nil {
				j2vKey = pkSvc.ResolveKey(ctx, job.UserID, "json2video")
			} else if j2vKey == "" {
				j2vKey = os.Getenv("JSON2VIDEO_API_KEY")
			}
			p, err := providers.NewJSON2VideoProvider(j2vKey)
			if err != nil {
				return err
			}
			gen = p
		case "fal_ai":
			falKey := cfg.FalKey
			if pkSvc != nil {
				falKey = pkSvc.ResolveKey(ctx, job.UserID, "fal_ai")
			} else if falKey == "" {
				falKey = os.Getenv("FAL_KEY")
			}
			p, err := providers.NewFalProvider(
				falKey,
				providers.WithFalBaseURL(cfg.FalBaseURL),
				providers.WithFalAudio(routeAudio),
			)
			if err != nil {
				return err
			}
			gen = p
		case "pollinations":
			polKey := cfg.PollinationsAPIKey
			if pkSvc != nil {
				polKey = pkSvc.ResolveKey(ctx, job.UserID, "pollinations")
			} else if polKey == "" {
				polKey = os.Getenv("POLLINATIONS_API_KEY")
			}
			p, err := providers.NewPollinationsProvider(polKey)
			if err != nil {
				return fmt.Errorf("pollinations provider init: %w", err)
			}
			gen = p
		case "huggingface":
			hfToken := os.Getenv("HUGGINGFACE_TOKEN")
			if pkSvc != nil {
				hfToken = pkSvc.ResolveKey(ctx, job.UserID, "huggingface")
			}
			gen = providers.NewHuggingFaceProvider(hfToken)
		default:
			var initErr error
			gen, initErr = providers.NewInferenceProvider(routeEndpoint)
			if initErr != nil {
				return initErr
			}
		}
		result, err := gen.Generate(ctx, providers.InferenceRequest{
			JobID: job.JobID, Prompt: job.Prompt, Type: job.Type, Model: routeModel, MediaURL: job.MediaURL,
			DurationSec: duration, AspectRatio: aspect,
		}, outDir)
		if err != nil {
			return err
		}
		outPath = result.VideoPath
		providerUsed = result.ModelName
	}
	if outPath == "" {
		return fmt.Errorf("inference service did not return a video path")
	}
	task, err := json.Marshal(worker.PostProcessInput{
		JobID:         job.JobID,
		UserID:        job.UserID,
		SourcePath:    outPath,
		ExtractPoster: true,
		OutputPath:    cfg.MediaStoragePath + "/processed/" + job.JobID + ".mp4",
		PosterPath:    cfg.MediaStoragePath + "/posters/" + job.JobID + ".jpg",
		AspectRatio:   aspect,
		ProviderUsed:  providerUsed,
	})
	if err != nil {
		return err
	}
	if err := rdb.PushMediaJob(ctx, string(task)); err != nil {
		return err
	}
	log.Printf("[worker] job %s generated by %s, media task queued", job.JobID, routeModel)
	return nil
}
