# AI Video Generator Platform — Master Project Plan

**Status:** Planning / Documentation Phase  
**Version:** 1.1 (expert peer-reviewed)  
**Date:** August 4, 2026  
**Derived From:** `README.md` (Architectural Audit Report), `implementation_plan.md`, and all `docs/` specifications

> **v1.1 Review Log (expert PM assessment, Aug 4, 2026):**
> - G1 latency metric revised: `< 90s avg` → `< 180s avg (incl. queue wait)` for a 5-sec 720p clip
> - Timeline restructured into **staggered, dependency-safe phases** (backend API skeleton → frontend integration)
> - Phase 3.4 self-hosted inference **moved to Phase 8** (post-launch; MVP = fal.ai only)
> - WebSocket pub/sub subscription map and watchdog lock TTL/heartbeat logic specified
> - API contract expanded: webhook callback, invoices, credit packages, job cancellation, paginated video list
> - Team expanded to **5 roles** (added DevOps/SRE Engineer)
> - MVP fallback provider + circuit breaker prerequisite added
> - 3 new risks added (provider rate limits, DB migrations, App Store review)
> - **v1.2 Update:** Added missing endpoints for Password Reset (FR-1.3) and Element Locking (FR-2.4) to API contract.

---

## 1. Executive Summary

This master plan unifies the architectural audit report (`README.md`), the engineering execution plan (`implementation_plan.md`), and the existing `docs/` specifications into a single, actionable roadmap for building the **AI Video Generator Platform** — an enterprise-grade SaaS that generates cinematic videos from text, images, and reference videos.

### 1.1 Project Vision
A cross-platform creative studio (Web + Android) that enables content creators, marketers, and developers to produce commercial-grade AI video assets affordably.

### 1.2 Core Platform Differentiators
| Pillar | Description |
|---|---|
| **Hybrid AI Model Routing** | Free tier → self-hosted open-source models (Wan 2.2, LongCat, SkyReels V3); Pro/Premium → commercial APIs (Kling 3.0, Seedance 2.5, Veo 3.1) via fal.ai |
| **CPU/GPU Workload Isolation** | FFmpeg post-processing on a dedicated `media_jobs` Redis Stream consumed by auto-scaling (2–20 pods) media workers |
| **Stateless WebSocket Scaling** | API gateways proxy Redis Pub/Sub (`jobs_events`) to connected clients — no sticky sessions needed |
| **Automated Credit Recovery** | Watchdog sidecar scans for hung jobs (>5 min), auto-refunds credits, moves jobs to `failed_jobs` for audit |
| **Zero-Egress Media Pipeline** | Pre-signed Cloudflare R2 upload/download URLs bypass the API servers entirely |
| **Async Webhook Contract** | `webhook_url` + retry semantics on `POST /api/v1/video/generate`; signed `video.completed` callback from Media Worker |

### 1.3 Repository State Assessment (from README Audit)
- **CRITICAL:** Repository is currently a **specification/documentation skeleton** — no application source code exists.
- `backend/` contains only `.env.example` (11 lines, defines `STORAGE_DRIVER`).
- `sorafm-main/` is a Next.js 14 showcase template with dummy `gen-video` endpoints (random selection from static JSON).
- Open-source model repos are vendored locally: `Hunyuan/`, `Wan/`, `LongCat/`, `SkyReels/`, `Stable-Video-Diffusion/`.
- **8 audit discrepancies must be resolved** (see Section 8).

---

## 2. Goals & Success Criteria

| # | Goal | Success Metric |
|---|---|---|
| G1 | Functional T2V generation (5s, 720p/1080p) via MVP | User generates video from prompt in **< 180s avg (incl. queue wait)** for a 5-sec 720p clip |
| G2 | I2V animation of uploaded images | Image upload → animated video pipeline working |
| G3 | Credit-based billing with auto-refund safety net | Watchdog refunds hung jobs; no billing disputes |
| G4 | Cross-platform parity (Web + Android) | Same feature set on both clients at MVP |
| G5 | Scalable to 20 concurrent media workers | HPA scales 2→20 pods based on Redis stream depth |
| G6 | Zero egress costs for media | All media flows via Cloudflare R2 pre-signed URLs |

> **Metric note (v1.1):** G1 was revised from `< 90s avg` to `< 180s avg`. Kling/Seedance typically take 45–120s **per video** (before queue wait), so `< 90s` was not achievable for MVP. The `< 180s` figure covers provider generation time + queue wait + media post-processing.

---

## 3. Target Architecture

```mermaid
flowchart TD
    Client["Client Tier<br/>(Next.js Web / Android Kotlin)"]
    Gateway["Go API Gateway<br/>(JWT, Router, WS Proxy)"]
    Redis["Redis Layer<br/>(Queues, Streams, Pub/Sub, Locks)"]

    subgraph Compute["Compute & AI Workers"]
        AI_Worker["Go Video Workers<br/>(video_jobs queue)"]
        Media_Worker["Go Media Workers<br/>(media_jobs stream)"]
        Watchdog["Watchdog Sidecar<br/>(5-min timeout monitor)"]
    end

    subgraph Providers["AI Model Providers"]
        SelfHosted["Self-Hosted GPUs (Wan 2.2, LongCat, SkyReels V3)<br/>[Free Tier — Phase 8+]"]
        Commercial["Commercial APIs (Kling, Veo, Seedance)<br/>[Pro / Premium Tier — MVP via fal.ai]"]
    end

    Client <-->|REST & WebSockets| Gateway
    Gateway -->|Enqueue Jobs| Redis
    Redis -->|Consume| AI_Worker
    Redis -->|Consume (HPA 2-20)| Media_Worker
    Watchdog -->|Scan & SETNX Lock| Redis
    AI_Worker -->|Dynamic Route via modelConfig.json| Providers
    Media_Worker -->|FFmpeg Output| R2["Cloudflare R2 Storage"]
    Media_Worker -->|Webhook callback| Client
```

### 3.1 Component Responsibilities
| Layer | Technology | Responsibility |
|---|---|---|
| Web Frontend | Next.js 14 (App Router) + TypeScript + Zustand + TailwindCSS | Landing, prompt workspace, timeline editor, gallery, billing UI |
| Android Client | Kotlin + Jetpack Compose + MVVM + Hilt + Retrofit + Room + Media3 | Native parity with web; low-latency video playback |
| API Gateway | Go 1.22+ (Gin Gonic + gorilla/websocket) | Auth/JWT, rate limiting, credit checks, job enqueueing, WS proxy, Stripe webhooks, webhook callbacks |
| Queue/Cache | Redis 7 + go-redis/asynq | `video_jobs` list, `media_jobs` stream, `jobs_events` pub/sub, `SETNX` watchdog lock |
| Video Workers | Go daemon | Poll Redis, call model router, trigger AI generation, upload to R2, publish `job.*` events |
| Media Workers | Go + FFmpeg 6.0+ | Watermark, crop, transcode, thumbnail; auto-scales 2–20 pods; publishes `media.completed`; fires user webhooks |
| Inference Server | Python 3.10 + PyTorch 2.2 + FastAPI + Diffusers *(Phase 8)* | Self-hosted open-source model serving on GPU nodes (A10G / RTX 3090/4090) |
| Database | PostgreSQL 16 | Users, credits ledger, jobs, videos, subscriptions, transactions |
| Storage | Cloudflare R2 + CDN | $0 egress object storage and media delivery |
| Aggregator | fal.ai / Replicate | Unified billing for Kling, Luma, MiniMax, Seedance |
| Deployment | Docker + Kubernetes (EKS) + GitHub Actions | CI/CD, auto-scaling GPU/media workers, monitoring |

### 3.2 WebSocket Scaling Design (`jobs_events` Pub/Sub Map)

```mermaid
flowchart LR
    Pub["Publishers:<br/>AI Worker (job.started/progress/completed)<br/>Media Worker (media.completed)<br/>Watchdog (job.timeout)"]
    Redis["Redis Pub/Sub<br/>channel: jobs_events"]
    GW1["API Gateway #1<br/>(WS proxy)"]
    GW2["API Gateway #2<br/>(WS proxy)"]
    C1["Client A<br/>(subscribed job_id=123)"]
    C2["Client B<br/>(subscribed job_id=123)"]

    Pub -->|PUBLISH event| Redis
    Redis -->|SUBSCRIBE jobs_events| GW1
    Redis -->|SUBSCRIBE jobs_events| GW2
    GW1 -->|"local map: {123 → [conn-A]}"| C1
    GW2 -->|"local map: {123 → [conn-B]}"| C2
```

- **Library:** gorilla/websocket (Gin handler `GET /api/v1/jobs/ws`), JWT auth on upgrade.
- **Publishers:** AI Worker publishes `job.started` / `job.progress` / `job.completed`; Media Worker publishes `media.completed`; Watchdog publishes `job.timeout`.
- **Duplicate-message prevention:** Each gateway maintains a **local subscriber map** `map[job_id] → set[conn_id]`. On Redis message receipt, a gateway delivers **once per local connection** only. Clients additionally dedupe by `message_id` for at-most-once UI updates.
- **No sticky sessions:** any gateway can serve any client; subscriptions are re-established on reconnect (`?job_id=` query param).

### 3.3 Watchdog HA Lock (Race-Condition Safe)

| Concern | Spec |
|---|---|
| **Lock acquisition** | `SET watchdog-lock <uuid> EX 60 NX` — 60s TTL prevents infinite wait |
| **Heartbeat renewal** | Every 30s, Lua script: `if GET watchdog-lock == <uuid> then EXPIRE watchdog-lock 60 end` |
| **Liveness** | If holder dies, TTL expires in ≤60s → standby watchdog acquires lock |
| **Graceful release** | Lua compare-and-delete: `if GET watchdog-lock == <uuid> then DEL watchdog-lock end` |
| **Failover bound** | Max takeover delay = 60s (TTL) + scan interval (30s) → worst case ~90s of no watchdog |

---

## 4. Development Phases & Milestones

> **v1.1 Dependency rule:** Frontend (Phase 5) starts only after the Phase 2.0 API skeleton + mock endpoints exist (Week 3). No parallel phase may consume an API that does not yet exist.

### Phase 0: Documentation Remediation & Repo Hygiene (Week 1)
> Resolves all 8 audit findings from `README.md` before any code is written. **Do NOT start coding until this phase is complete.**

| # | Task | References |
|---|---|---|
| 0.1 | Clarify repository status in root `README.md` (specification repository vs. codebase; note submodules) | README §4 Priority 1 |
| 0.2 | Unify WebSocket path: set `NEXT_PUBLIC_WS_URL=ws://localhost:8080/api/v1/jobs/ws` in `frontend/.env.example` and README §10 | README Finding #8 |
| 0.3 | Add `GET /api/v1/videos` (paginated video library) spec to `docs/API_SPECIFICATION.md` — **include pagination schema from §5.1.2** | README Finding #7 |
| 0.4 | Fix root `README.md` §5 directory tree — exact uppercase names, remove hallucinated `database-schema.sql` | README Finding #5 |
| 0.5 | Fix case-sensitive links (`api-specification.md` → `API_SPECIFICATION.md`) | README Finding #6 |
| 0.6 | Update "Additions & Enhancements Needed" — mark Watchdog / WS Scaling / Media Service as already specified in `docs/` | README Finding #2 |
| 0.7 | Resolve 8 ghost references in `docs/INDEX.md` (add `(Planned)` tags or create placeholders for SECURITY, MONITORING_LOGGING, BACKUP_DR, etc.) | README Finding #4 |
| 0.8 | Create `docs/README.md` landing page embedding `INDEX.md` | README Finding #3 |
| 0.9 | Add webhook contract (§5.1.1) + pagination schema (§5.1.2) to `docs/API_SPECIFICATION.md` | v1.1 review |

- [ ] 0.11 Audit sorafm-main template location & migration plan
  - Locate sorafm-main in current repository (root? frontend/? separate folder?)
  - Document current file structure (pages, components, styles, dependencies)
  - Create FRONTEND_MIGRATION_GUIDE.md with step-by-step integration checklist
  - Decision: migrate as-is into frontend/ or refactor? Document choice before Phase 5.1

### Phase 1: Monorepo Foundation & Infrastructure Setup (Week 1)
- [ ] 1.1 Create target monorepo structure:
- [ ] 1.1.0 Monorepo structure decision:
  - Are backend/, frontend/, android/, inference-server/ Git submodules (external repos) or fresh folders?
  - If submodules: document external repo URLs, clone commands, and update `.gitmodules`
  - If fresh folders: create boilerplate structure (backend/.gitkeep, frontend/package.json, etc.)
  - Document decision in README section 1.3 (Repository State Assessment)
  ```
  AI-video-generator/
  ├── android/              # Kotlin Compose app
  ├── backend/              # Go API Gateway + workers
  ├── frontend/             # Next.js web (from sorafm-main migration)
  ├── inference-server/     # Python FastAPI GPU host (Phase 8 scaffolding only)
  ├── docs/                 # Specs (already present)
  ├── docker/               # Dockerfiles + docker-compose.yml
  ├── scripts/              # deploy.sh, seed scripts
  └── .github/              # CI/CD workflows
  ```
- [ ] 1.2 Populate environment templates: `backend/.env.example` (expand beyond `STORAGE_DRIVER` — DB, Redis, fal.ai keys, Stripe, JWT secret, R2), `frontend/.env.example`, `inference-server/.env.example`
- [ ] 1.3 Build unified `docker/docker-compose.yml` (Postgres 16, Redis 7, backend stub, worker stub, media-worker stub)
- [ ] 1.4 PostgreSQL schema migrations (users, user_credits, jobs, videos, subscriptions, transactions, usage_logs) — resolves the missing `database-schema.sql` reference; **include versioned migrations + staging replica dry-run (see Risk R10)**
- [ ] 1.5 Redis key layout standardization:
- [ ] 1.5.1 Vendored model repos cleanup:
  - If Hunyuan/, Wan/, LongCat/, SkyReels/, Stable-Video-Diffusion/ exist in monorepo: add to .gitignore
  - These are Phase 8.5 only (self-hosted inference); MVP does NOT need them (Weeks 1–7 use fal.ai)
  - Document in Phase 0 README: "MVP developers should skip cloning vendored models until Phase 8.5"
  - Queue: `video_jobs` (LIST)
  - Stream: `media_jobs` (STREAM)
  - Pub/Sub: `jobs_events` (CHANNEL)
  - Job hash: `job:<id>` (HASH — status, started_at)
  - Failed audit: `failed_jobs` (LIST)
  - Lock: `watchdog-lock` (STRING — UUID + TTL, per §3.3)

### Phase 2: Backend API Gateway & Job Pipeline (Weeks 2–5) — *Highest Priority, Dependency Root*
- [ ] **2.0 (Week 2) API skeleton + mock endpoints:** Define every route from `docs/API_SPECIFICATION.md`; return canned JSON (Postman mocks / MSW-style stubs). This unblocks the frontend (Phase 5) at Week 3.
- [ ] 2.1 Go Gin server skeleton (`backend/cmd/api/main.go`)
- [ ] 2.2 (Week 3) Auth: JWT middleware, `POST /api/v1/auth/register`, `/login`, `/google` (Google OAuth)
- [ ] 2.3 Credit check & deduction middleware — transactional DB locks (deduct before enqueue; auto-refund on failure)
- [ ] 2.4 Job lifecycle: `QUEUED → PROCESSING → COMPLETED / FAILED / CANCELLED`
- [ ] 2.5 (Week 3) REST endpoints per `docs/API_SPECIFICATION.md`:
  ```
  POST   /api/v1/auth/register
  POST   /api/v1/auth/login
  POST   /api/v1/auth/google
  POST   /api/v1/auth/reset-password      # ← NEW v1.2 Password reset (FR-1.3)
  GET    /api/v1/user/profile             # Must include tier_status (FR-1.3)
  GET    /api/v1/user/credits
  GET    /api/v1/user/invoices            # ← NEW v1.1 billing history
  POST   /api/v1/credit-packages          # ← NEW v1.1 one-off credit purchase
  POST   /api/v1/media/upload-url
  POST   /api/v1/media/element-lock       # ← NEW v1.2 Element Locking (FR-2.4)
  POST   /api/v1/video/generate           # + webhook_url + webhook_retry_count (see §5.1.1)
  POST   /api/v1/video/generate-webhook   # ← NEW v1.1 async callback receiver (Media Worker → user)
  GET    /api/v1/jobs/:job_id
  DELETE /api/v1/jobs/:job_id             # ← NEW v1.1 cancel job
  GET    /api/v1/videos                   # paginated; schema §5.1.2
  GET    /api/v1/admin/metrics
  GET    /api/v1/admin/queues
  ```
- [ ] 2.6 (Week 4) Stripe/Razorpay webhook integration + subscription tiers + credit packages + invoice generation
- [ ] 2.7 (Week 4) Rate limiting (Redis Token Bucket) — incl. per-provider backpressure hooks (see Risk R9)
- [ ] **(Week 5) Phase 2 complete + integration testing against mock/unified API contract**

### Phase 3: Background Workers & Inference (Weeks 6–7)
- [ ] 3.1 (Week 6) Go video worker (`backend/cmd/worker/main.go`) — consume `video_jobs`, parse prompt, consult `modelConfig.json`, call provider, monitor state; **publishes `job.*` events to `jobs_events`**
- [ ] 3.2 Dynamic model router (`backend/config/modelConfig.json`) — free/pro/premium routing rules + `quantization` + `min_vram_gb` (see §6)
- [ ] 3.3 API client wrappers (`backend/worker/clients/`):
  - `fal_ai.go` — unified aggregator for Kling/Seedance + **circuit breaker** (50x → fallback)
  - `kling.go` — HMAC auth, submit → poll → retrieve
  - `vertex_ai.go` — Veo 3.1 via Vertex AI OAuth
  - `runway.go` — Gen-4.5 Bearer token async tasks
- [ ] 3.4 (Week 7) FFmpeg media worker (`backend/cmd/media-worker/main.go`):
  - Consume `media_jobs` stream; `exec.CommandContext` with timeout
  - Operations: watermark, aspect crop (16:9→9:16), H.264 transcode, thumbnail, audio stitch
  - Upload to R2; publish `media.completed` / `media.failed`; **fire user webhook on completion (see §5.1.1)**
- ~~3.5 Self-hosted inference server~~ → **MOVED to Phase 8.5 (post-launch)** — MVP is fal.ai only; avoids GPU ops burden on 1 AI/ML engineer (v1.1)

### Phase 4: Real-Time Layer & Reliability (Week 8)
- [ ] 4.1 WebSocket scaling engine: `GET /api/v1/jobs/ws` upgrade with gorilla/websocket; subscribe to `jobs_events`; maintain **local subscriber map** `map[job_id] → set[conn_id]`; broadcast once per local connection; JWT auth on upgrade; reconnect via `?job_id=` (see §3.2)
- [ ] 4.2 Queue watchdog sidecar (`backend/cmd/watchdog/main.go`):
  - Scan `video_jobs` every 30s (`WATCHDOG_INTERVAL_SECONDS=30`)
  - Timeout 300s (`WATCHDOG_TIMEOUT_SECONDS=300`)
  - On timeout: publish `job.timeout` → refund credits → move to `failed_jobs`
  - **HA locking per §3.3:** `SET watchdog-lock <uuid> EX 60 NX` + Lua heartbeat renewal every 30s + compare-and-delete release; worst-case failover ≤90s
- [ ] 4.3 Prompt optimization service (LLM — Gemini 1.5 Flash) to expand prompts with cinematic descriptors

### Phase 5: Frontend Web & Android (Weeks 3–8)
> **v1.1:** Web (5.1–5.6) runs Weeks 3–5 **against Phase 2.0 mock backend**. Android MVP (5.7) runs Weeks 6–7 after REST contract is stable.

- [ ] 5.1 Migrate `sorafm-main` showcase template into `frontend/` — keep landing page & gallery, replace dummy `gen-video` endpoint with real API calls
- [ ] 5.2 Auth UI: Login/Signup, Google OAuth buttons, JWT token handling
- [ ] 5.3 Creation workspace: prompt editor, style select cards, aspect ratio switches (9:16 / 16:9), quality tier selector with credit price preview
- [ ] 5.4 Real-time status: WebSocket connection to `/api/v1/jobs/ws`; queue position + progress bar
- [ ] 5.5 Timeline editor: trim clips, overlay audio, transitions, filters (JavaScript-based for web)
- [ ] 5.6 Gallery & dashboard: paginated grid (`GET /api/v1/videos`), credit balance, invoice history, billing upgrade UI
- [ ] 5.7 (Weeks 6–7) Android app — **MVP parity with explicit sub-tasks:**
  - [ ] **5.7a** Hilt DI + Retrofit setup + JWT interceptor (auth token injection, 401 refresh flow)
  - [ ] **5.7b** MVVM ViewModel + state holders (UiState / coroutines / Flow)
  - [ ] **5.7c** Compose UI screens — login, generation wizard, gallery, playback
  - [ ] **5.7d** Media3 player integration + cache strategy (ExoPlayer, offline cache, pre-signed R2 URLs)
  - [ ] 5.7e Room database (local gallery cache + job history)

### Phase 6: Security, Testing & QA (Week 8)
- [ ] 6.1 Security hardening: JWT validation tests, RBAC, injection tests, rate-limit verification, GPU scheduling/VRAM monitoring
- [ ] 6.2 Backend integration tests (`go test ./...`) — endpoints, DB ops, job lifecycle incl. **cancel + refund paths**
- [ ] 6.3 API mock testing with Postman/Nock — simulate provider success/failure/rate-limit; **test webhook retry/backoff**
- [ ] 6.4 Frontend unit tests (Jest + React Testing Library); Android unit tests (JUnit + Compose UI tests)
- [ ] 6.5 Output quality benchmarking — validate bitrate, frame rate, resolution
- [ ] 6.6 Load testing — Redis queue scaling, concurrent generation, HPA behavior (2→20 pods), **provider rate-limit simulation**

### Phase 7: Deployment & CI/CD (Week 9)
- [ ] 7.1 GitHub Actions workflow per `docs/CI_CD_PIPELINE.md`: `go test ./...` → `npm ci && npm run lint` → `pytest` → Docker build → deploy script
- [ ] 7.2 Kubernetes manifests (EKS): API gateway deployment, media-worker Deployment + HPA (external metric `redis_stream_length`, avg 10, min 2 / max 20), watchdog sidecar, Karpenter GPU autoscaling
- [ ] 7.3 Cloudflare R2 bucket + CDN configuration; env: `STORAGE_DRIVER=r2`
- [ ] 7.4 SSL certs, Sentry/Datadog error tracking, Prometheus + Grafana dashboards, ELK log aggregation
- [ ] 7.5 Production launch checklist (Section 12 of `implementation_plan.md`): webhooks registered, live billing keys, GPU autoscaling verified, FFmpeg watermarking configured
- > **v1.1:** If DevOps/SRE role is not hired, **reduce Phase 7 scope to manual deployment** (single-node docker-compose + managed RDS/ElastiCache) — do not attempt production-grade EKS without dedicated infra ownership.

### Phase 8: Post-Launch Optimization (Week 10+)
- [ ] 8.1 CDN edge cache tuning and cache invalidation on completion
- [ ] 8.2 Pricing model adjustments based on real provider latency/cost data
- [ ] 8.3 V2V features (SkyReels V3 open-source; Kling/Runway paid), template-based rendering (Shotstack), developer API endpoints
- [ ] 8.4 Remaining `docs/` placeholders: SECURITY.md, MONITORING_LOGGING.md, BACKUP_DR.md, DEPLOYMENT_GUIDE.md, CONTRIBUTING.md, FAQ.md, GLOSSARY.md, PERFORMANCE_TUNING.md, LICENSE_CREDITS.md
- [ ] 8.5 **Self-hosted inference server (moved from old 3.4/v1.1):**
  - FastAPI + Diffusers + PyTorch 2.2
  - Model endpoints: `/v1/wan/generate`, `/v1/longcat/generate`, `/v1/skyreels/generate`
  - OpenCV pre-crop, MoviePy overlay preview
  - **Gate:** only after commercial pipeline is proven + DevOps/SRE capacity exists

---

## 5. API Contract Summary (Target State)

### 5.1 REST Endpoints
| Method | Path | Description | Auth |
|---|---|---|---|
| POST | `/api/v1/auth/register` | Register new user | — |
| POST | `/api/v1/auth/login` | Login, receive JWT | — |
| POST | `/api/v1/auth/google` | Google OAuth exchange | — |
| POST | `/api/v1/auth/reset-password` | **Password reset flow (FR-1.3, NEW v1.2)** | — |
| GET | `/api/v1/user/profile` | Current user profile (includes tier status) | JWT |
| GET | `/api/v1/user/credits` | Balance + transaction history | JWT |
| GET | `/api/v1/user/invoices` | **Billing history for premium (NEW v1.1)** | JWT |
| POST | `/api/v1/credit-packages` | **One-off credit purchase (NEW v1.1)** | JWT |
| POST | `/api/v1/media/upload-url` | Pre-signed R2 upload URL → `{"url","key"}` | JWT |
| POST | `/api/v1/media/element-lock` | **Register reference images for Element Locking (FR-2.4, NEW v1.2)** | JWT |
| POST | `/api/v1/video/generate` | Submit generation job (prompt, model, params, `webhook_url`, `webhook_retry_count`) | JWT |
| POST | `/api/v1/video/generate-webhook` | **Async webhook callback receiver (NEW v1.1)** | Signed (HMAC) |
| GET | `/api/v1/jobs/:job_id` | Poll job status | JWT |
| DELETE | `/api/v1/jobs/:job_id` | **Cancel job (NEW v1.1)** | JWT |
| GET | `/api/v1/videos` | **List user video library (paginated)** — *schema below* | JWT |
| GET | `/api/v1/admin/metrics` | Prometheus metrics | JWT+Admin |
| GET | `/api/v1/admin/queues` | Redis queue depth | JWT+Admin |

### 5.1.1 Webhook Contract (v1.1 addition)

**Request — `POST /api/v1/video/generate`:**
```json
{
  "prompt": "a cinematic drone shot over a neon city at night",
  "model": "kling-3.0-standard",
  "duration_sec": 5,
  "aspect_ratio": "16:9",
  "webhook_url": "https://your-domain.com/callback",
  "webhook_retry_count": 3
}
```

**Webhook delivery (sent by Media Worker on FFmpeg completion):**
```json
{
  "type": "video.completed",
  "job_id": "job_7f3a9c",
  "video_url": "https://r2-cdn.example.com/videos/job_7f3a9c.mp4",
  "duration_ms": 5000,
  "created_at": "2026-08-04T16:00:00Z"
}
```

**Reliability rules:**
- Signature: `X-Webhook-Signature: HMAC-SHA256(secret, body)` — user verifies with shared secret from dashboard.
- Retry: exponential backoff — `retry_count` attempts (default 3) at 30s / 2min / 10min; log to `failed_webhooks` table after exhaustion.
- Timeout: HTTP POST with 10s client timeout; non-2xx → retry.
- Duplicate-safe: idempotency key = `job_id`; users should dedupe on `job_id`.
- Trigger owner: **Media Worker** fires webhooks after `media.completed` (video is fully processed and R2-uploaded).

### 5.1.2 Pagination Schema (v1.1 addition)

**`GET /api/v1/videos?page=1&limit=20&sort=created_at`**
```json
{
  "data": [
    {
      "id": "vid_001",
      "title": "Neon city drone shot",
      "prompt": "a cinematic drone shot over a neon city at night",
      "created_at": "2026-08-04T16:00:00Z",
      "thumb_url": "https://r2-cdn.example.com/thumbs/vid_001.jpg"
    }
  ],
  "pagination": { "page": 1, "limit": 20, "total": 147 }
}
```

### 5.2 WebSocket Events
| Event | Payload | Publisher | Description |
|---|---|---|---|
| `job.started` | `{"type":"job.started","job_id":"..."}` | AI Worker | Job picked up by worker |
| `job.progress` | `{"type":"job.progress","job_id":"...","progress":45}` | AI Worker | Progress percentage |
| `job.completed` | `{"type":"job.completed","job_id":"...","result_url":"..."}` | AI Worker | Generation complete |
| `job.timeout` | `{"type":"job.timeout","job_id":"..."}` | Watchdog | Watchdog killed hung job |
| `media.completed` | `{"type":"media.completed","job_id":"...","video_url":"..."}` | Media Worker | FFmpeg post-processing done |
| `job.cancelled` | `{"type":"job.cancelled","job_id":"..."}` | API Gateway | User cancelled job |

> **⚠️ Path Standardization:** All docs must agree on `GET /api/v1/jobs/ws` (never `/ws`). Verify `NEXT_PUBLIC_WS_URL` in all env templates.

---

## 6. Model Routing Strategy (`modelConfig.json`)

```json
{
  "routing": {
    "free": {
      "text-to-video":   { "provider": "self-hosted", "model": "wan-2.2",     "quantization": "fp8", "min_vram_gb": 24 },
      "image-to-video":  { "provider": "self-hosted", "model": "longcat",     "quantization": "int8", "min_vram_gb": 8 },
      "video-to-video":  { "provider": "self-hosted", "model": "skyreels-v3", "quantization": "fp8", "min_vram_gb": 16 }
    },
    "pro": {
      "text-to-video":   { "provider": "fal.ai", "model": "kling-3.0-standard" },
      "image-to-video":  { "provider": "fal.ai", "model": "seedance-2.5" },
      "video-to-video":  { "provider": "fal.ai", "model": "skyreels-v3" }
    },
    "premium": {
      "text-to-video":   { "provider": "google-vertex", "model": "veo-3.1-4k" },
      "image-to-video":  { "provider": "fal.ai", "model": "kling-3.0-pro" },
      "video-to-video":  { "provider": "runway", "model": "gen-4.5" }
    }
  }
}
```

### Key Model Decisions
| Model | Use For | Tier | VRAM / Cost |
|---|---|---|---|
| **Wan 2.2** | T2V/I2V short clips, self-hosted | Free | **FP8** 24GB+ (not FP32 — would need 48GB+); GPU compute only |
| **LongCat** | Long-duration clips, self-hosted | Free | **Quantized (int8)** 8GB+ |
| **SkyReels V3** | Open-source V2V | Free | **FP8** 16GB+ |
| **Kling 3.0 Omni** | Balanced omni tasks | Pro/Premium | **~$0.10/sec via fal.ai (incl. ~25% fal.ai markup); base Kling ~$0.08/sec** |
| **Seedance 2.5** | Image animation (rank #1 I2V) | Pro | fal.ai |
| **Veo 3.1** | Native 4K + audio-visual | Premium | ~$0.40/sec |
| **Runway Gen-4.5** | Cinematic V2V stylization | Premium | ~$0.12/sec |
| **~~OpenAI Sora 2~~** | **DO NOT INTEGRATE** (closes Sep 24, 2026) | — | — |

> **v1.1 findings:** (a) All self-hosted models use **quantized (FP8/int8)** weights so they fit on 24GB-class GPUs — full FP32 would require 2× VRAM and is out of scope. (b) Documented Kling pricing assumes fal.ai markup — verify on the fal.ai billing console during Week 1.

---

## 7. Team, Resources & Timeline

### 7.1 Required Team (5 roles — v1.1 expanded)

> **v1.1 review:** A lone Backend Systems Engineer cannot simultaneously own Go code, Kubernetes manifests, CI/CD, GPU autoscaling, R2/CDN config, and Redis ops. **DevOps/SRE is now a required 5th role.** If it cannot be hired, Phase 7 must be reduced to manual deployment (see Phase 7 note).

1. **Full-Stack Web Developer** — Next.js/React frontend
2. **Native Android Developer** — Kotlin/Compose (+ Hilt, Retrofit, Room, Media3)
3. **Backend Systems Engineer** — Go/Redis/PostgreSQL
4. **AI/ML Engineer** — Python/FastAPI/PyTorch/GPU orchestration; primary owner of provider integrations (fal.ai, Vertex, Runway)
5. **DevOps/SRE Engineer** — Kubernetes/EKS, Karpenter GPU autoscaling, GitHub Actions CI/CD, Cloudflare R2/CDN, Redis persistence, monitoring/alerting

> **Bus-factor note (v1.1):** With a single AI/ML Engineer owning 3+ inference providers, a second DevOps/SRE (or cross-trained Backend engineer) is required to cover provider integrations. If that is not possible, self-hosted inference (Phase 8.5) must remain strictly post-launch.

### 7.2 Required Resources
| Resource | Purpose |
|---|---|
| Next.js/Go/Kotlin dev environments | Development |
| RunPod / AWS GPU instances (g5.4xlarge — NVIDIA A10G) | Self-hosted model inference *(Phase 8)* |
| Paid API accounts | Kling (fal.ai), Runway, Google Cloud Vertex AI |
| **fal.ai enterprise account + fallback (RunPod or Replicate)** | **MVP prerequisite (v1.1)** |
| Cloudflare account | R2 storage + CDN |
| PostgreSQL 16 + Redis 7 | Data + queue (Docker for dev) |

### 7.3 Timeline (10 weeks — v1.1 restructured)
```text
Week      │ 1 │ 2 │ 3 │ 4 │ 5 │ 6 │ 7 │ 8 │ 9 │ 10 │
Phase 0   │ █ │   │   │   │   │   │   │   │   │    │
Phase 1   │ █ │   │   │   │   │   │   │   │   │    │
Phase 2   │   │ █ │ █ │ █ │ █ │   │   │   │   │    │
Phase 5   │   │   │ █ │ █ │ █ │ █ │ █ │   │   │    │  (Web W3–5; Android 5.7 W6–7)
Phase 3   │   │   │   │   │   │ █ │ █ │   │   │    │
Phase 4   │   │   │   │   │   │   │   │ █ │   │    │
Phase 6   │   │   │   │   │   │   │   │ █ │   │    │
Phase 7   │   │   │   │   │   │   │   │   │ █ │    │
Phase 8   │   │   │   │   │   │   │   │   │   │ █  │
```

| Week | Focus |
|---|---|
| 1 | Phase 0 (Docs remediation) + Phase 1 (Setup) |
| 2 | Phase 2 — API skeleton + mock endpoints |
| 3 | Phase 2 — Auth + real endpoints; **Phase 5 web starts (mock backend)** |
| 4 | Phase 2 — Stripe/rate limiting; Phase 5 — UI build |
| 5 | Phase 2 complete; Phase 5 — integration testing |
| 6 | Phase 3 — real workers; **Phase 5.7 Android MVP starts** |
| 7 | Phase 3 — FFmpeg worker; Phase 5.7 — Android polish |
| 8 | Phase 4 (WS/Watchdog) + Phase 6 (Testing/QA) |
| 9 | Phase 7 — Deploy + CI/CD |
| 10 | Buffer + Phase 8 — post-launch optimization |

---

## 8. Audit Findings Remediation Tracker

| # | Finding | Severity | Resolution | Status |
|---|---|---|---|---|
| 1 | Missing codebase directories (`backend/`, `frontend/`, etc.) | CRITICAL | Implement Phases 1–8; note specification-only status in README | 🔲 |
| 2 | Outdated README "Additions & Enhancements" checklist | Medium | Mark Watchdog/WS/Media Service as specified in `docs/` | 🔲 |
| 3 | No `docs/README.md` landing page | Low | Create it (embed INDEX.md) | 🔲 |
| 4 | 9 ghost file references in INDEX.md | Medium | Add `(Planned)` tags or create placeholders | 🔲 |
| 5 | Hallucinated `database-schema.sql` + incomplete tree in README §5 | Medium | Fix tree; create real SQL migrations in Phase 1 | 🔲 |
| 6 | Case-sensitive link breakage (`api-specification.md`) | Medium | Fix to `API_SPECIFICATION.md` | 🔲 |
| 7 | `GET /api/v1/videos` missing from API_SPEC.md | High | Add paginated video library spec (§5.1.2) | 🔲 |
| 8 | WebSocket path contradiction (`/ws` vs `/api/v1/jobs/ws`) | High | Standardize on `/api/v1/jobs/ws` everywhere | 🔲 |

---

## 9. MVP Definition & Recommended First Iteration

Per `implementation_plan.md` §Final Output Requirements (item 10), the recommended MVP approach:

1. **Build the Go API Gateway + Jetpack Compose Android client first.**
2. **Start with a unified aggregator API (fal.ai)** routing to Kling 3.0 and Seedance 2.5 — validate the core workflow without GPU hosting complexity.
3. **Introduce self-hosted open-source models later** (Phase 8.5) as a cost-optimization measure once the commercial pipeline is proven.

### MVP Prerequisites (v1.1 addition)
- [ ] Establish **fal.ai enterprise account** — clarify billing model (direct vs pre-pay) and concurrent-job limits
- [ ] Configure **fallback provider** (RunPod self-hosted OR Replicate) in `modelConfig.json`
- [ ] Implement **circuit breaker** in `fal_ai.go`: if fal.ai returns 50x, try fallback provider before failing the job

### MVP Feature Set
- ✅ Email/Password + Google login (JWT)
- ✅ Text-to-Video (720p/1080p, 5s) via fal.ai
- ✅ Image-to-Video via fal.ai (Seedance 2.5)
- ✅ Credit system: 50 free signup credits + Stripe basic package + one-off credit packages
- ✅ Job queue + status polling + WebSocket events + cancellation (`DELETE /api/v1/jobs/:job_id`)
- ✅ Basic FFmpeg post-processing (aspect crop, watermark, thumbnail)
- ✅ Video library (`GET /api/v1/videos`) + download + invoice history
- ✅ Watchdog auto-refund on timeout (5 min)
- ✅ Async webhook delivery (`webhook_url` + retry, §5.1.1)

---

## 10. Risks & Mitigations

| # | Risk | Impact | Mitigation |
|---|---|---|---|
| R1 | Sora 2 API shutdown (Sep 24, 2026) | Deprecated integration | Exclude Sora 2 entirely; route to Veo 3.1 / Kling 3.0. **Timeline assumes the Sep 24 Sora 2 shutdown is non-impacting (correctly excluded from routing)** |
| R2 | GPU VRAM bottlenecks (14B models) | Inference failures | FP8/int8 quantization on 24GB GPUs (validated Week 2); dynamic batching; API fallback if queue grows |
| R3 | Provider outages/rate limits | Failed jobs | Async polling with retries; watchdog auto-refund; `failed_jobs` audit trail; circuit breaker + fallback provider |
| R4 | WebSocket scaling complexity | Dropped connections | Redis Pub/Sub proxy pattern; stateless gateways; local subscriber map dedupe; JWT on upgrade (§3.2) |
| R5 | API contract drift (docs vs code) | Integration breaks | Single source of truth: `docs/API_SPECIFICATION.md`; CI link validator; audit remediation Phase 0 |
| R6 | High cloud egress for video | Cost blowout | All media via Cloudflare R2 ($0 egress) + CDN |
| R7 | Webhook delivery failures | Lost async notifications | HMAC-signed payloads; retry with exponential backoff (3 attempts); `failed_webhooks` audit table (§5.1.1) |
| R8 | Watchdog race conditions (HA failover) | Duplicate refunds / stuck jobs | `SET watchdog-lock <uuid> EX 60 NX` + Lua heartbeat renewal + compare-and-delete release (§3.3) |
| R9 | **Provider API rate limits (e.g., fal.ai max 100 concurrent jobs)** | Queue backlog, 429s | Queue with backpressure; monitor `X-RateLimit-*` response headers; alert ops on threshold |
| R10 | **Database migration failures in production** | Downtime/data loss | Blue-green schema versioning; test all migrations on staging replica before prod apply |
| R11 | **Android App Store approval delays** | Missed cross-platform launch | Submit Android build Week 7; budget 2-week review cycle (~Week 10) |

---

## 11. Immediate Actions (v1.1 Review Actions)

> All 10 actions must be completed **before any application code is written** except Phase 0/1 docs & scaffolding.

| # | Action | Owner | Deadline |
|---|---|---|---|
| 1 | Execute Phase 0 (docs remediation) — fix all 8 audit findings | Tech Lead | This week |
| 2 | Finalize `docs/API_SPECIFICATION.md` with webhook schema + paginated video list (§5.1.1–§5.1.2) | Backend Lead | Week 1 |
| 3 | Create `backend/.env.example` with all Go service configs (DB, Redis, fal.ai keys, Stripe, JWT, R2) | Backend Lead | Week 1 |
| 4 | Establish fal.ai enterprise account + test Kling 3.0 rate limits & pricing markup | AI/ML Engineer | Week 1 |
| 5 | **Hire DevOps/SRE Engineer** (or reduce Phase 7 to manual deployment — decision required) | Tech Lead | ASAP |
| 6 | Revise timeline to stagger backend → frontend dependency chain (adopt §7.3) | PM | Week 1 |
| 7 | Add Android-specific tasks (Hilt, Retrofit, Media3, Compose) to Phase 5.7 (adopt 5.7a–5.7e) | Android Lead | Week 1 |
| 8 | Document watchdog heartbeat logic (TTL, lock renewal, HA failover — §3.3) | Backend Lead | Week 2 |
| 9 | Validate Wan 2.2 + LongCat run on 24GB GPU with FP8/quantized weights | AI/ML Engineer | Week 2 |
| 10 | Create `modelConfig.json` with concrete quantization + VRAM requirements (§6) | AI/ML Engineer | Week 2 |

---

## 12. Immediate Next Steps

1. ✅ **Review & approve this master plan (v1.1)**
2. 🔲 Execute **Phase 0** — documentation remediation (fixes all 8 audit findings; ~1 day)
3. 🔲 Execute **Immediate Actions #1–#5** (Table in §11) before Phase 2 coding
4. 🔲 Finalize `docs/API_SPECIFICATION.md` with `GET /api/v1/videos` + unified WS path + webhook contract (§5.1.1)
5. 🔲 Scaffold monorepo (Phase 1) — `backend/`, `frontend/`, `inference-server/`, `docker/`, `scripts/`, `.github/`
6. 🔲 Stand up `docker-compose.yml` (Postgres 16 + Redis 7 + Go backend stub)
7. 🔲 Begin Phase 2 — Go API Gateway skeleton + **mock endpoints first (2.0)**; Phase 5 web starts Week 3 against mocks