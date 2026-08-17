package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
)

// Sentinel errors for job operations.
var (
	ErrJobNotFound        = errors.New("job not found")
	ErrJobNotCancellable  = errors.New("job is not cancellable")
	ErrInvalidJobType     = errors.New("invalid job type")
	ErrInvalidJobSettings = errors.New("invalid job settings")
)

// validJobTypes mirrors the job_type_enum PostgreSQL type.
var validJobTypes = map[string]bool{
	"text_to_video":  true,
	"image_to_video": true,
	"video_to_video": true,
	"video_edit":     true,
}

// Job is a row from the jobs table.
type Job struct {
	ID           string          `json:"job_id"`
	UserID       string          `json:"-"`
	Type         string          `json:"type"`
	Status       string          `json:"status"`
	Progress     int             `json:"progress"`
	CreditsCost  int             `json:"credits_cost"`
	Prompt       string          `json:"prompt,omitempty"`
	Settings     json.RawMessage `json:"settings,omitempty"`
	ErrorMessage string          `json:"error_message,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// JobService persists jobs and pushes them to the Redis pipeline.
type JobService struct {
	pool *pgxpool.Pool
	rdb  *queue.Redis
}

// NewJobService builds the job service.
func NewJobService(pool *pgxpool.Pool, rdb *queue.Redis) *JobService {
	return &JobService{pool: pool, rdb: rdb}
}

// CreateJob inserts a QUEUED jobs row and returns the Job.
func (s *JobService) CreateJob(ctx context.Context, userID, jobType, prompt string, creditsCost int, settings []byte) (*Job, error) {
	if !validJobTypes[jobType] {
		return nil, ErrInvalidJobType
	}
	if creditsCost <= 0 {
		return nil, errors.New("credits_cost must be positive")
	}
	if len(settings) == 0 {
		settings = []byte("{}")
	}
	if !json.Valid(settings) {
		return nil, ErrInvalidJobSettings
	}

	j := &Job{
		UserID:      userID,
		Type:        jobType,
		Status:      "QUEUED",
		Progress:    0,
		CreditsCost: creditsCost,
		Prompt:      prompt,
		Settings:    settings,
	}
	err := s.pool.QueryRow(ctx,
		`INSERT INTO jobs (user_id, type, status, progress, credits_cost, prompt, settings)
		 VALUES ($1, $2, 'QUEUED', 0, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		userID, jobType, creditsCost, prompt, settings).
		Scan(&j.ID, &j.CreatedAt, &j.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("insert job: %w", err)
	}
	return j, nil
}

// Enqueue pushes the serialized job payload to the video_jobs Redis LIST.
func (s *JobService) Enqueue(ctx context.Context, job *Job) error {
	if s.rdb == nil {
		return errors.New("redis queue not configured")
	}
	var mediaURL string
	if len(job.Settings) > 0 {
		var settingsMap map[string]any
		if err := json.Unmarshal(job.Settings, &settingsMap); err == nil {
			if v, ok := settingsMap["media_url"].(string); ok {
				mediaURL = v
			}
		}
	}

	payload, err := json.Marshal(map[string]any{
		"job_id":       job.ID,
		"user_id":      job.UserID,
		"type":         job.Type,
		"prompt":       job.Prompt,
		"media_url":    mediaURL,
		"credits_cost": job.CreditsCost,
		"settings":     job.Settings,
		"status":       job.Status,
		"created_at":   job.CreatedAt.UTC().Format(time.RFC3339),
	})
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	if err := s.rdb.PushVideoJob(ctx, string(payload)); err != nil {
		return fmt.Errorf("push to video_jobs: %w", err)
	}
	// Mirror status into the job:<id> HASH used for quick status checks.
	_ = s.rdb.SetJobHash(ctx, job.ID, map[string]any{
		"status":   job.Status,
		"progress": job.Progress,
	})
	return nil
}

// GetJob returns the caller's job by ID (enforces ownership).
func (s *JobService) GetJob(ctx context.Context, userID, jobID string) (*Job, error) {
	j := &Job{}
	err := s.pool.QueryRow(ctx,
		`SELECT id, user_id, type, status, progress, credits_cost,
		        COALESCE(prompt,''), COALESCE(settings,'{}'::jsonb), COALESCE(error_message,''),
		        created_at, updated_at
		 FROM jobs WHERE id = $1 AND user_id = $2`, jobID, userID).
		Scan(&j.ID, &j.UserID, &j.Type, &j.Status, &j.Progress, &j.CreditsCost,
			&j.Prompt, &j.Settings, &j.ErrorMessage, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrJobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get job: %w", err)
	}
	return j, nil
}

// MarkProcessing transitions a QUEUED job to PROCESSING and mirrors the state
// into the job:<id> Redis HASH. Returns ErrJobNotFound if the job is missing
// or was already cancelled (so the worker can abort gracefully).
func (s *JobService) MarkProcessing(ctx context.Context, jobID string) error {
	var updatedAt time.Time
	err := s.pool.QueryRow(ctx,
		`UPDATE jobs SET status = 'PROCESSING', updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND status = 'QUEUED'
		 RETURNING updated_at`, jobID).Scan(&updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrJobNotFound
	}
	if err != nil {
		return fmt.Errorf("mark job processing: %w", err)
	}
	_ = s.rdb.SetJobHash(ctx, jobID, map[string]any{
		"status":     "PROCESSING",
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
	return nil
}

// CompleteWithVideo marks a job COMPLETED, records progress 100, inserts the
// videos row, and mirrors the state into the job:<id> Redis HASH.
func (s *JobService) CompleteWithVideo(ctx context.Context, jobID, userID, videoURL, posterURL, provider string, durationMS int, aspectRatio string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin completion: %w", err)
	}
	defer tx.Rollback(ctx) // no-op after commit
	var status string
	err = tx.QueryRow(ctx, `
		UPDATE jobs SET status = 'COMPLETED', progress = 100, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND user_id = $2 AND status = 'PROCESSING'
		RETURNING status`, jobID, userID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		// A retried completion is safe only when the same job already completed.
		if checkErr := tx.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1 AND user_id = $2`, jobID, userID).Scan(&status); checkErr != nil {
			return fmt.Errorf("find job completion: %w", checkErr)
		}
		if status != "COMPLETED" {
			return fmt.Errorf("job is not processing")
		}
	} else if err != nil {
		return fmt.Errorf("mark job completed: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO videos (user_id, job_id, video_url, poster_url, duration, aspect_ratio, provider_used)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (job_id) DO UPDATE SET video_url = EXCLUDED.video_url, poster_url = EXCLUDED.poster_url,
		 duration = EXCLUDED.duration, aspect_ratio = EXCLUDED.aspect_ratio, provider_used = EXCLUDED.provider_used`,
		userID, jobID, videoURL, posterURL, durationMS, aspectRatio, provider)
	if err != nil {
		return fmt.Errorf("upsert video row: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit completion: %w", err)
	}
	_ = s.rdb.SetJobHash(ctx, jobID, map[string]any{
		"status":   "COMPLETED",
		"progress": 100,
	})
	return nil
}

// MarkFailed updates a job's status to FAILED with an error message and atomically
// refunds the deducted credits back to the user's credit balance (FR-1.2).
func (s *JobService) MarkFailed(ctx context.Context, jobID, message string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin mark failed tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var userID string
	var cost int
	var status string
	err = tx.QueryRow(ctx,
		`SELECT user_id, credits_cost, status FROM jobs WHERE id = $1`, jobID).
		Scan(&userID, &cost, &status)
	if err != nil {
		return fmt.Errorf("find job for failure: %w", err)
	}

	// If the job is already completed, failed, or cancelled, do not refund.
	if status == "COMPLETED" || status == "FAILED" || status == "CANCELLED" {
		return nil
	}

	// Update job status.
	_, err = tx.Exec(ctx,
		`UPDATE jobs SET status = 'FAILED', error_message = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1`, jobID, message)
	if err != nil {
		return fmt.Errorf("update job status to failed: %w", err)
	}

	// Refund credits to user balance.
	_, err = tx.Exec(ctx,
		`INSERT INTO user_credits (user_id, balance) VALUES ($1, $2)
		 ON CONFLICT (user_id) DO UPDATE SET balance = user_credits.balance + $2,
		     updated_at = CURRENT_TIMESTAMP`, userID, cost)
	if err != nil {
		return fmt.Errorf("refund failed job credits: %w", err)
	}

	// Audit the refund in ledger.
	_, err = tx.Exec(ctx,
		`INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
		 VALUES ($1, $2, 'REFUND_JOB_FAILED', $3)`, userID, cost, jobID)
	if err != nil {
		return fmt.Errorf("audit failed job refund ledger: %w", err)
	}

	return tx.Commit(ctx)
}

// CancelJob flips a QUEUED job to CANCELLED and returns the job so the caller
// can refund credits. Only QUEUED jobs may be cancelled.
func (s *JobService) CancelJob(ctx context.Context, userID, jobID string) (*Job, error) {
	j := &Job{}
	err := s.pool.QueryRow(ctx,
		`UPDATE jobs SET status = 'CANCELLED', updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND user_id = $2 AND status = 'QUEUED'
		 RETURNING id, user_id, type, status, progress, credits_cost,
		           COALESCE(prompt,''), COALESCE(settings,'{}'::jsonb),
		           created_at, updated_at`,
		jobID, userID).
		Scan(&j.ID, &j.UserID, &j.Type, &j.Status, &j.Progress, &j.CreditsCost,
			&j.Prompt, &j.Settings, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// Distinguish "does not exist" from "exists but not cancellable".
		exists, existsErr := s.jobExists(ctx, userID, jobID)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			return nil, ErrJobNotFound
		}
		return nil, ErrJobNotCancellable
	}
	if err != nil {
		return nil, fmt.Errorf("cancel job: %w", err)
	}
	return j, nil
}

func (s *JobService) jobExists(ctx context.Context, userID, jobID string) (bool, error) {
	var one int
	err := s.pool.QueryRow(ctx,
		`SELECT 1 FROM jobs WHERE id = $1 AND user_id = $2`, jobID, userID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check job exists: %w", err)
	}
	return true, nil
}

// VideoItem is the paginated gallery row (videos joined with jobs).
type VideoItem struct {
	ID        string    `json:"id"`
	JobID     string    `json:"job_id"`
	VideoURL  string    `json:"video_url"`
	PosterURL string    `json:"poster_url"`
	Duration  int       `json:"duration"`
	Aspect    string    `json:"aspect_ratio"`
	Provider  string    `json:"provider_used"`
	Prompt    string    `json:"prompt"`
	CreatedAt time.Time `json:"created_at"`
}

// ListVideos returns the caller's videos ordered newest-first with pagination.
func (s *JobService) ListVideos(ctx context.Context, userID string, page, limit, sortBy string) ([]VideoItem, int, error) {
	p, l := 1, 20
	if parsed, err := strconv.Atoi(page); err == nil && parsed > 0 {
		p = parsed
	}
	if parsed, err := strconv.Atoi(limit); err == nil && parsed >= 1 && parsed <= 100 {
		l = parsed
	}
	order := "v.created_at DESC"
	switch sortBy {
	case "oldest":
		order = "v.created_at ASC"
	case "duration":
		order = "v.duration DESC"
	}

	var total int
	if err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM videos v WHERE v.user_id = $1`, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count videos: %w", err)
	}

	rows, err := s.pool.Query(ctx,
		`SELECT v.id, v.job_id, v.video_url, v.poster_url, v.duration, v.aspect_ratio, v.provider_used,
		        COALESCE(j.prompt,''), v.created_at
		 FROM videos v LEFT JOIN jobs j ON j.id = v.job_id
		 WHERE v.user_id = $1 ORDER BY `+order+` LIMIT $2 OFFSET $3`,
		userID, l, (p-1)*l)
	if err != nil {
		return nil, 0, fmt.Errorf("list videos: %w", err)
	}
	defer rows.Close()

	out := []VideoItem{}
	for rows.Next() {
		var it VideoItem
		if err := rows.Scan(&it.ID, &it.JobID, &it.VideoURL, &it.PosterURL, &it.Duration,
			&it.Aspect, &it.Provider, &it.Prompt, &it.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan video: %w", err)
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}
