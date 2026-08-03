# Development Guide

## Repository Layout
```
AI-Video-Generator/
├── android/                # Native Android app (Kotlin)
├── backend/                # Go API Gateway & Workers
├── docs/                   # Documentation (this folder)
├── frontend/               # Next.js Web Studio
├── inference-server/       # Python GPU inference service
├── docker/                 # Dockerfiles & compose
└── README.md               # Project overview
```

## Backend Development
- Run `go run cmd/api/main.go` for the API server.
- Run `go run cmd/worker/main.go` for background workers.
- Use `air` or `realize` for hot‑reload during development.
- Lint with `golangci-lint run`.

## Frontend Development
- `npm install` then `npm run dev`.
- Use React Fast Refresh for instant UI updates.
- Run `npm run lint` (ESLint) and `npm run format` (Prettier).

## Inference Server Development
- Install deps: `pip install -r requirements.txt`.
- Run with `uvicorn app.main:app --reload`.
- Use `pytest` for unit tests.

## Common Debugging Tips
- Check Redis queue with `redis-cli LLEN video_jobs`.
- View Go logs via `docker logs <container>`.
- Inspect PostgreSQL tables with `psql`.
- Use `ffprobe` to verify generated video files.
