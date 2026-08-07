# AI Video Generator Platform

**Status:** Phase 1 (Monorepo Foundation & Infrastructure) complete — Go service stubs compile, PostgreSQL 16 + Redis 7 provisioned via docker-compose, versioned database migrations in place. Application business logic starts in Phase 2.

This repository contains the full architectural specification, product requirements, engineering implementation plan, and the **Phase 1 infrastructure skeleton** for the **AI Video Generator Platform**. Implementation proceeds phase-by-phase per [`implementation_plan.md`](implementation_plan.md).

---

## Repository Structure

```text
├── implementation_plan.md            # Master Implementation Plan (single source of truth)
├── PROJECT_PLAN.md                   # Master Project Plan (timeline, risks, MVP)
├── README.md                         # This file
├── android/                          # Kotlin Compose app (scaffold — Phase 5.7)
├── backend/                          # Go API Gateway + workers (Phase 1 stubs)
│   ├── cmd/
│   │   ├── api/main.go               # API Gateway stub (Phase 2: Gin server)
│   │   └── worker/main.go            # Worker stub (Phase 3: queue consumer)
│   ├── migrations/                   # Versioned SQL migrations (golang-migrate)
│   │   ├── 0001_create_users.up.sql
│   │   ├── 0002_create_credits.up.sql
│   │   ├── 0003_create_jobs.up.sql
│   │   └── 0004_create_webhooks_and_proc.up.sql
│   ├── go.mod
│   └── .env.example
├── docker/                           # Dockerfiles + docker-compose.yml
│   ├── backend.Dockerfile
│   ├── worker.Dockerfile
│   └── docker-compose.yml            # PostgreSQL 16 + Redis 7 + Go stubs
├── frontend/                         # Next.js 14 web studio (env template only)
│   └── .env.example
├── inference-server/                 # Python FastAPI GPU host (scaffold — Phase 8)
│   └── .env.example
├── scripts/                          # Deploy & seed scripts (scaffold — Phase 7)
├── .github/                          # CI/CD workflows (scaffold — Phase 7)
├── docs/                             # Architectural specifications & design docs
│   ├── README.md                     # Docs landing page (embeds INDEX.md)
│   ├── INDEX.md                      # Master documentation table of contents
│   ├── API_SPECIFICATION.md          # REST & WebSocket API contract
│   ├── ARCHITECTURE.md               # System architecture
│   ├── CI_CD_PIPELINE.md             # CI/CD configuration
│   ├── DATABASE_DESIGN.md            # Database schema design
│   ├── DEPLOYMENT_AND_DEVOPS_GUIDE.md# Deployment & DevOps guide
│   ├── DEVELOPMENT_GUIDE.md          # Local development workflow
│   ├── GETTING_STARTED.md            # Prerequisites & quick start
│   ├── MEDIA_PROCESSING_SERVICE.md   # Decoupled FFmpeg processing (SPECIFIED)
│   ├── MODEL_INTEGRATION.md          # Model routing (modelConfig.json)
│   ├── PRD_Product_Requirements.md   # Product requirements
│   ├── PROJECT_OVERVIEW.md           # High-level overview
│   ├── QUEUE_WATCHDOG.md             # Watchdog timeout/refund (SPECIFIED)
│   ├── SYSTEM_ARCHITECTURE.md        # System architecture details
│   ├── VIDEO_PROCESSING_GUIDE.md     # Video processing guide
│   ├── WEBSOCKET_SCALING.md          # WebSocket scaling via Redis Pub/Sub (SPECIFIED)
│   └── (Planned docs: SECURITY.md, MONITORING_LOGGING.md, BACKUP_DR.md, etc.)
├── sorafm-main/                      # Next.js showcase template (Phase 5 migration source)
├── Hunyuan/                          # Vendored model repo (Phase 8 — self-hosted inference)
├── Wan/                              # Vendored model repo (Phase 8)
├── LongCat/                          # Vendored model repo (Phase 8)
├── SkyReels/                         # Vendored model repo (Phase 8)
└── Stable-Video-Diffusion/          # Vendored model repo (Phase 8)
```

> **Note:** As of Phase 1, all top-level directories above have been **created and committed**. Vendored model repos (`Hunyuan/`, `Wan/`, `LongCat/`, `SkyReels/`, `Stable-Video-Diffusion/`) are gitignored and the `sorafm-main` template remain **Phase 5/8 dependencies only** — MVP development (Weeks 1–7) uses fal.ai and does not require loading them locally.

### Monorepo Structure Decision (Phase 1)

- **Decision:** Fresh folders in a single repository — **no Git submodules** are used for `backend/`, `frontend/`, `android/`, or `inference-server/`.
- **Rationale:** MVP team shares one repo; submodules add clone friction and version-sync overhead that Phase 6/7 CI will not need until the Android/web apps diverge post-MVP.
- **Revision trigger:** Revisit submodules only if Android or frontend teams need independent release cadences post-launch.

### Redis Key Layout (Phase 1)

Canonical namespaces used by the Go services:

| Key | Type | Purpose |
|---|---|---|
| `video_jobs` | LIST | Generation jobs queue (Phase 3 consumer) |
| `media_jobs` | STREAM | FFmpeg post-processing jobs |
| `jobs_events` | CHANNEL | Pub/Sub real-time job events → WebSocket (Phase 4) |
| `job:<id>` | HASH | Job metadata (status, started_at) |
| `failed_jobs` | LIST | Dead-letter audit queue |
| `watchdog-lock` | STRING | Distributed lock (UUID + TTL) for Watchdog (Phase 4) |

---

## Tech Stack Overview

| Layer | Technology |
|---|---|
| Web Frontend | Next.js 14 (App Router) + TypeScript + Zustand + TailwindCSS |
| Android Client | Kotlin + Jetpack Compose + MVVM + Hilt + Retrofit + Room + Media3 |
| API Gateway | Go 1.22+ (Gin Gonic + gorilla/websocket) |
| Background Workers | Go daemon (queue + stream consumers) |
| Queue/Cache | Redis 7 (LIST, STREAM, Pub/Sub, distributed locks) |
| Database | PostgreSQL 16 |
| Storage & CDN | Cloudflare R2 ($0 egress) + Edge CDN |
| AI Aggregator | fal.ai + Vertex AI (Veo 3.1) + Runway |
| Inference (Phase 8) | Python 3.10 + PyTorch 2.2 + FastAPI + CUDA |

---

## Key API Contracts

- **WebSocket endpoint (standardized):** `GET /api/v1/jobs/ws`
  - Environment variable: `NEXT_PUBLIC_WS_URL=ws://localhost:8080/api/v1/jobs/ws`
  - All clients must use `/api/v1/jobs/ws` (never `/ws`).
- **Video library:** `GET /api/v1/videos?page=1&limit=20&sort=created_at` (paginated, JWT)
- **Full REST/WS contract:** see [`docs/API_SPECIFICATION.md`](docs/API_SPECIFICATION.md)

---

## Development

See [`docs/GETTING_STARTED.md`](docs/GETTING_STARTED.md) for prerequisites and quick start, and [`implementation_plan.md`](implementation_plan.md) for the phased execution plan.

### Phase 1 Quick Start (Infrastructure)

```bash
# 0. Bootstrap local env file (one-time)
#    Windows: copy backend\.env.example backend\.env
#    macOS/Linux: cp backend/.env.example backend/.env

# 1. Start PostgreSQL 16 + Redis 7 + Go service stubs
docker compose -f docker/docker-compose.yml up --build -d

# 2. Verify health
docker compose -f docker/docker-compose.yml ps

# 3. Apply versioned schema migrations (uses golang-migrate)
#    e.g. migrate -path backend/migrations -database "$DB_DSN" up
```

**Phase 0 Status:** Documentation remediation complete — all 8 audit findings from the architectural review are resolved (see `PROJECT_PLAN.md` §8 remediation tracker).

**Phase 1 Status:** ✅ Monorepo foundation & infrastructure setup complete — directories scaffolded, env templates authored, docker-compose (Postgres 16 + Redis 7 + Go stubs) provisioned, 4 versioned migrations (9 tables, 3 enums, `deduct_user_credits` proc) in place, Redis key layout standardized, vendored model repos gitignored. **Phase 2 (API Gateway — mock endpoints + auth + job ingestion) is next.**
