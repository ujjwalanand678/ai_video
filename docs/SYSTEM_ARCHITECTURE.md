# Technical System Architecture Document

**Project**: AI Video Generator Platform  
**Document**: System Architecture & Data Flow Specifications  
**Version**: 1.0.0  

---

## 1. High-Level Architecture Blueprint

The platform uses a microservices-based, event-driven architecture designed to decouple fast synchronous HTTP client requests from heavy asynchronous GPU rendering workflows.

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

## 2. Core Microservices Breakdown

### 2.1 API Gateway Service (Go / Gin)
* **Location**: `/backend/cmd/api/main.go`
* **Responsibilities**:
  * Ingests incoming HTTPS REST & WebSocket requests from Web and Android clients.
  * Validates request payloads and enforces rate limits via Redis token bucket.
  * Verifies RS256-signed JWT auth tokens and handles Google OAuth token exchanges.
  * Executes atomic PostgreSQL credit checks and deductions inside row-level transactions (`SELECT FOR UPDATE`).
  * Enqueues valid jobs into Redis `asynq` queue and immediately returns `HTTP 202 Accepted`.

### 2.2 Background Worker Cluster (Go)
* **Location**: `/backend/cmd/worker/main.go`
* **Responsibilities**:
  * Dequeues tasks from Redis queue based on subscription priority (Premium > Pro > Free).
  * Executes **Model Router Engine** (`/backend/internal/router`) to select target AI backend based on `modelConfig.json`.
  * Communicates asynchronously with external APIs (`fal.ai`, Kling, Vertex AI) or self-hosted GPU endpoints.
  * Monitors render progress, handles API retries, and executes credit refunds on failures.
  * Triggers post-processing FFmpeg commands and updates final database status.

### 2.3 Self-Hosted GPU Inference Host (Python / FastAPI)
* **Location**: `/inference-server/app/main.py`
* **Responsibilities**:
  * Hosts open-source diffusion models (`Wan 2.2`, `LongCat Video`, `SkyReels V3`) on containerized NVIDIA GPU instances.
  * Implements PyTorch + CUDA VRAM offloading, FP8 quantization, and dynamic batching.
  * Exposes high-speed REST endpoints (`/v1/wan/generate`, `/v1/skyreels/generate`) consumed exclusively by the Go worker daemon.

### 2.4 Video Post-Processing Module (FFmpeg)
* **Location**: Executed by Go worker processes (`/backend/internal/worker/postProcess.go`).
* **Responsibilities**:
  * Applies brand logo watermark overlays.
  * Smart crops aspect ratios (16:9 ➔ 9:16 portrait).
  * Transcodes raw video streams into web-optimized H.264 MP4 format with AAC audio.
  * Extracts 1-second poster thumbnails PNG.

### 2.5 Object Storage & Delivery Network (Cloudflare R2 + CDN)
* **Responsibilities**:
  * Stores user uploads, raw renders, and final post-processed videos in Cloudflare R2 buckets.
  * Provides zero-egress data transfer pricing.
  * Serves media globally via Cloudflare CDN edge caching using signed HMAC URLs expiring in 60 minutes.

---

## 3. End-to-End Execution Sequence

```mermaid
sequenceDiagram
    autonumber
    actor Client as Client (Web / Android)
    participant API as Go (Gin) API Gateway
    participant DB as PostgreSQL Database
    participant Queue as Redis Queue (asynq)
    participant Worker as Worker Process (Go)
    participant AI as GPU Host / fal.ai API
    participant FFmpeg as FFmpeg Processor
    participant S3 as Cloudflare R2 Storage

    Client->>API: POST /api/v1/video/generate (Prompt, Mode, Quality Tier)
    API->>API: Validate Token & Payload Structure
    API->>DB: Begin DB Tx: SELECT balance FROM user_credits FOR UPDATE
    alt Insufficient Credits
        DB-->>API: Balance < Cost
        API-->>Client: HTTP 402 Payment Required
    else Sufficient Credits
        DB->>DB: Deduct credits & Log Ledger Row
        API->>DB: Insert Job Record (Status: QUEUED)
        API->>Queue: Enqueue Job ID + Payload
        API-->>Client: HTTP 202 Accepted { job_id, status: "QUEUED" }
    end

    Queue->>Worker: Dequeue Job Payload
    Worker->>DB: Update Job (Status: PROCESSING, Progress: 10%)
    Worker->>AI: Dispatch Request to Target AI Provider
    Note over AI: GPU Rendering / API Processing (20s - 60s)
    AI-->>Worker: Return Raw Video Output File/URL
    
    Worker->>FFmpeg: Execute Post-Processing (Watermark, Crop, Transcode)
    FFmpeg-->>Worker: Processed MP4 & Poster PNG Files
    
    Worker->>S3: Upload MP4 & PNG to Cloudflare R2 Bucket
    S3-->>Worker: Return Public CDN Asset URLs
    
    Worker->>DB: Insert Video Record & Set Job Status -> COMPLETED
    Worker->>Queue: Publish WebSocket Event (JOB_COMPLETED)
    
    Client->>API: Polling Check / WS Received
    API->>DB: Fetch Video Metadata
    API-->>Client: Return HTTP 200 OK { video_url, poster_url }
```
