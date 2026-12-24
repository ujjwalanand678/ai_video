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

// JobsEventsChannel is the Redis Pub/Sub channel used for real-time job
// lifecycle events (Phase 4 WebSocket bridge).
const JobsEventsChannel = "jobs_events"

// PublishJobEvent publishes a job lifecycle event to the jobs_events channel.
func (r *Redis) PublishJobEvent(ctx context.Context, payload string) error {
	return r.Client.Publish(ctx, JobsEventsChannel, payload).Err()
}

// SubscribeJobEvents returns a Pub/Sub subscription to jobs_events. The caller
// must Close it when done.
func (r *Redis) SubscribeJobEvents(ctx context.Context) (*redis.PubSub, error) {
	sub := r.Client.Subscribe(ctx, JobsEventsChannel)
	if _, err := sub.Receive(ctx); err != nil {
		return nil, err
	}
	return sub, nil
}

// WatchdogLockKey is the Redis STRING lock used for Watchdog HA coordination.
const WatchdogLockKey = "watchdog-lock"

// QueueLen returns the current length of a Redis queue.
func (r *Redis) QueueLen(ctx context.Context, key string) (int64, error) {
	return r.Client.LLen(ctx, key).Result()
}

// StreamLen returns the number of pending entries in a Redis stream.
func (r *Redis) StreamLen(ctx context.Context, key string) (int64, error) {
	return r.Client.XLen(ctx, key).Result()
}

// AcquireWatchdogLock atomically takes the watchdog HA lock with SET NX EX.
// Returns true if this instance won the lock.
func (r *Redis) AcquireWatchdogLock(ctx context.Context, owner string, ttlSeconds int) (bool, error) {
	ok, err := r.Client.SetNX(ctx, WatchdogLockKey, owner, time.Duration(ttlSeconds)*time.Second).Result()
	if err != nil {
		return false, fmt.Errorf("acquire watchdog lock: %w", err)
	}
	return ok, nil
}

// RenewWatchdogLock extends the lock TTL if this instance still holds it
// (Lua compare-and-set so a stale owner cannot extend).
func (r *Redis) RenewWatchdogLock(ctx context.Context, owner string, ttlSeconds int) error {
	const script = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('EXPIRE', KEYS[1], ARGV[2])
end
return 0`
	ok, err := r.Client.Eval(ctx, script, []string{WatchdogLockKey}, owner, ttlSeconds).Int()
	if err != nil {
		return fmt.Errorf("renew watchdog lock: %w", err)
	}
	if ok != 1 {
		return fmt.Errorf("watchdog lock lost to another instance")
	}
	return nil
}

// ReleaseWatchdogLock removes the lock if this instance still owns it.
func (r *Redis) ReleaseWatchdogLock(ctx context.Context, owner string) error {
	const script = `
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0`
	if err := r.Client.Eval(ctx, script, []string{WatchdogLockKey}, owner).Err(); err != nil {
		return fmt.Errorf("release watchdog lock: %w", err)
	}
	return nil
}

// PushFailedJob appends a serialized job payload to the failed_jobs dead-letter
// list for auditing (watchdog path).
func (r *Redis) PushFailedJob(ctx context.Context, payload string) error {
	return r.Client.LPush(ctx, FailedJobsKey, payload).Err()
}

// PopVideoJob atomically pops the oldest job payload from the video_jobs LIST
// (FIFO). Blocks up to blockDur; returns the raw JSON payload string.
func (r *Redis) PopVideoJob(ctx context.Context, blockDur time.Duration) (string, error) {
	res, err := r.Client.BRPop(ctx, blockDur, VideoJobsKey).Result()
	if err != nil {
		return "", err
	}
	// BRPop returns [key, value]; value is at index 1.
	if len(res) != 2 {
		return "", fmt.Errorf("unexpected BRPop result: %v", res)
	}
	return res[1], nil
}

// PushMediaJob appends a serialized media post-processing task to the
// media_jobs Redis STREAM.
func (r *Redis) PushMediaJob(ctx context.Context, payload string) error {
	return r.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: MediaJobsKey,
		Values: map[string]any{"payload": payload},
	}).Err()
}

// ReadMediaJobs reads up to count new entries from the media_jobs stream as a
// consumer-group member. It creates the group if missing.
func (r *Redis) ReadMediaJobs(ctx context.Context, group, consumer string, count int64) ([]redis.XStream, error) {
	if err := r.createGroup(ctx, group); err != nil {
		return nil, err
	}
	streams, err := r.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    group,
		Consumer: consumer,
		Streams:  []string{MediaJobsKey, ">"},
		Count:    count,
		Block:    5 * time.Second,
	}).Result()
	if err == redis.Nil {
		return nil, nil
	}
	return streams, err
}

// AckMediaJob acknowledges a processed media_jobs entry (removes it from the
// consumer group's pending list).
func (r *Redis) AckMediaJob(ctx context.Context, entryID string) error {
	return r.Client.XAck(ctx, MediaJobsKey, MediaGroupName, entryID).Err()
}

// createGroup ensures the consumer group exists on media_jobs (XGROUP CREATE
// MKSTREAM); ignores the BUSYGROUP error when it already exists.
func (r *Redis) createGroup(ctx context.Context, group string) error {
	cmd := r.Client.XGroupCreateMkStream(ctx, MediaJobsKey, group, "0")
	if err := cmd.Err(); err != nil && !isBusyGroup(err) {
		return fmt.Errorf("create consumer group: %w", err)
	}
	return nil
}

func isBusyGroup(err error) bool {
	return err != nil && err.Error() == "BUSYGROUP Consumer Group name already exists"
}

// MediaGroupName is the consumer-group name used by media-worker instances.
const MediaGroupName = "media-workers"

// VideoJobsStream is the durable Redis STREAM holding generation job payloads
// (Phase 3: replaces fire-and-forget LIST BRPOP with XREADGROUP/XACK).
const (
	VideoJobsStream  = "video_jobs_stream"
	VideoGroupName   = "video-workers"
	JobCancelChannel = "job_cancel"
)

// EnqueueVideoStream appends a serialized generation job to video_jobs_stream.
func (r *Redis) EnqueueVideoStream(ctx context.Context, payload string) (string, error) {
	return r.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: VideoJobsStream,
		Values: map[string]any{"payload": payload},
	}).Result()
}

// ReadVideoStream reads up to count new entries from video_jobs_stream as a
// consumer-group member, creating the group if missing.
func (r *Redis) ReadVideoStream(ctx context.Context, group, consumer string, count int64, block time.Duration) ([]redis.XStream, error) {
	if err := r.ensureStreamGroup(ctx, VideoJobsStream, group); err != nil {
		return nil, err
	}
	streams, err := r.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    group,
		Consumer: consumer,
		Streams:  []string{VideoJobsStream, ">"},
		Count:    count,
		Block:    block,
	}).Result()
	if err == redis.Nil {
		return nil, nil
	}
	return streams, err
}

// AckVideoStream acknowledges a processed video_jobs_stream entry.
func (r *Redis) AckVideoStream(ctx context.Context, entryID string) error {
	return r.Client.XAck(ctx, VideoJobsStream, VideoGroupName, entryID).Err()
}

// ClaimStaleVideoJobs reclaims pending entries idle longer than minIdle so a
// restarted worker can recover jobs orphaned by a crashed consumer.
func (r *Redis) ClaimStaleVideoJobs(ctx context.Context, group, consumer string, minIdle time.Duration, count int64) ([]redis.XMessage, error) {
	if err := r.ensureStreamGroup(ctx, VideoJobsStream, group); err != nil {
		return nil, err
	}
	msgs, _, err := r.Client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream:   VideoJobsStream,
		Group:    group,
		Consumer: consumer,
		MinIdle:  minIdle,
		Start:    "0-0",
		Count:    count,
	}).Result()
	if err == redis.Nil {
		return nil, nil
	}
	return msgs, err
}

// StreamPendingCount returns the number of unacknowledged entries in a consumer group.
func (r *Redis) StreamPendingCount(ctx context.Context, stream, group string) (int64, error) {
	if err := r.ensureStreamGroup(ctx, stream, group); err != nil {
		return 0, err
	}
	p, err := r.Client.XPending(ctx, stream, group).Result()
	if err != nil {
		return 0, err
	}
	return p.Count, nil
}

// PublishJobCancel broadcasts a cancellation request for an in-flight job.
func (r *Redis) PublishJobCancel(ctx context.Context, jobID string) error {
	return r.Client.Publish(ctx, JobCancelChannel, jobID).Err()
}

// SubscribeJobCancel subscribes to in-flight job cancellation notifications.
func (r *Redis) SubscribeJobCancel(ctx context.Context) (*redis.PubSub, error) {
	sub := r.Client.Subscribe(ctx, JobCancelChannel)
	if _, err := sub.Receive(ctx); err != nil {
		return nil, err
	}
	return sub, nil
}

func (r *Redis) ensureStreamGroup(ctx context.Context, stream, group string) error {
	cmd := r.Client.XGroupCreateMkStream(ctx, stream, group, "0")
	if err := cmd.Err(); err != nil && !isBusyGroup(err) {
		return fmt.Errorf("create consumer group %s on %s: %w", group, stream, err)
	}
	return nil
}
