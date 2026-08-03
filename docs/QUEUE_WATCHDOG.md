# Queue Heartbeat Watchdog

## Purpose
Detect hung or dropped video generation jobs and automatically refund credits after a configurable timeout (default 5 minutes).

## Design
- **Watcher Service** (Go): Periodically scans the Redis `video_jobs` queue for jobs in `PROCESSING` state.
- Each job stores a `started_at` timestamp in Redis hash `job:<id>`.
- If `now - started_at > timeout`, the watcher:
  1. Publishes a `job.timeout` event to `jobs_events`.
  2. Calls the credit‑ledger service to add a refund entry.
  3. Moves the job to a `failed_jobs` queue for audit.

## Configuration (environment variables)
```
WATCHDOG_TIMEOUT_SECONDS=300   # 5 minutes
WATCHDOG_INTERVAL_SECONDS=30   # Scan interval
```

## Deployment
Deploy as a side‑car in the same Kubernetes namespace as the API workers. Scale horizontally; each instance competes for a Redis lock (`SETNX watchdog-lock <id>`).
