// Command worker is the Phase 3 queue consumer: it pops jobs from the
// video_jobs LIST, generates procedural videos with the free FFmpeg provider,
// and pushes post-processing tasks onto the media_jobs stream.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/providers"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

const blockDur = 10 * time.Second

type videoJob struct {
	JobID    string `json:"job_id"`
	UserID   string `json:"user_id"`
	Type     string `json:"type"`
	Prompt   string `json:"prompt"`
	MediaURL string `json:"media_url"`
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

	gen := providers.NewFreeProvider()
	log.Println("[worker] Phase 3 consumer started (free FFmpeg provider)")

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
		publishJobEvent(ctx, rdb, "job.started", job.JobID, 0, "", "")
		if err := process(&job, gen, cfg, rdb); err != nil {
			log.Printf("[worker] job %s failed: %v", job.JobID, err)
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

// process generates a procedural video into videos_image_storage/generated and
// pushes a post-processing task onto the media_jobs stream.
func process(job *videoJob, gen *providers.FreeProvider, cfg *config.Config, rdb *queue.Redis) error {
	outPath := cfg.MediaStoragePath + "/generated/" + job.JobID + ".mp4"
	
	// Issue B Fix: Resolve URL path to local filesystem path
	sourceMediaPath := ""
	if job.MediaURL != "" {
		sourceMediaPath = cfg.MediaStoragePath + "/" + strings.TrimPrefix(job.MediaURL, "/")
	}

	poster, ms, err := gen.Generate(context.Background(), job.Prompt, job.Type, 5, "16:9", sourceMediaPath, outPath)
	if err != nil {
		return err
	}
	_ = poster
	task, err := json.Marshal(worker.PostProcessInput{
		JobID:         job.JobID,
		UserID:        job.UserID,
		SourcePath:    outPath,
		ExtractPoster: true,
		OutputPath:    cfg.MediaStoragePath + "/processed/" + job.JobID + ".mp4",
		PosterPath:    cfg.MediaStoragePath + "/posters/" + job.JobID + ".jpg",
	})
	if err != nil {
		return err
	}
	_ = ms
	if err := rdb.PushMediaJob(context.Background(), string(task)); err != nil {
		return err
	}
	log.Printf("[worker] job %s generated, media task queued", job.JobID)
	return nil
}
