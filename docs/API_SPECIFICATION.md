# API Specification

This document is the **single source of truth** for the REST and WebSocket API contract. All clients (Web Studio, Android app) and the Go API Gateway implementation must conform to this specification.

> **WebSocket Standardization:** All WebSocket upgrades use `GET /api/v1/jobs/ws` (never `/ws`). Clients must set `NEXT_PUBLIC_WS_URL=ws://localhost:8080/api/v1/jobs/ws`.

---

## Authentication

| Method | Endpoint | Description | Auth |
|---|---|---|---|
| POST | `/api/v1/auth/register` | Register a new user (grants 50 free signup credits) | None |
| POST | `/api/v1/auth/login` | Email/Password login, returns JWT token | None |
| POST | `/api/v1/auth/google` | Google OAuth token exchange | None |
| POST | `/api/v1/auth/reset-password` | Initiates password reset flow | None |

## Credits & Users

| Method | Endpoint | Description | Auth |
|---|---|---|---|
| GET | `/api/v1/user/profile` | Returns profile metadata + active `tier_status` | JWT |
| GET | `/api/v1/user/credits` | Returns credit balance + ledger logs | JWT |
| GET | `/api/v1/user/invoices` | Fetches historical Stripe/Razorpay invoice metadata | JWT |
| POST | `/api/v1/credit-packages` | Initiates one-off credit package checkout session | JWT |

## Media Management

| Method | Endpoint | Description | Auth |
|---|---|---|---|
| POST | `/api/v1/media/upload-url` | Returns pre-signed Cloudflare R2 upload URL and key. Clients upload directly to this URL. Returns `{ "url": "https://...", "key": "user/abc.mp4" }` | JWT |
| POST | `/api/v1/media/element-lock` | Upload reference images to element locks for generation | JWT |

## Video Generation & Jobs

| Method | Endpoint | Description | Auth |
|---|---|---|---|
| POST | `/api/v1/video/generate` | Submit generation payload (prompt, model, parameters, optional `webhook_url`). Returns `202 Accepted` | JWT |
| POST | `/api/v1/video/generate-webhook` | Receive async processing status webhooks | HMAC signed |
| GET | `/api/v1/jobs/:job_id` | Read job status (`QUEUED` / `PROCESSING` / `COMPLETED` / `FAILED` / `CANCELLED`) | JWT |
| DELETE | `/api/v1/jobs/:job_id` | Cancel pending job and trigger refund | JWT |
| GET | `/api/v1/videos` | Returns paginated list of generated videos (schema below) | JWT |
| GET | `/api/v1/jobs/ws` | Upgrade to WebSocket for real-time job events (`job.started`, `job.progress`, `job.completed`, `media.completed`, `job.timeout`, `job.cancelled`) — reconnects via `?job_id=` query param | JWT upgrade |

## Admin / Management (JWT + Admin role)

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/v1/admin/metrics` | Prometheus metrics endpoint |
| GET | `/api/v1/admin/queues` | Returns current sizes of active Redis queues (`video_jobs`, `media_jobs`, `failed_jobs`) |

---

## GET /api/v1/videos (Paginated Video Library)

Returns the authenticated user's generated video library, paginated.

### Request

```
GET /api/v1/videos?page=1&limit=20&sort=created_at
```

| Query Param | Type | Default | Description |
|---|---|---|---|
| `page` | int | `1` | Page number (1-based) |
| `limit` | int | `20` | Items per page (max 100) |
| `sort` | string | `created_at` | Sort field (`created_at`, `title`) — descending |

### Response — `200 OK`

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

---

## Webhook Contract (`video.completed`)

### Request — `POST /api/v1/video/generate`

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

### Webhook Delivery (sent by Media Worker on FFmpeg completion)

```json
{
  "type": "video.completed",
  "job_id": "123e4567-e89b-12d3-a456-426614174000",
  "video_url": "https://r2-cdn.example.com/videos/123e4567-e89b-12d3-a456-426614174000.mp4",
  "duration_ms": 5000,
  "created_at": "2026-08-04T16:00:00Z"
}
```

### Security Validation

Headers must contain `X-Webhook-Signature`, computed as `HMAC-SHA256(webhook_secret, payload_body)` hex-encoded. Users verify with the shared secret from their dashboard.

### Reliability Rules

- **Retry:** Exponential backoff with 3-tier retry at 30s, 2m, and 10m (respects `webhook_retry_count`). Exhausted retries are logged to the `failed_webhooks` table for auditing.
- **Timeout:** HTTP POST with 10s client timeout; non-2xx → retry.
- **Duplicate-safe:** Idempotency key = `job_id`; users should dedupe on `job_id`.
- **Trigger owner:** Media Worker fires webhooks after `media.completed` (video fully processed and R2-uploaded).

---

## Error Format

All errors follow the standard JSON shape:

```json
{ "error": "message" }
```

## Standardization Notes

- All WebSocket upgrades: `GET /api/v1/jobs/ws` (never `/ws`).
- Frontend env var: `NEXT_PUBLIC_WS_URL=ws://localhost:8080/api/v1/jobs/ws`.