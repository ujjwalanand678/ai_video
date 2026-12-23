// Command media-worker is the Phase 3 post-processing consumer. It reads
// post-process tasks from the media_jobs stream, runs FFmpeg filtering
// (crop, watermark, poster), persists results, sends the completion webhook,
// and ACKs the stream entry.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/webhook"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

const (
	consumer = "media-worker-1"
	count    = 1
)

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
		log.Printf("[media-worker] marshal event: %v", err)
		return
	}
	if err := rdb.PublishJobEvent(ctx, string(payload)); err != nil {
		log.Printf("[media-worker] publish event: %v", err)
	}
}

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rdb, err := queue.New(ctx, cfg.RedisURL)
	if err != nil {
		log.Fatalf("[media-worker] redis: %v", err)
	}
	defer rdb.Close()

	log.Println("[media-worker] Phase 3 consumer started")

	for {
		select {
		case <-ctx.Done():
			log.Println("[media-worker] shutting down")
			return
		default:
		}

		streams, err := rdb.ReadMediaJobs(ctx, queue.MediaGroupName, consumer, count)
		if err != nil {
			log.Printf("[media-worker] read: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if len(streams) == 0 {
			continue
		}

		for _, stream := range streams {
			for _, msg := range stream.Messages {
				payload, _ := msg.Values["payload"].(string)
				var in worker.PostProcessInput
				if err := json.Unmarshal([]byte(payload), &in); err != nil {
					log.Printf("[media-worker] decode: %v", err)
					_ = rdb.AckMediaJob(ctx, msg.ID)
					continue
				}
				if err := worker.Process(ctx, &in); err != nil {
					log.Printf("[media-worker] process %s: %v", in.JobID, err)
					if notifyErr := webhook.Send(ctx, cfg.WorkerWebhookURL, webhook.Payload{JobID: in.JobID, UserID: in.UserID, Status: "FAILED", ErrorMessage: err.Error()}, 3); notifyErr != nil {
						log.Printf("[media-worker] failure webhook %s: %v", in.JobID, notifyErr)
						continue
					}
					publishJobEvent(ctx, rdb, "job.failed", in.JobID, 0, "", err.Error())
					_ = rdb.AckMediaJob(ctx, msg.ID)
					continue
				}
				dur, _ := worker.FFProbeDuration(ctx, in.OutputPath)
				providerUsed := in.ProviderUsed
				if providerUsed == "" {
					providerUsed = "pollinations-wan"
				}
				err := webhook.Send(ctx, cfg.WorkerWebhookURL, webhook.Payload{
					JobID:        in.JobID,
					UserID:       in.UserID,
					Status:       "COMPLETED",
					VideoURL:     "/media/processed/" + in.JobID + ".mp4",
					PosterURL:    "/media/posters/" + in.JobID + ".jpg",
					DurationMS:   dur,
					AspectRatio:  in.AspectRatio,
					ProviderUsed: providerUsed,
				}, 3)
				if err != nil {
					log.Printf("[media-worker] webhook %s: %v", in.JobID, err)
					continue
				}
				publishJobEvent(ctx, rdb, "job.completed", in.JobID, 100,
					"/media/processed/"+in.JobID+".mp4", "")
				_ = rdb.AckMediaJob(ctx, msg.ID)
				log.Printf("[media-worker] job %s done", in.JobID)
			}
		}
	}
}
