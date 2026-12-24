# NEXA Hybrid Multi-Provider AI Video Generation Platform

Last verified: 2026-12-24  
Billing safety mode: **`AI_BILLING_MODE=FREE_ONLY`** (default)

## Architecture Summary

- **Frontend:** Next.js 14.1 (App Router), React 18, TypeScript, Tailwind CSS (`http://localhost:3000`).
- **API Gateway:** Go 1.25 / Gin (`http://localhost:8888`), RS256 JWT authentication, Redis rate limiting, WebSocket hub (`jobs_events` Pub/Sub).
- **Workers:**
  - `ai-video-worker`: Consumes durable Redis Stream `video_jobs_stream` (`XREADGROUP`/`XACK` + `XAUTOCLAIM` stale recovery), runs `orchestrator.Engine`, listens to `job_cancel` Pub/Sub for mid-flight cancellation.
  - `ai-video-media-worker`: FFmpeg post-processing, audio preservation (`FFProbeHasAudio`), poster extraction.
  - `ai-video-watchdog`: Periodic stuck-job timeout with `FOR UPDATE` transactional refund safety.
- **Database:** PostgreSQL 16 (`localhost:5433`), migrations `0001`–`0010` applied.
- **Cache / Queue / PubSub:** Redis 7 (`localhost:6380`).
- **Remote GPU Runtime:** `inference-server/` (FastAPI + Diffusers + optional `INFERENCE_API_TOKEN` bearer auth).

## Double-Lock Billing Safety

1. **Lock 1 (`AI_BILLING_MODE=FREE_ONLY`):** Hard-blocks every `BillingPaidOnly` adapter (`gemini`, `fal_ai`, `pollinations`, `runway`, `luma`, `replicate`, `kling`, `pika`) — even if a caller sends `allow_paid_override=true` or stores an API key.
2. **Lock 2 (`AI_BILLING_MODE=ALLOW_PAID`):** Even if billing mode is changed later, paid models still require explicit per-request `allow_paid_override=true` and are **never** silently chosen as automatic fallbacks.

## Provider Matrix (16 Registered Adapters)

| ID | Provider | Billing Tier | Status in `FREE_ONLY` | Notes |
| --- | --- | --- | --- | --- |
| `local-ffmpeg/zoompan-v1` | Local FFmpeg | `free_local` | **Available** | `$0` local camera-motion/editing utility (no AI human motion or speech). |
| `json2video/flux-movie` | JSON2Video | `free_trial` | Available w/ key | Free signup trial credits (no card), T2V scene image → MP4. |
| `huggingface/flux-ffmpeg` | Hugging Face | `free_trial` | Needs token | `FLUX.1-schnell` + camera motion. |
| `wan-2.2/ti2v-5b` | Wan-AI (Self-Hosted) | `self_hosted` | Needs GPU | Apache 2.0; requires remote 12–24 GB VRAM GPU via `INFERENCE_BASE_URL`. |
| `ltx-video/self-hosted` | Lightricks (Self-Hosted) | `self_hosted` | Needs GPU | Fast DiT video model; requires remote GPU via `INFERENCE_BASE_URL`. |
| `self-hosted/skyreels-v3` | Skywork AI (Self-Hosted) | `self_hosted` | Needs GPU | Requires 16 GB+ VRAM GPU and SkyReels weights. |
| `gemini/veo-flow` | Google Gemini | `paid_only` | Paid access required | Free Tier returned HTTP 429 (`limit: 0`). |
| `fal-ai/kling-video/v3/standard` | fal.ai | `paid_only` | Paid access required | Live test returned HTTP 403 (exhausted balance). |
| `fal-ai/ltx-video` | fal.ai | `paid_only` | Paid access required | Paid balance required. |
| `pollinations/wan` | Pollinations | `paid_only` | Paid access required | Live test returned HTTP 402 (`$0.50+` paid balance only). |
| `runway/gen-4.5` | Runway | `paid_only` | Paid access required | Real REST client implemented (`official_providers.go`), gated. |
| `luma/ray` | Luma AI | `paid_only` | Paid access required | Real REST client implemented (`official_providers.go`), gated. |
| `replicate/video` | Replicate | `paid_only` | Paid access required | Real REST client implemented (`official_providers.go`), gated. |
| `kling/kling-3.0` | Kling AI Direct | `paid_only` | Paid access required | Structured disabled stub (web credits are web-only). |
| `pika/pika-api` | Pika | `paid_only` | Paid access required | Structured disabled stub (partner/paid API). |
| `openai/sora-2` | OpenAI | `retired` | Retired / Unavailable | Permanently shut down Sep 24, 2026 (`410 Gone`). Always rejected. |

## Key API Endpoints (All JWT-Protected Except Auth/Webhooks)

- `GET /api/v1/orchestrator/models` — Live capability registry & availability statuses.
- `GET /api/v1/orchestrator/status` — Real health, model counts, Postgres job totals, Redis stream length/pending.
- `GET /api/v1/generations/:generation_id/history` — Provider attempts & model switch audit log.
- `GET|PUT /api/v1/user/preferences` — Persisted auto-switch & default resolution/aspect/duration.
- `GET /api/v1/user/provider-usage` — Daily usage counts per provider/model.
- `GET|PUT|DELETE /api/v1/user/provider-keys/:provider` — AES-256-GCM encrypted BYOK keys (8 providers).
- `POST /api/v1/video/generate` — Accepts `resolution`, `negative_prompt`, `auto_switch`, `allow_paid_override`, `project_id`, `source_video_url`, and `X-Idempotency-Key`.
- `DELETE /api/v1/jobs/:job_id` — Atomic cancel (`QUEUED` or `PROCESSING`) + credit refund + `job_cancel` Pub/Sub signal.
- `GET|POST /api/v1/projects`, `GET|PATCH|DELETE /api/v1/projects/:id`.
- `POST /api/v1/projects/:id/segments`, `PUT /api/v1/projects/:id/segments/reorder`, `DELETE /api/v1/projects/:id/segments/:segment_id`.
- `POST /api/v1/projects/:id/merge` — Real FFmpeg multi-clip concatenation (handles mixed resolutions & silent/audio combos).
- `POST /api/v1/videos/:id/trim` — Real FFmpeg clip trimming.
- `POST /api/v1/videos/:id/extend` — Cross-model continuation (extract final frame → generate segment → FFmpeg concat → auto-append to project timeline).

## Verification Matrix

- **Go static analysis (`go vet`):** 0 warnings across `adapters`, `orchestrator`, `providers`, `services`, `media`, `handlers`, `queue`, `router`, and `cmd/...`.
- **Go unit tests:** `28/28` PASS (`adapters` 5/5 incl. `/health` bearer probe, `orchestrator` 6/6 incl. double-lock guard and `Execute()` fallback/no-retry state machine, `providers` 14/14 incl. Gemini/fal/JSON2Video/Runway/Luma/Replicate mocks, `services` 3/3) + `media` real FFmpeg tests (2/2 PASS).
- **Frontend production build (`next build`):** `10/10` pages compiled & prerendered cleanly (`/` through `/dashboard/settings`).
- **Live E2E & Security Isolation:**
  - `scripts/verify_hybrid.ps1`: `4/4` PASS.
  - Cross-user security isolation (User A vs User B): `12/12` PASS (jobs, projects, segments, trim, extend, merge, history, BYOK keys).
  - Redis Stream `video_jobs_stream` enqueue/consume/`XACK` (`pending=0`) + `XAUTOCLAIM` recovery.
  - Real FFmpeg `ExtractLastFrame`, `TrimClip`, `ConcatClips`, and cross-model `ExtendVideo` verified live.

## Remaining Limitations

- Local Windows host has an **RTX 2050 (4 GB VRAM)**, so self-hosted open-source diffusion models (`Wan 2.2`, `LTX-Video`, `SkyReels V3`) must run on a remote GPU host via `INFERENCE_BASE_URL` + `INFERENCE_API_TOKEN`.
- Cross-model continuation preserves prompt, aspect ratio, and final reference frame, not internal diffusion motion/character state.
- Commercial paid APIs remain disabled until `AI_BILLING_MODE=ALLOW_PAID` and valid billing credentials are explicitly configured.
