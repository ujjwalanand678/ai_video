# 🎬 AI Video Generator Platform

> An end-to-end, multi-platform (Web Studio + Native Android App) AI Video Generation SaaS platform. Generate cinematic, commercial-grade videos from text prompts, uploaded images, or reference videos using state-of-the-art AI models, featuring an in-platform editing suite, dynamic model router, credit ledger system, and Stripe subscription billing.

---

## 📋 Table of Contents

- [1. Executive Overview](#1-executive-overview)
- [2. Core Features](#2-core-features)
- [3. Architecture Overview](#3-architecture-overview)
- [4. Tech Stack Matrix](#4-tech-stack-matrix)
- [5. Repository Structure](#5-repository-structure)
- [6. Supported AI Video Models](#6-supported-ai-video-models)
- [7. Dynamic Model Router (`modelConfig.json`)](#7-dynamic-model-router-modelconfigjson)
- [8. Prerequisites & System Requirements](#8-prerequisites--system-requirements)
- [9. Quickstart & Local Installation](#9-quickstart--local-installation)
- [10. Environment Variables Guide](#10-environment-variables-guide)
- [11. API Specification](#11-api-specification)
- [Documentation Index](docs/INDEX.md)
- [12. Video Processing Module (FFmpeg Commands)](#12-video-processing-module-ffmpeg-commands)
- [13. Database Schema & Credit Ledger](#13-database-schema--credit-ledger)
- [14. Production Deployment Guide](#14-production-deployment-guide)
- [15. License & Credits](#15-license--credits)

---

## 1. Executive Overview

The **AI Video Generator Platform** enables creators, marketers, filmmakers, and mobile users to turn prompts and visual assets into studio-quality video content. The platform solves the latency and GPU cost bottlenecks of generative video by employing a **Hybrid Model Routing Architecture**:
* **Standard / Free Tier**: Serviced by low-cost self-hosted open-source GPU models (`Wan 2.2`, `LongCat Video`, `SkyReels V3`).
* **Pro / Premium Tiers**: Serviced by premier commercial AI APIs (`Kling 3.0 Omni`, `Seedance 2.5`, `Google Veo 3.1`, `Runway Gen-4.5`) aggregated via `fal.ai` and direct SDKs.

*(Note: OpenAI Sora 2 API is terminating on September 24, 2026 and is excluded from production pipelines).*

---

## 2. Core Features

### 🎨 AI Video Generation Suite
* **Text-to-Video (T2V)**: Generate 5s–60s videos from descriptive prompts with customizable cinematic styles, lighting, and camera motions.
* **Image-to-Video (I2V)**: Animate still images with multi-frame interpolation and camera controls ("dolly in", "pan left").
* **Video-to-Video (V2V)**: Transform source video footage into new artistic styles, perform background swaps, or upscale resolutions.


### 📱 Multi-Client Ecosystem
* **Web Studio (Next.js 14)**: High-performance creation studio featuring prompt enhancement, style cards, timeline preview, and billing management.
* **Native Android App (Kotlin + Compose)**: 60fps native mobile app with MVVM clean architecture, Media3 (ExoPlayer) video streaming, and direct device downloads.

### ⚡ Real-Time Progress
* **Real-Time Polling & WebSockets**: Instant UI progress updates (`QUEUED` ➔ `PROCESSING` ➔ `COMPLETED`).

### ✂️ Programmatic Video Editing Suite
* **FFmpeg Compositing Engine**: Trim clips, crop aspect ratios (16:9 to 9:16), apply brand watermarks, mix background audio tracks, and extract poster thumbnails.

### 💳 Credit Ledger & Stripe Subscriptions
* **Atomic Credit Accounting**: PostgreSQL transaction locks check balance before generation and deduct credits.
* **Auto-Refund Safety Net**: Automatic refund executed if GPU rendering or API fails.
* **Stripe / Razorpay Integration**: Tiered subscriptions (Free / Pro / Premium) and top-up credit packages.

---

## 3. Architecture Overview

```
+---------------------------------------------------------------------------------------------------+
|                                        CLIENT LAYER                                               |
|  +-------------------------------------+             +-----------------------------------------+  |
|  |     Next.js Web Studio (React 18)   |             |   Android Native App (Kotlin / Compose) |  |
|  +-------------------------------------+             +-----------------------------------------+  |
+---------------------------------------------------------------------------------------------------+
                                   |                                     |
                                   +------------------+------------------+
                                                      | HTTP / WebSocket
                                                      v
+---------------------------------------------------------------------------------------------------+
|                                 API GATEWAY LAYER (Go / Gin)                                      |
|  +---------------------------------------------------------------------------------------------+  |
|  |  JWT Auth Middleware | Credit Ledger Engine | Rate Limiter | Request Validation | CORS Router|  |
|  +---------------------------------------------------------------------------------------------+  |
+---------------------------------------------------------------------------------------------------+
         |                                           |                                     |
         v                                           v                                     v
+------------------+                       +-------------------+                 +------------------+
| PostgreSQL DB    |                       | Redis Job Queue   |                 | Stripe / Razorpay|
| (Users, Credits, |                       | (asynq / BullMQ)  |                 | Payment Webhooks |
|  Jobs, Videos)   |                       +-------------------+                 +------------------+
                                                     |
                                                     v
+---------------------------------------------------------------------------------------------------+
|                                  BACKGROUND WORKER CLUSTER (Go)                                   |
|  +---------------------------------------------------------------------------------------------+  |
|  | Task Consumer | Dynamic Model Router | API Client Poller | Error Handler & Credit Refund Engine |  |
|  +---------------------------------------------------------------------------------------------+  |
+---------------------------------------------------------------------------------------------------+
            |                                        |                                  |
            v                                        v                                  v
+------------------------+        +-----------------------------------+        +--------------------+
| Self-Hosted GPU Host   |        | Unified API Aggregator (fal.ai)   |        | Direct Paid APIs   |
| Python FastAPI + CUDA  |        | (Kling, Seedance, MiniMax, Luma)  |        | (Google Veo 3.1,   |
| (Wan 2.2, SkyReels V3, |        +-----------------------------------+        |  Runway Gen-4.5)   |
|  LongCat-Video)        |                                                     +--------------------+
+------------------------+                                                               |
            |                                        |                                  |
            +----------------------------------------+----------------------------------+
                                                     |
                                                     v
+---------------------------------------------------------------------------------------------------+
|                             VIDEO POST-PROCESSING MODULE (FFmpeg)                                 |
|  +---------------------------------------------------------------------------------------------+  |
|  | Watermark Overlay | Aspect Ratio Crop | Resolution Upscale | AAC Audio Stitch | H.264 Transcode|  |
|  +---------------------------------------------------------------------------------------------+  |
+---------------------------------------------------------------------------------------------------+
                                                     |
                                                     v
+---------------------------------------------------------------------------------------------------+
|                                  STORAGE & DISTRIBUTION LAYER                                     |
|  +---------------------------------------+             +---------------------------------------+  |
|  |   Cloudflare R2 Storage (Zero Egress) |             |    Cloudflare CDN / CloudFront Edge    |  |
|  +---------------------------------------+             +---------------------------------------+  |
+---------------------------------------------------------------------------------------------------+
```

---

## 4. Tech Stack Matrix

| Domain | Technology / Framework | Purpose |
| :--- | :--- | :--- |
| **Web Studio** | Next.js 14 (App Router), React 18, TailwindCSS, Zustand | Customer landing pages, creation wizard, video timeline editor |
| **Android Client** | Kotlin, Jetpack Compose, Hilt, Retrofit2, Room, Media3 | Native mobile app with 60fps UI and hardware video playback |
| **API Gateway** | Go (Golang 1.22+), Gin Framework, JWT | High-concurrency REST endpoints, auth, credit validation |
| **Queue & Worker**| Redis 7.2, `asynq` (Go queue library) | Asynchronous task distribution and retry orchestration |
| **Database** | PostgreSQL 16 | ACID-compliant user store, credit ledger, jobs, and video metadata |
| **Inference Server**| Python 3.10, PyTorch 2.2, FastAPI, CUDA 12.2 | Self-hosted GPU host for open-source model execution |
| **Video Engine** | FFmpeg 6.1 (Native C-binary wrappers) | Transcoding, watermarking, smart cropping, thumbnail extraction |
| **Cloud Storage** | Cloudflare R2 | S3-compatible object store with **$0 egress fees** |
| **CDN & Edge** | Cloudflare Edge CDN | Global low-latency video streaming distribution |
| **Billing** | Stripe SDK / Razorpay Webhooks | Subscription management, invoices, and credit top-ups |
| **Infrastructure** | Docker, Kubernetes (AWS EKS), Karpenter | Containerization, auto-scaling backend pods and GPU nodes |

---

## 5. Repository Structure

```text
AI-Video-Generator/
├── android/                         # Native Android Application (Kotlin)
│   ├── app/
│   │   ├── src/main/java/com/aivideo/
│   │   │   ├── data/                # Retrofit API Services, Room DB, Repositories
│   │   │   ├── di/                  # Hilt Dependency Injection Modules
│   │   │   ├── ui/                  # Jetpack Compose Screens & ViewModels
│   │   │   └── util/                # Media3 Player Wrappers & Cache Utilities
│   │   └── build.gradle.kts
│   └── settings.gradle.kts
├── backend/                         # Go API Gateway & Background Workers
│   ├── cmd/
│   │   ├── api/main.go              # API Gateway Server Entrypoint
│   │   └── worker/main.go           # Background Worker Daemon Entrypoint
│   ├── internal/
│   │   ├── auth/                    # JWT Auth & OAuth2 Handlers
│   │   ├── config/                  # Environment & modelConfig.json Loader
│   │   ├── database/                # Postgres Connection & GORM Schema Models
│   │   ├── ledger/                  # Atomic Credit Ledger Engine
│   │   ├── queue/                   # Redis asynq Task Enqueue/Dequeue Wrappers
│   │   ├── router/                  # Dynamic AI Model Routing Logic
│   │   ├── services/                # Video, User, Job Service Business Logic
│   │   └── worker/clients/          # fal.ai, Kling, Vertex, Runway API Wrappers
│   ├── go.mod
│   └── go.sum
├── frontend/                        # Web Studio Application (Next.js 14)
│   ├── src/
│   │   ├── app/                     # App Router Pages (auth, studio, dashboard)
│   │   ├── components/              # UI Components (generator, editor, player)
│   │   ├── hooks/                   # Custom Hooks (usePolling, useCredits, useAuth)
│   │   └── store/                   # Zustand Global State Stores
│   ├── public/                      # Static Assets & Icons
│   └── package.json
├── inference-server/                # Python Self-Hosted GPU Service
│   ├── app/
│   │   ├── main.py                  # FastAPI App Entrypoint
│   │   ├── models/                  # Wan 2.2, SkyReels V3, LongCat Model Pipelines
│   │   └── utils/                   # GPU VRAM Manager & CUDA Offloading Hooks
│   ├── requirements.txt
│   └── .env.example
├── docker/                          # Containerization Configurations
│   ├── backend.Dockerfile
│   ├── frontend.Dockerfile
│   ├── inference.Dockerfile
│   └── docker-compose.yml
├── docs/                            # Documentation Specs & Diagrams
│   ├── api-specification.md
│   └── database-schema.sql
└── README.md                        # Project Overview (You are here)
```

---

## 6. Supported AI Video Models

| AI Model | Developer | Capabilities | Max Resolution | API Route | Hosting Model | Hardware Requirement | Cost / Sec |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **Kling 3.0 Omni** | Kuaishou | T2V, I2V, V2V, Native Audio, Multi-shot | Native 4K | Direct / fal.ai | Paid API | Cloud Hosted | ~$0.08–$0.12 |
| **MiniMax 2.3** | MiniMax | T2V, I2V, First-to-Last Frame | 1080p (24fps) | Direct / fal.ai | Paid API | Cloud Hosted | ~$0.19–$0.56/clip |
| **Seedance 2.5** | ByteDance | I2V (Rank #1 Arena), T2V | 4K | Direct / fal.ai | Paid API | Cloud Hosted | Medium |
| **Luma Ray 3.2** | Luma AI | T2V, I2V, V2V, 16-bit EXR Export | 1080p (HDR) | Direct / fal.ai | Paid API | Cloud Hosted | High (Credit-based) |
| **Google Veo 3.1**| Google | T2V, I2V, Native Audio-Visual 4K | Native 4K | Google Vertex AI | Paid API | Cloud Hosted | ~$0.40 |
| **Runway Gen-4.5**| Runway | T2V, I2V, V2V Style Transfer | 1080p | Direct REST | Paid API | Cloud Hosted | ~$0.12 |
| **Wan 2.2** | Wan-AI | T2V, I2V, Text-to-Image-to-Video | 1080p | Self-Hosted | Open Source | 24GB VRAM (FP8) | GPU Compute |
| **LongCat Video** | Meituan | T2V, I2V, Continuous Long Clips (60s) | 720p (30fps) | Self-Hosted | Open Source | 8GB-24GB VRAM | GPU Compute |
| **SkyReels V3** | Skywork AI | V2V, T2V, I2V, Multi-subject Audio | 1080p | Self-Hosted | Open Source | 16GB-32GB VRAM | GPU Compute |
| **OpenAI Sora 2** | OpenAI | *Legacy T2V / I2V* | N/A | **E-O-L** | **DEPRECATED** | Shutting down Sep 2026 | **DO NOT USE** |

---

## 7. Dynamic Model Router (`modelConfig.json`)

The backend worker determines which AI model to invoke based on user subscription level and requested task, configurable in `backend/config/modelConfig.json`:

```json
{
  "routing_rules": {
    "free_tier": {
      "text_to_video": { "provider": "self_hosted", "endpoint": "http://gpu-service:8000/v1/wan/generate" },
      "image_to_video": { "provider": "self_hosted", "endpoint": "http://gpu-service:8000/v1/longcat/generate" },
      "video_to_video": { "provider": "self_hosted", "endpoint": "http://gpu-service:8000/v1/skyreels/generate" }
    },
    "pro_tier": {
      "text_to_video": { "provider": "fal_ai", "model_id": "fal-ai/kling-video/v3/standard/text-to-video" },
      "image_to_video": { "provider": "fal_ai", "model_id": "fal-ai/seedance-2.5" },
      "video_to_video": { "provider": "fal_ai", "model_id": "fal-ai/kling-video/v3/omni/video-to-video" }
    },
    "premium_tier": {
      "text_to_video": { "provider": "google_vertex", "model_id": "veo-3.1-4k" },
      "image_to_video": { "provider": "fal_ai", "model_id": "fal-ai/kling-video/v3/pro/image-to-video" },
      "video_to_video": { "provider": "runway", "model_id": "gen-4.5" }
    }
  }
}
```

---

## 8. Prerequisites & System Requirements

* **Node.js**: `v18.x` or `v20.x`
* **Go (Golang)**: `v1.22+`
* **Python**: `v3.10+` (Required for GPU inference server)
* **PostgreSQL**: `v16+`
* **Redis**: `v7.0+`
* **FFmpeg**: `v6.0+` (Must be installed on system PATH)
* **Android Studio**: Ladybug / Jellyfish (For Android app development; JDK 17)
* **NVIDIA GPU** *(Optional for local self-hosting)*: NVIDIA GPU with 24GB+ VRAM (RTX 3090/4090 or A10G) and CUDA 12.2+ installed.

---

## 9. Quickstart & Local Installation

### 🚀 Option 1: Quickstart using Docker Compose (Recommended)

To run the complete stack (Postgres, Redis, Go Backend Gateway, Next.js Web Studio, and Python GPU Server mock) locally:

```bash
# 1. Clone the repository
git clone https://github.com/your-org/ai-video-generator.git
cd ai-video-generator

# 2. Setup Environment Variables
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
cp inference-server/.env.example inference-server/.env

# 3. Launch Containerized Services via Docker Compose
docker-compose -f docker/docker-compose.yml up --build -d

# 4. Access Local Services:
# - Web Studio: http://localhost:3000
# - Backend API: http://localhost:8080/health
# - GPU Service: http://localhost:8000/docs
```

---

### 🛠️ Option 2: Manual Local Development Setup

#### Step 1: Start Database Services
Ensure local PostgreSQL and Redis servers are running:
```bash
pg_ctl start
redis-server
```

#### Step 2: Initialize & Run Backend API (Go)
```bash
cd backend
go mod download
# Run Database Migrations
go run cmd/api/main.go migrate
# Start API Gateway Server
go run cmd/api/main.go
```

#### Step 3: Run Background Worker Daemon (Go)
In a new terminal:
```bash
cd backend
go run cmd/worker/main.go
```

#### Step 4: Run Web Studio (Next.js)
In a new terminal:
```bash
cd frontend
npm install
npm run dev
```

#### Step 5: Run Android Application (Kotlin)
Open the `android/` directory in **Android Studio**, sync Gradle dependencies, and launch the application on an Android Emulator (API 33+) or physical device.

---

## 10. Environment Variables Guide

### `backend/.env`
```env
PORT=8080
ENV=development
DATABASE_URL=postgres://postgres:password@localhost:5432/ai_video_db?sslmode=disable
REDIS_URL=redis://localhost:6379/0
JWT_SECRET=super_secret_jwt_key_change_in_production
GOOGLE_OAUTH_CLIENT_ID=your_google_client_id.apps.googleusercontent.com
GOOGLE_OAUTH_CLIENT_SECRET=your_google_client_secret

# AI Model Provider Keys
FAL_KEY=fal_api_key_here
KLING_API_KEY=kling_api_key_here
GCP_PROJECT_ID=your_gcp_project_id
RUNWAY_API_KEY=runway_api_key_here

# Cloud Storage (Cloudflare R2)
R2_ACCOUNT_ID=your_cloudflare_account_id
R2_ACCESS_KEY_ID=your_r2_access_key
R2_SECRET_ACCESS_KEY=your_r2_secret_key
R2_BUCKET_NAME=ai-video-generator-assets
CDN_PUBLIC_URL=https://cdn.yourdomain.com

# Stripe Payments
STRIPE_SECRET_KEY=sk_test_...
STRIPE_WEBHOOK_SECRET=whsec_...
```

### `frontend/.env`
```env
NEXT_PUBLIC_API_BASE_URL=http://localhost:8080/api/v1
NEXT_PUBLIC_WS_URL=ws://localhost:8080/ws
NEXT_PUBLIC_GOOGLE_CLIENT_ID=your_google_client_id.apps.googleusercontent.com
NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY=pk_test_...
```

---

## 11. API Specification

### Authentication Endpoints
* `POST /api/v1/auth/register` — Register new user account.
* `POST /api/v1/auth/login` — Login user & return JWT Token.
* `POST /api/v1/auth/google` — Exchange Google OAuth token for session JWT.

### User & Credit Endpoints
* `GET /api/v1/user/profile` — Fetch current user profile.
* `GET /api/v1/user/credits` — Retrieve credit balance & transaction ledger history.

### Video Generation Endpoints
* `POST /api/v1/video/generate` — Submit video generation request.
  ```json
  {
    "prompt": "A lion walking through a snowy forest at golden hour",
    "generation_mode": "text_to_video",
    "aspect_ratio": "16:9",
    "duration": 5,
    "quality_tier": "pro",
    "style": "cinematic"
  }
  ```
* `GET /api/v1/jobs/:job_id` — Poll generation status (`QUEUED`, `PROCESSING`, `COMPLETED`, `FAILED`).
* `GET /api/v1/videos` — List user generated video library (paginated).

---

## 12. Video Processing Module (FFmpeg Commands)

The platform executes native FFmpeg CLI commands in worker processes for video post-processing:

* **Brand Watermark Overlay**:
  ```bash
  ffmpeg -i raw_input.mp4 -i watermark.png -filter_complex "overlay=main_w-overlay_w-20:main_h-overlay_h-20" -c:v libx264 -crf 22 output.mp4
  ```
* **Aspect Ratio Crop (16:9 to 9:16)**:
  ```bash
  ffmpeg -i input_16_9.mp4 -vf "crop=ih*(9/16):ih" -c:v libx264 -crf 20 output_9_16.mp4
  ```
* **Extract Poster Thumbnail**:
  ```bash
  ffmpeg -ss 00:00:01 -i input.mp4 -vframes 1 poster.png
  ```

---

## 13. Database Schema & Credit Ledger

PostgreSQL handles core entities: `users`, `user_credits`, `subscriptions`, `jobs`, `videos`, and `credit_ledger`.

```sql
-- Core User Credits Ledger Table
CREATE TABLE credit_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount INT NOT NULL, -- Positive for purchase/refund, negative for video generation
    reason VARCHAR(255) NOT NULL,
    reference_id UUID, -- References job_id if generation
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_credit_ledger_user_id ON credit_ledger(user_id);
```

---

## 14. Production Deployment Guide

* **Frontend**: Deployed on **Vercel** with automatic GitHub deployment hooks.
* **Go Backend API & Workers**: Deployed on **AWS EKS (Kubernetes)** with HPA scaling.
* **GPU Node Auto-Scaling**: Managed by **Karpenter** on AWS EC2 `g5.4xlarge` instances, spinning up GPU nodes automatically when Redis queue length exceeds threshold.
* **Storage & CDN**: Cloudflare R2 bucket with custom domain CNAME for zero-egress CDN streaming.

---

## 15. License & Credits

* **License**: Open-Source under the [MIT License](LICENSE).
* **Credits**: Built using PyTorch, HuggingFace Diffusers, Kling AI, ByteDance Seedance, Google Veo, Wan-AI, Meituan LongCat, Skywork AI, Gin Framework, Next.js, and Jetpack Compose.

## Production & DevOps Checklist

- **Testing + CI/CD** (Critical path item)
- **Monitoring + Logging** (Visibility into production)
- **Security Hardening** (Token refresh, input validation, rate limiting)
- **Backup/DR Strategy** (Business continuity)

## 🟢 Additions & Enhancements Needed

- **Queue Heartbeat Watchdog**: Add an explicit job timeout monitor in Go to detect hung or dropped video generations and auto‑refund credits after a 5‑minute timeout.
- **WebSocket Scaling Engine**: Integrate Redis Pub/Sub so status events reach clients regardless of which API container holds the WebSocket connection.
- **Decoupled Processing Service**: Move FFmpeg video compositing, cropping, and watermarking out of core workers into an isolated, auto‑scaling media processing queue.

