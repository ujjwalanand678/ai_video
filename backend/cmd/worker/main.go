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
		if err := process(ctx, &job, cfg, rdb); err != nil {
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

func process(ctx context.Context, job *videoJob, cfg *config.Config, rdb *queue.Redis) error {
	route, err := providers.LoadRoute(cfg.ModelConfigPath, "free_tier", job.Type)
	if err != nil {
		return err
	}
	var gen providers.VideoProvider
	switch route.Provider {
	case "pollinations":
		polKey := cfg.PollinationsAPIKey
		if polKey == "" {
			polKey = os.Getenv("POLLINATIONS_API_KEY")
		}
		p, err := providers.NewPollinationsProvider(polKey)
		if err != nil {
			return fmt.Errorf("pollinations provider init: %w", err)
		}
		gen = p
	case "huggingface":
		hfToken := os.Getenv("HUGGINGFACE_TOKEN")
		gen = providers.NewHuggingFaceProvider(hfToken)
	default:
		var initErr error
		gen, initErr = providers.NewInferenceProvider(route.Endpoint)
		if initErr != nil {
			return initErr
		}
	}
	duration, aspect := job.Settings.DurationSec, job.Settings.AspectRatio
	if duration <= 0 {
		duration = 5
	}
	if aspect == "" {
		aspect = "16:9"
	}
	outDir := filepath.Join(cfg.MediaStoragePath, "temp")
	result, err := gen.Generate(ctx, providers.InferenceRequest{
		JobID: job.JobID, Prompt: job.Prompt, Type: job.Type, Model: route.Model, MediaURL: job.MediaURL,
		DurationSec: duration, AspectRatio: aspect,
	}, outDir)
	if err != nil {
		return err
	}
	outPath := result.VideoPath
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
		ProviderUsed:  result.ModelName,
	})
	if err != nil {
		return err
	}
	if err := rdb.PushMediaJob(ctx, string(task)); err != nil {
		return err
	}
	log.Printf("[worker] job %s generated by %s, media task queued", job.JobID, route.Model)
	return nil
}
