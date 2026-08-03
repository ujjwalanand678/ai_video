# WEBSOCKET SCALING

## Overview
Clients receive real‑time job status updates via a **WebSocket** connection. The Go API Gateway acts as a thin proxy that forwards messages from a **Redis Pub/Sub** channel to the connected client.

## Endpoints
- `GET /api/v1/jobs/ws` – Upgrade to WebSocket. After connection, the server sends JSON events:
  - `{"type":"job.started","job_id":"..."}`
  - `{"type":"job.progress","job_id":"...","progress":45}`
  - `{"type":"job.completed","job_id":"...","result_url":"..."}`

## Scaling Strategy
1. Each API instance subscribes to the `jobs_events` Redis channel.
2. When a worker publishes an event (`PUBLISH jobs_events <payload>`), all connected gateways broadcast it.
3. Horizontal scaling of the API tier works automatically – no sticky sessions required.

## Implementation Notes
- Use the Go `gorilla/websocket` library.
- Keep the WebSocket handler lightweight; do **not** perform heavy DB queries inside it.
- Enforce authentication via JWT on connection upgrade.
