# Master Implementation Plan: AI Video Generator Platform

**Status:** Unified Execution Plan (v2.4 - Synced with Master Project Plan, PRD, and Docs)
**Prepared by:** Senior Developer (20+ Years Experience)

This document serves as the single source of truth for the codebase implementation. It is organized into 9 staggered phases, establishing concrete timelines, dependencies, schemas, and specifications to go from documentation to a fully production-ready Web and Native Android SaaS platform.

---

## 1. Master Inventory & System Facts

### 1.1 Tech Stack
* **Web Frontend:** Next.js 14 (App Router) + TypeScript + Zustand + TailwindCSS
* **Android Client:** Kotlin + Jetpack Compose + MVVM + Hilt + Retrofit + Room + Media3
* **API Gateway:** Go 1.22+ (Gin Gonic + gorilla/websocket)
* **Background Workers:** Go daemon (consuming queue tasks and stream tasks)
* **Queue/Cache Layer:** Redis 7 (LIST, STREAM, Pub/Sub, String Distributed Locks)
* **Storage & CDN:** Cloudflare R2 ($0 egress object storage) + Cloudflare Edge CDN
* **Database:** PostgreSQL 16 (Relational schemas, transaction ledgers, audit logs)
* **Inference Server (Phase 8):** Python 3.10 + PyTorch 2.2 + FastAPI + CUDA (running Wan 2.2, LongCat, SkyReels V3)
* **AI Aggregator (MVP/Pro/Premium):** fal.ai + direct Vertex AI (Veo 3.1) and Runway REST API

### 1.2 Fixed File Paths & Configurations
* `/backend/cmd/api/main.go` — API Gateway Entry Point
* `/backend/cmd/worker/main.go` — Background Worker Entry Point
* `/backend/cmd/media-worker/main.go` — FFmpeg Decoupled Processing Daemon
* `/backend/cmd/watchdog/main.go` — Queue Heartbeat Watchdog Sidecar
* `/backend/internal/worker/postProcess.go` — Go wrapper executing FFmpeg commands
* `/backend/config/modelConfig.json` — Dynamic Router Configuration
* `/inference-server/app/main.py` — Python GPU Inference Host Entry Point
* `/docker/docker-compose.yml` — Local Development Services Configuration

### 1.3 Redis Queue & Data Topology
* `video_jobs` — Redis LIST queue (Priority: Premium > Pro > Free).
* `media_jobs` — Redis STREAM for isolated FFmpeg post-processing.
* `jobs_events` — Redis Pub/Sub channel for live Gateway WebSocket broadcasts.
* `failed_jobs` — Redis LIST for dead-letter queuing and manual audit.
* `job:<id>` — Redis HASH containing job metadata (status, started_at, progress).
* `watchdog-lock` — Redis STRING lock with TTL for active Watchdog HA coordination.

---

## 2. Database Schema (`schema.sql`)
The PostgreSQL schema handles auth, transaction ledgers, active subscriptions, processing history, and failed events.

```sql
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 1. Users Table
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255),
    google_id VARCHAR(255) UNIQUE,
    full_name VARCHAR(100),
    avatar_url TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_google_id ON users(google_id);

-- 2. User Credits Balance Table
CREATE TABLE user_credits (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    balance INT NOT NULL DEFAULT 50 CHECK (balance >= 0),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 3. Subscriptions Table
CREATE TYPE plan_tier_enum AS ENUM ('free', 'pro', 'premium');
CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    plan_tier plan_tier_enum NOT NULL DEFAULT 'free',
    stripe_customer_id VARCHAR(255),
    stripe_subscription_id VARCHAR(255) UNIQUE,
    status VARCHAR(50) NOT NULL DEFAULT 'active',
    current_period_start TIMESTAMP WITH TIME ZONE,
    current_period_end TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_subscriptions_user_id ON subscriptions(user_id);

-- 4. Credit Ledger Table (Audit Log)
CREATE TABLE credit_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount INT NOT NULL, -- Positive for top-ups/refunds, negative for video generation cost
    reason VARCHAR(255) NOT NULL, -- 'SIGNUP_BONUS', 'VIDEO_GEN_KLING', 'REFUND_TIMEOUT', 'STRIPE_TOPUP'
    reference_id UUID, -- Optional foreign key to job_id or payment_id
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_credit_ledger_user_id ON credit_ledger(user_id);

-- 5. Jobs Table (Async Processing Lifecycle Tracker)
CREATE TYPE job_type_enum AS ENUM ('text_to_video', 'image_to_video', 'video_to_video', 'video_edit');
CREATE TYPE job_status_enum AS ENUM ('QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED');
CREATE TABLE jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type job_type_enum NOT NULL,
    status job_status_enum NOT NULL DEFAULT 'QUEUED',
    progress INT NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 100),
    credits_cost INT NOT NULL,
    prompt TEXT,
    settings JSONB NOT NULL DEFAULT '{}'::jsonb, -- aspect_ratio, quality_tier, duration, provider, element_lock_id
    error_message TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_jobs_user_id ON jobs(user_id);
CREATE INDEX idx_jobs_status ON jobs(status);

-- 6. Videos Table (Generated Output Metadata)
CREATE TABLE videos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    video_url TEXT NOT NULL,
    poster_url TEXT NOT NULL,
    duration INT NOT NULL, -- in seconds
    aspect_ratio VARCHAR(20) NOT NULL DEFAULT '16:9',
    resolution VARCHAR(20) NOT NULL DEFAULT '1080p',
    provider_used VARCHAR(50) NOT NULL,
    watermarked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_videos_user_id ON videos(user_id);
CREATE INDEX idx_videos_created_at ON videos(created_at DESC);

-- 7. Failed Webhooks Table (Audit Trail)
CREATE TABLE failed_webhooks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    webhook_url TEXT NOT NULL,
    payload JSONB NOT NULL,
    last_error TEXT,
    retry_count INT DEFAULT 0,
    next_retry_at TIMESTAMP WITH TIME ZONE,
    failed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_failed_webhooks_job_id ON failed_webhooks(job_id);

-- 8. Password Resets Table (FR-1.3)
CREATE TABLE password_resets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash VARCHAR(255) NOT NULL UNIQUE,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    used BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_password_resets_token_hash ON password_resets(token_hash);

-- 9. Element Locks Table (FR-2.4)
CREATE TABLE element_locks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL,
    image_url TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_element_locks_user_id ON element_locks(user_id);
```

### Atomic Credit Transaction Stored Procedure
```sql
CREATE OR REPLACE FUNCTION deduct_user_credits(
    p_user_id UUID,
    p_cost INT,
    p_job_id UUID,
    p_reason VARCHAR
) RETURNS BOOLEAN AS $$
DECLARE
    v_balance INT;
BEGIN
    -- Select for update prevents race conditions on user's credit balance
    SELECT balance INTO v_balance FROM user_credits WHERE user_id = p_user_id FOR UPDATE;
    
    IF v_balance IS NULL OR v_balance < p_cost THEN
        RETURN FALSE;
    END IF;
    
    UPDATE user_credits SET balance = balance - p_cost, updated_at = CURRENT_TIMESTAMP WHERE user_id = p_user_id;
    
    INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
    VALUES (p_user_id, -p_cost, p_reason, p_job_id);
    
    RETURN TRUE;
END;
$$ LANGUAGE plpgsql;
```

---

## 3. Unified API Gateway Contract

| Method | Endpoint | Description | Authentication |
|---|---|---|---|
| POST | `/api/v1/auth/register` | Register user + grant 50 free signup credits | None |
| POST | `/api/v1/auth/login` | Email/Password login, returns JWT token | None |
| POST | `/api/v1/auth/google` | Google OAuth token exchange | None |
| POST | `/api/v1/auth/reset-password` | Initiates password reset flow | None |
| GET | `/api/v1/user/profile` | Returns profile metadata + active `tier_status` | JWT |
| GET | `/api/v1/user/credits` | Returns credit balance + ledger logs | JWT |
| GET | `/api/v1/user/invoices` | Fetches historical Stripe/Razorpay invoice metadata | JWT |
| POST | `/api/v1/credit-packages` | Initiates one-off credit package checkout session | JWT |
| POST | `/api/v1/media/upload-url` | Returns presigned R2 upload URL and key | JWT |
| POST | `/api/v1/media/element-lock` | Upload reference images to locks for generation | JWT |
| POST | `/api/v1/video/generate` | Submit generation payload | JWT |
| POST | `/api/v1/video/generate-webhook`| Receive async processing status webhooks | HMAC signed |
| GET | `/api/v1/jobs/:job_id` | Read job status (`QUEUED`/`PROCESSING`/`COMPLETED`/`FAILED`) | JWT |
| DELETE | `/api/v1/jobs/:job_id` | Cancel pending job and trigger refund | JWT |
| GET | `/api/v1/videos` | Returns paginated list of generated videos | JWT |
| GET | `/api/v1/jobs/ws` | WebSocket endpoint for job state notifications | JWT upgrade |
| GET | `/api/v1/admin/metrics` | Expose gateway system Prometheus metrics | JWT + Admin |
| GET | `/api/v1/admin/queues` | Returns current sizes of active Redis queues | JWT + Admin |

### 3.1 Webhook Contract
* **Payload Structure (`video.completed`):**
```json
{
  "type": "video.completed",
  "job_id": "123e4567-e89b-12d3-a456-426614174000",
  "video_url": "https://r2-cdn.example.com/videos/123e4567-e89b-12d3-a456-426614174000.mp4",
  "duration_ms": 5000,
  "created_at": "2026-08-04T16:00:00Z"
}
```
* **Security Validation:** Headers must contain `X-Webhook-Signature` which is the `HMAC-SHA256(webhook_secret, payload_body)` hash encoded as hexadecimal.
* **Retry Engine:** 3-tier exponential backoff (retry at 30s, 2m, and 10m) managed by the worker daemon. Exhausted retries are logged to `failed_webhooks` for auditing.

---

## 4. Model Routing Strategy (`modelConfig.json` Standardized)

To prevent runtime errors, the keys and routing levels are standardized across models:
```json
{
  "routing_rules": {
    "free_tier": {
      "text-to-video":   { "provider": "self-hosted", "model": "wan-2.2",     "quantization": "fp8", "min_vram_gb": 24, "endpoint": "http://gpu-service:8000/v1/wan/generate" },
      "image-to-video":  { "provider": "self-hosted", "model": "longcat",     "quantization": "int8", "min_vram_gb": 8, "endpoint": "http://gpu-service:8000/v1/longcat/generate" },
      "video-to-video":  { "provider": "self-hosted", "model": "skyreels-v3", "quantization": "fp8", "min_vram_gb": 16, "endpoint": "http://gpu-service:8000/v1/skyreels/generate" }
    },
    "pro_tier": {
      "text-to-video":   { "provider": "fal.ai", "model": "kling-3.0-standard", "fallback": "replicate" },
      "image-to-video":  { "provider": "fal.ai", "model": "seedance-2.5", "fallback": "runpod" },
      "video-to-video":  { "provider": "fal.ai", "model": "skyreels-v3", "fallback": "runpod" }
    },
    "premium_tier": {
      "text-to-video":   { "provider": "google-vertex", "model": "veo-3.1-4k" },
      "image-to-video":  { "provider": "fal.ai", "model": "kling-3.0-pro" },
      "video-to-video":  { "provider": "runway", "model": "gen-4.5" }
    }
  }
}
```

---

## 5. Phase-by-Phase Execution Checklist

### Phase 0: Documentation Remediation & Repository Hygiene
* **Goal:** Clean up specification differences and prepare the workspace for coding.
- [ ] Correct root `README.md` to flag the project status as "Specification skeleton" and note subdirectories.
- [ ] Align all internal documents to route WebSocket upgrades to `/api/v1/jobs/ws` and standardize `NEXT_PUBLIC_WS_URL`.
- [ ] Add `GET /api/v1/videos` paginated video specs to `docs/API_SPECIFICATION.md`.
- [ ] Fix root `README.md` layout tree: remove references to non-existent `database-schema.sql` and use proper file case links.
- [ ] Remove `Queue Watchdog`, `WebSocket Scaling Engine`, and `Media Processing Service` from the pending additions list since they are specified.
- [ ] Create `docs/README.md` which includes and embeds `docs/INDEX.md`.

### Phase 1: Monorepo Foundation & Infrastructure Setup
* **Goal:** Scaffold the monorepo workspace and provision the local development stack.
- [ ] Create directories: `android/`, `backend/`, `frontend/`, `inference-server/`, `docker/`, `scripts/`, `.github/`.
- [ ] Author environment variables: `backend/.env.example` (defining `DB_DSN`, `REDIS_URL`, `FAL_KEY`, `STRIPE_SECRET`, `RAZORPAY_SECRET`, `R2_ACCESS_KEY`, `R2_SECRET_KEY`, and base64-encoded `JWT_PRIVATE_KEY` / `JWT_PUBLIC_KEY`), `frontend/.env.example`, `inference-server/.env.example`.
- [ ] Write `docker/docker-compose.yml` to provision:
  * PostgreSQL 16
  * Redis 7
  * Go API Gateway stub
  * Go Worker stub
- [ ] Initialize PostgreSQL schemas using versioned migrations (`golang-migrate`).
- [ ] Establish standard Redis key spacing layout.

### Phase 2: Go Backend API Gateway & Job Pipeline
* **Goal:** Implement the HTTP endpoint infrastructure and job ingestion logic.
- [ ] Scaffold Gin server structure in `backend/cmd/api/main.go`.
- [ ] **API Mock Layer:** Implement mock responses for all endpoints listed in Section 3 to immediately unblock frontend developers.
- [ ] Implement user auth routes (`/register`, `/login`, `/google`, `/reset-password`) with JWT (RS256) signing.
- [ ] Write transactional balance checks utilizing `deduct_user_credits` stored procedure to lock balances before job queue injection.
- [ ] Build `/video/generate` endpoint: validate input parameter payloads, deduct credits, write to jobs table with state `QUEUED`, push payload to Redis `video_jobs` queue, return `202 Accepted`.
- [ ] Integrate Stripe & Razorpay webhook event handlers to upgrade subscriptions and credit tables.
- [ ] Add Redis Token Bucket rate limiter middleware to the Gateway.

### Phase 3: Background Workers & FFmpeg Decoupling
* **Goal:** Implement the worker processing tier and decouple heavy media rendering.
- [ ] Build Go background worker daemon in `backend/cmd/worker/main.go` subscribing to `video_jobs`.
- [ ] Implement `modelConfig.json` dynamic routing engine to inspect job parameters and fetch configuration.
- [ ] Write worker client wrappers:
  * `fal_ai.go`: unified provider wrapper calling Kling 3.0 or Seedance 2.5 with a built-in circuit breaker (auto-switching to fallback provider on 50x errors).
  * `vertex_ai.go`: routes Premium tasks directly to Google Vertex AI.
  * `runway.go`: integration wrapper for Runway Gen-4.5.
- [ ] Implement Decoupled Media Worker (`backend/cmd/media-worker/main.go`):
  * Consumes tasks from Redis Stream `media_jobs`.
  * Runs FFmpeg executions under Go `exec.CommandContext` with strict timeouts.
  * FFmpeg Operations: Apply transparent logo watermark, crop to 9:16 portrait centered coordinates, extract 1s poster image PNG, mix audio.
  * Upload result to Cloudflare R2 bucket.
  * Write webhook request payload, sign it via HMAC-SHA256, and call target webhook URL with exponential retry logic.

### Phase 4: WebSockets & Watchdog Reliability
* **Goal:** Real-time push synchronization and fail-safe automation.
- [ ] Build WebSocket Server (`GET /api/v1/jobs/ws`):
  * Upgrade request using `gorilla/websocket`.
  * Maintain local subscriber maps `map[job_id] -> set[conn_id]` on each gateway pod.
  * Subscribe gateway instances to Redis `jobs_events` Pub/Sub channel.
  * Broadcast notifications to connected clients matching specific active jobs (deduplicated by `message_id`).
  * Implement WebSocket keep-alive (ping/pong frame routing) to prevent middlebox timeout disconnects.
- [ ] Build Heartbeat Watchdog (`backend/cmd/watchdog/main.go`):
  * Periodically scan jobs table every 30s.
  * If a job status is stuck in `PROCESSING` for > 300s, trigger credit refund transaction, set status to `FAILED`, and publish event to `jobs_events`.
  * Implement active high-availability lock using Redis: `SET watchdog-lock <uuid> EX 60 NX`. Periodically renew holding lock using Lua scripts every 30s.

### Phase 5: Client Application Suite (Web & Android)
* **Goal:** Build the Next.js visual studio and Native Android client.
- [ ] **Web Studio (Next.js):**
  * Migrate code from `sorafm-main` template into the `frontend/` directory.
  * Connect views to the Gateway Mock endpoints.
  * Develop workspace workspace panel: prompt input box, style presets, aspect selection, and credit estimator.
  * Implement WebSocket live progress viewer.
  * Build paginated gallery viewer, invoice details, and billing settings.
- [ ] **Native Android App:**
  * Scaffold Kotlin MVVM layout using Hilt dependency injection.
  * Set up Retrofit client with a JWT authentication interceptor (handling token refresh on 401).
  * Build Compose layouts: Auth, Creation Panel, Video Library, and Video Player.
  * Integrate Android `Media3` (ExoPlayer) with cache strategy for streaming signed R2 URLs.
  * Build local Room DB cache.

### Phase 6: Quality Assurance & Testing
* **Goal:** Validate security, latency, consistency, and scalability of the platform.
- [ ] Write integration test cases covering transactional credit refunds on generation cancellations.
- [ ] Build mock provider API tests to validate worker circuit-breakers and backoff retries.
- [ ] Perform security audits on input strings and JWT expiration rules.
- [ ] Run load tests simulating 1,000+ active WS subscriptions and measure Media Worker pod HPA behavior (scaling 2 to 20 pods).

### Phase 7: Deployment & CI/CD Orchestration
* **Goal:** Build release pipelines and launch target staging/production environments.
- [ ] Write GitHub Actions CI/CD YAML configurations compiling code and building Docker images.
- [ ] Package multi-stage production Docker image (`docker/backend.Dockerfile`) containing FFmpeg binaries.
- [ ] Author Kubernetes (AWS EKS) deployment configurations:
  * API Gateway Deployment + Horizontal Pod Autoscaler.
  * Media Worker Deployment + HPA driven by Redis stream length metric.
  * Watchdog Deployment.
- [ ] Configure Cloudflare R2 bucket access permissions and CDN paths.
- [ ] Set up Prometheus exporter and Grafana dashboard alerts.

### Phase 8: Post-Launch Self-Hosted Inference
* **Goal:** Deploy open-source models internally to optimize operational margins.
- [ ] Scaffold Python FastAPI inference container in `/inference-server/app/main.py`.
- [ ] Load `Wan 2.2`, `LongCat`, and `SkyReels V3` models on dedicated GPU hosts (A10G).
- [ ] Apply FP8/int8 quantization strategies to run models under 24GB VRAM limits.
- [ ] Repoint free tier configurations in `modelConfig.json` to the self-hosted inference server.

---

## 6. Verification Plan

### Automated Tests
- Run backend unit tests: `go test -v ./backend/...`
- Run frontend checks: `npm run lint` and `npm run test` inside `./frontend`
- Run inference tests: `pytest ./inference-server/tests`

### Manual Verification
- Deploy local compose cluster and verify endpoints using Postman.
- Verify watermark composition coordinates and smart crop output using `ffprobe` and media player logs.
- Simulate worker timeouts and verify that credits are refunded to the ledger table.
- Verify WebSocket recovery by dropping gateway pod connections and validating frontend client reconnect behavior.
