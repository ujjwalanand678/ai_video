// Package queue provides the Redis client wrapper used by the API Gateway
// for job enqueueing and job metadata (see implementation_plan.md §1.3).
package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis wraps the go-redis client along with the queue key constants.
type Redis struct {
	Client *redis.Client
}

const (
	// VideoJobsKey is the Redis LIST holding pending generation job payloads.
	VideoJobsKey = "video_jobs"
	// MediaJobsKey is the Redis STREAM for FFmpeg post-processing tasks.
	MediaJobsKey = "media_jobs"
	// FailedJobsKey is the Redis LIST for dead-letter job auditing.
	FailedJobsKey = "failed_jobs"
)

// New creates a Redis client and pings it to fail fast on misconfiguration.
func New(ctx context.Context, url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}

	client := redis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}

	return &Redis{Client: client}, nil
}

// Close gracefully releases the Redis connection.
func (r *Redis) Close() error {
	return r.Client.Close()
}

// PushVideoJob appends a serialized job payload to the video_jobs LIST.
func (r *Redis) PushVideoJob(ctx context.Context, payload string) error {
	return r.Client.LPush(ctx, VideoJobsKey, payload).Err()
}

// SetJobHash stores job metadata (status, started_at, progress) in the job:<id> HASH.
func (r *Redis) SetJobHash(ctx context.Context, jobID string, fields map[string]any) error {
	key := fmt.Sprintf("job:%s", jobID)
	return r.Client.HSet(ctx, key, fields).Err()
}

// QueueLen returns the current length of a Redis queue.
func (r *Redis) QueueLen(ctx context.Context, key string) (int64, error) {
	return r.Client.LLen(ctx, key).Result()
}

// StreamLen returns the number of pending entries in a Redis stream.
func (r *Redis) StreamLen(ctx context.Context, key string) (int64, error) {
	return r.Client.XLen(ctx, key).Result()
}