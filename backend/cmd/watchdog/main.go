// Command watchdog is the Phase 4 job-stuck guardian. A single replica holds
// the Redis HA lock; every cycle it scans for PROCESSING jobs older than the
// configured timeout, marks them FAILED, refunds the credits cost, pushes a
// dead-letter entry, and publishes a job.failed event.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ujjwalanand678/ai_video/backend/internal/config"
	"github.com/ujjwalanand678/ai_video/backend/internal/database"
	"github.com/ujjwalanand678/ai_video/backend/internal/queue"
)

const ownerID = "watchdog"

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := database.Connect(ctx, cfg.DBDSN)
	if err != nil {
		log.Fatalf("[watchdog] database: %v", err)
	}
	defer db.Close()

	rdb, err := queue.New(ctx, cfg.RedisURL)
	if err != nil {
		log.Fatalf("[watchdog] redis: %v", err)
	}
	defer rdb.Close()

	interval := time.Duration(cfg.WatchdogIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 30 * time.Second
	}

	log.Printf("[watchdog] starting (interval=%s timeout=%ds)", interval, cfg.WatchdogTimeoutSeconds)

	for {
		ok, err := rdb.AcquireWatchdogLock(ctx, ownerID, cfg.WatchdogLockTTLSeconds)
		if err != nil {
			log.Printf("[watchdog] lock: %v", err)
		} else if ok {
			runCycle(ctx, db, rdb, cfg)
			if err := rdb.RenewWatchdogLock(ctx, ownerID, cfg.WatchdogLockTTLSeconds); err != nil {
				log.Printf("[watchdog] renew lock: %v", err)
			}
		}

		select {
		case <-ctx.Done():
			_ = rdb.ReleaseWatchdogLock(ctx, ownerID)
			log.Println("[watchdog] shutting down")
			return
		case <-time.After(interval):
		}
	}
}

// runCycle marks stuck PROCESSING jobs FAILED and refunds their credits.
func runCycle(ctx context.Context, db *database.DB, rdb *queue.Redis, cfg *config.Config) {
	cutoff := time.Now().Add(-time.Duration(cfg.WatchdogTimeoutSeconds) * time.Second)

	type stuckJob struct {
		ID          string
		UserID      string
		CreditsCost int
	}
	var stuck []stuckJob

	begin := func(fn func(pgx.Tx) error) error {
		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
		if err := fn(tx); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	rows, err := db.Pool.Query(ctx, `
		SELECT id::text, user_id::text, credits_cost
		FROM jobs
		WHERE status = 'PROCESSING' AND updated_at < $1
		FOR UPDATE SKIP LOCKED`, cutoff)
	if err != nil {
		log.Printf("[watchdog] query: %v", err)
		return
	}
	for rows.Next() {
		var j stuckJob
		if err := rows.Scan(&j.ID, &j.UserID, &j.CreditsCost); err != nil {
			log.Printf("[watchdog] scan: %v", err)
			continue
		}
		stuck = append(stuck, j)
	}
	rows.Close()
	if rows.Err() != nil {
		log.Printf("[watchdog] rows: %v", rows.Err())
		return
	}

	for _, j := range stuck {
		refunded := false
		if err := begin(func(tx pgx.Tx) error {
			// Re-check status with a row lock inside the transaction to prevent double refunds.
			var currentStatus string
			if err := tx.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1 FOR UPDATE`, j.ID).Scan(&currentStatus); err != nil {
				return err
			}
			if currentStatus != "PROCESSING" {
				return nil
			}
			// Mark FAILED with a clear reason.
			if _, err := tx.Exec(ctx, `
				UPDATE jobs SET status = 'FAILED', progress = 0, error_message = 'TERMINATED_BY_WATCHDOG', updated_at = CURRENT_TIMESTAMP
				WHERE id = $1 AND status = 'PROCESSING'`, j.ID); err != nil {
				return err
			}
			// Refund credits.
			if _, err := tx.Exec(ctx, `
				UPDATE user_credits SET balance = balance + $1, updated_at = CURRENT_TIMESTAMP
				WHERE user_id = $2`, j.CreditsCost, j.UserID); err != nil {
				return err
			}
			// Audit the refund.
			if _, err := tx.Exec(ctx, `
				INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
				VALUES ($1, $2, 'REFUND_TIMEOUT', $3::uuid)`, j.UserID, j.CreditsCost, j.ID); err != nil {
				return err
			}
			refunded = true
			return nil
		}); err != nil {
			log.Printf("[watchdog] fail job %s: %v", j.ID, err)
			continue
		}
		if !refunded {
			continue
		}

		// Dead-letter the payload for auditing.
		payload, _ := json.Marshal(map[string]any{
			"job_id":   j.ID,
			"user_id":  j.UserID,
			"reason":   "TERMINATED_BY_WATCHDOG",
			"credited": j.CreditsCost,
		})
		_ = rdb.PushFailedJob(ctx, string(payload))

		// Notify any connected WebSocket subscribers.
		evPayload, _ := json.Marshal(map[string]any{
			"type":          "job.failed",
			"job_id":        j.ID,
			"progress":      0,
			"error_message": "Job timed out and was terminated by the watchdog",
		})
		_ = rdb.PublishJobEvent(ctx, string(evPayload))

		log.Printf("[watchdog] job %s stuck > %ds; marked FAILED, refunded %d credits",
			j.ID, cfg.WatchdogTimeoutSeconds, j.CreditsCost)
	}

	if len(stuck) == 0 {
		log.Println("[watchdog] no stuck jobs")
	}
}
