# API Specification

This document provides a detailed OpenAPI‑compatible description of all REST endpoints.

## Authentication
- `POST /api/v1/auth/register` – Register a new user.
- `POST /api/v1/auth/login` – Login and receive a JWT.
- `POST /api/v1/auth/google` – Google OAuth exchange.

## Credits & Users
- `GET /api/v1/user/profile` – Current user profile.
- `GET /api/v1/user/credits` – Credit balance and transaction history.

## Media Management
- `POST /api/v1/media/upload-url` – Generate a pre‑signed Cloudflare R2 upload URL. Returns `{ "url": "https://...", "key": "user/abc.mp4" }`. Clients upload directly to this URL.

## Video Generation & Webhooks
- `POST /api/v1/video/generate` – Submit prompt, model, parameters. Optional `webhook_url` field for callbacks.
- `GET /api/v1/jobs/:job_id` – Poll job status (`QUEUED`, `PROCESSING`, `COMPLETED`, `FAILED`).
- `GET /api/v1/jobs/ws` – Upgrade to WebSocket for real‑time job events (`job.started`, `job.progress`, `job.completed`).

## Admin / Management (JWT‑protected)
- `GET /api/v1/admin/metrics` – Prometheus metrics endpoint.
- `GET /api/v1/admin/queues` – Redis queue depth.

All request/response bodies are JSON. Errors follow the standard `{ "error": "message" }` format.
