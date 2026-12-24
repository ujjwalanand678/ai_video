// Command worker is the queue consumer. It routes jobs to the configured
// self-hosted inference service, then pushes completed MP4s to post-processing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ujjwalanand678/ai_video/backend/internal/adapters"
	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/orchestrator"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
	"github.com/ujjwalanand678/ai_video/backend/internal/services"
	"github.com/ujjwalanand678/ai_video/backend/internal/worker"
)

const blockDur = 5 * time.Second

type activeJobCancels struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func (a *activeJobCancels) register(jobID string, cancel context.CancelFunc) {
	a.mu.Lock()
	a.cancels[jobID] = cancel
	a.mu.Unlock()
}

func (a *activeJobCancels) remove(jobID string) {
	a.mu.Lock()
	delete(a.cancels, jobID)
	a.mu.Unlock()
}

func (a *activeJobCancels) cancel(jobID string) {
	a.mu.Lock()
	fn, ok := a.cancels[jobID]
	a.mu.Unlock()
	if ok {
		log.Printf("[worker] received cancel signal for active job %s", jobID)
		fn()
	}
}

type videoJob struct {
	JobID    string `json:"job_id"`
	UserID   string `json:"user_id"`
	Type     string `json:"type"`
	Prompt   string `json:"prompt"`
	MediaURL string `json:"media_url"`
	Settings struct {
		DurationSec       int    `json:"duration_sec"`
		AspectRatio       string `json:"aspect_ratio"`
		Resolution        string `json:"resolution"`
		Model             string `json:"model"`
		AutoSwitch        *bool  `json:"auto_switch"`
		AllowPaidOverride bool   `json:"allow_paid_override"`
		NegativePrompt    string `json:"negative_prompt"`
		SourceVideoURL    string `json:"source_video_url"`
		ProjectID         string `json:"project_id"`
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
			"runway":       os.Getenv("RUNWAY_API_KEY"),
			"luma":         os.Getenv("LUMA_API_KEY"),
			"replicate":    os.Getenv("REPLICATE_API_TOKEN"),
		}); pkErr == nil {
			pkSvc = svc
		} else {
			log.Printf("[worker] warning: provider key service disabled: %v", pkErr)
		}
	}

	registry := adapters.NewRegistry(adapters.RegistryConfigFromConfig(cfg))
	engine := orchestrator.New(registry)
	consumerName, _ := os.Hostname()
	if consumerName == "" {
		consumerName = "worker-1"
	}

	// Listen for real-time job cancellation signals via Redis Pub/Sub.
	active := &activeJobCancels{cancels: map[string]context.CancelFunc{}}
	go func() {
		sub, sErr := rdb.SubscribeJobCancel(ctx)
		if sErr != nil {
			log.Printf("[worker] warning: cancel subscription failed: %v", sErr)
			return
		}
		defer sub.Close()
		ch := sub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				active.cancel(strings.TrimSpace(msg.Payload))
			}
		}
	}()

	log.Printf("[worker] consumer started (stream=%s group=%s consumer=%s AI_BILLING_MODE=%s, %d adapters)",
		queue.VideoJobsStream, queue.VideoGroupName, consumerName, registry.BillingMode(), len(registry.All()))

	handlePayload := func(payload string) {
		var job videoJob
		if err := json.Unmarshal([]byte(payload), &job); err != nil {
			log.Printf("[worker] decode job: %v", err)
			return
		}
		if err := jobs.MarkProcessing(ctx, job.JobID); err != nil {
			log.Printf("[worker] cannot start job %s: %v", job.JobID, err)
			return
		}
		jobCtx, jobCancel := context.WithCancel(ctx)
		active.register(job.JobID, jobCancel)
		defer func() {
			active.remove(job.JobID)
			jobCancel()
		}()

		publishJobEvent(ctx, rdb, "job.started", job.JobID, 0, "", "")
		if err := process(jobCtx, &job, cfg, db, rdb, pkSvc, engine); err != nil {
			if errors.Is(err, context.Canceled) {
				log.Printf("[worker] job %s cancelled mid-flight", job.JobID)
				publishJobEvent(ctx, rdb, "job.failed", job.JobID, 0, "", "cancelled by user")
				return
			}
			log.Printf("[worker] job %s failed: %v", job.JobID, err)
			if dbErr := jobs.MarkFailed(ctx, job.JobID, err.Error()); dbErr != nil {
				log.Printf("[worker] persist failure: %v", dbErr)
			}
			publishJobEvent(ctx, rdb, "job.failed", job.JobID, 0, "", err.Error())
		}
	}

	// Periodically reclaim stale pending entries orphaned by crashed workers.
	lastClaim := time.Time{}
	for {
		select {
		case <-ctx.Done():
			log.Println("[worker] shutting down")
			return
		default:
		}
		if time.Since(lastClaim) >= 30*time.Second {
			lastClaim = time.Now()
			if claimed, cErr := rdb.ClaimStaleVideoJobs(ctx, queue.VideoGroupName, consumerName, 5*time.Minute, 2); cErr == nil && len(claimed) > 0 {
				for _, msg := range claimed {
					raw, _ := msg.Values["payload"].(string)
					if raw != "" {
						log.Printf("[worker] reclaimed stale stream entry %s", msg.ID)
						handlePayload(raw)
					}
					if ackErr := rdb.AckVideoStream(ctx, msg.ID); ackErr != nil {
						log.Printf("[worker] xack reclaimed %s: %v", msg.ID, ackErr)
					}
				}
			}
		}
		streams, err := rdb.ReadVideoStream(ctx, queue.VideoGroupName, consumerName, 1, blockDur)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[worker] stream read: %v", err)
			time.Sleep(time.Second)
			continue
		}
		for _, stream := range streams {
			for _, msg := range stream.Messages {
				raw, _ := msg.Values["payload"].(string)
				if raw != "" {
					handlePayload(raw)
				}
				if ackErr := rdb.AckVideoStream(ctx, msg.ID); ackErr != nil {
					log.Printf("[worker] xack %s: %v", msg.ID, ackErr)
				}
			}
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

func mapJobOperation(jobType string) adapters.Operation {
	switch strings.TrimSpace(jobType) {
	case "image_to_video":
		return adapters.OpImageToVideo
	case "video_to_video":
		return adapters.OpVideoToVideo
	case "video_edit":
		return adapters.OpVideoEdit
	default:
		return adapters.OpTextToVideo
	}
}

func persistExecutionAudit(ctx context.Context, db *database.DB, job *videoJob, execOut *orchestrator.ExecutionOutput) {
	if db == nil || execOut == nil {
		return
	}
	for _, a := range execOut.Attempts {
		_, _ = db.Pool.Exec(ctx, `
			INSERT INTO generation_attempts (generation_id, job_id, user_id, provider_id, model_id, attempt_number, status, error_class, error_message, actual_cost_usd, started_at, finished_at)
			VALUES ($1::uuid, $1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			job.JobID, job.UserID, a.ProviderID, a.ModelID, a.AttemptNumber, a.Status, string(a.ErrorClass), a.ErrorMessage, a.CostUSD, a.StartedAt, a.FinishedAt)

		successInc, failInc := 0, 0
		if a.Status == "COMPLETED" {
			successInc = 1
		} else {
			failInc = 1
		}
		_, _ = db.Pool.Exec(ctx, `
			INSERT INTO provider_usage (user_id, provider_id, model_id, usage_date, requests_count, success_count, failure_count, estimated_cost_usd)
			VALUES ($1, $2, $3, CURRENT_DATE, 1, $4, $5, $6)
			ON CONFLICT (user_id, provider_id, model_id, usage_date) DO UPDATE SET
				requests_count = provider_usage.requests_count + 1,
				success_count = provider_usage.success_count + EXCLUDED.success_count,
				failure_count = provider_usage.failure_count + EXCLUDED.failure_count,
				estimated_cost_usd = provider_usage.estimated_cost_usd + EXCLUDED.estimated_cost_usd,
				updated_at = CURRENT_TIMESTAMP`,
			job.UserID, a.ProviderID, a.ModelID, successInc, failInc, a.CostUSD)
	}
	for _, s := range execOut.Switches {
		_, _ = db.Pool.Exec(ctx, `
			INSERT INTO model_switches (generation_id, job_id, user_id, from_provider, from_model, to_provider, to_model, reason, error_class, automatic)
			VALUES ($1::uuid, $1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)`,
			job.JobID, job.UserID, s.FromProvider, s.FromModel, s.ToProvider, s.ToModel, s.Reason, string(s.ErrorClass), s.Automatic)
	}
	retries := len(execOut.Attempts) - 1
	if retries < 0 {
		retries = 0
	}
	var cost float64
	if execOut.Result != nil {
		cost = execOut.Result.CostUSD
	}
	_, _ = db.Pool.Exec(ctx, `
		UPDATE jobs
		SET provider_id = $2, model_id = $3, retry_count = $4, actual_cost_usd = $5, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1::uuid`,
		job.JobID, execOut.ProviderID, execOut.SelectedID, retries, cost)
}

func process(ctx context.Context, job *videoJob, cfg *config.Config, db *database.DB, rdb *queue.Redis, pkSvc *services.ProviderKeyService, engine *orchestrator.Engine) error {
	duration, aspect := job.Settings.DurationSec, job.Settings.AspectRatio
	if duration <= 0 {
		duration = 5
	}
	if aspect == "" {
		aspect = "16:9"
	}
	resolution := job.Settings.Resolution
	if resolution == "" {
		resolution = "720p"
	}

	autoSwitch := true
	if job.Settings.AutoSwitch != nil {
		autoSwitch = *job.Settings.AutoSwitch
	} else if db != nil {
		var prefAuto bool
		if err := db.Pool.QueryRow(ctx, `SELECT auto_switch_enabled FROM user_preferences WHERE user_id = $1`, job.UserID).Scan(&prefAuto); err == nil {
			autoSwitch = prefAuto
		}
	}

	keyLookup := adapters.KeyStateLookup{}
	if pkSvc != nil {
		if items, err := pkSvc.List(ctx, job.UserID); err == nil {
			for _, it := range items {
				keyLookup[it.Provider] = struct {
					Configured bool
					Source     string
					Hint       string
				}{Configured: it.Configured, Source: it.Source, Hint: it.Hint}
			}
		}
	}

	outDir := filepath.Join(cfg.MediaStoragePath, "temp")
	execOut, err := engine.Execute(ctx, orchestrator.ExecutionInput{
		Request: adapters.GenerationRequest{
			GenerationID:   job.JobID,
			JobID:          job.JobID,
			UserID:         job.UserID,
			Operation:      mapJobOperation(job.Type),
			Prompt:         job.Prompt,
			NegativePrompt: job.Settings.NegativePrompt,
			MediaURL:       job.MediaURL,
			SourceVideoURL: job.Settings.SourceVideoURL,
			AspectRatio:    aspect,
			Resolution:     resolution,
			DurationSec:    duration,
			OutputDir:      outDir,
		},
		PreferredModel:    strings.TrimSpace(job.Settings.Model),
		AutoSwitch:        autoSwitch,
		AllowPaidOverride: job.Settings.AllowPaidOverride,
		MaxAttempts:       3,
		KeyLookup:      keyLookup,
		KeyResolver: func(rctx context.Context, ruid, providerKeyID string) string {
			if pkSvc == nil {
				return ""
			}
			return pkSvc.ResolveKey(rctx, ruid, providerKeyID)
		},
	})
	persistExecutionAudit(ctx, db, job, execOut)
	if err != nil {
		return err
	}
	if execOut == nil || execOut.Result == nil || execOut.Result.VideoPath == "" {
		return fmt.Errorf("orchestrator did not return a video path")
	}

	task, err := json.Marshal(worker.PostProcessInput{
		JobID:         job.JobID,
		UserID:        job.UserID,
		SourcePath:    execOut.Result.VideoPath,
		ExtractPoster: true,
		OutputPath:    cfg.MediaStoragePath + "/processed/" + job.JobID + ".mp4",
		PosterPath:    cfg.MediaStoragePath + "/posters/" + job.JobID + ".jpg",
		AspectRatio:   aspect,
		ProviderUsed:  execOut.SelectedID,
	})
	if err != nil {
		return err
	}
	if err := rdb.PushMediaJob(ctx, string(task)); err != nil {
		return err
	}
	log.Printf("[worker] job %s generated by %s (fallback=%v), media task queued", job.JobID, execOut.SelectedID, execOut.FallbackUsed)
	return nil
}
