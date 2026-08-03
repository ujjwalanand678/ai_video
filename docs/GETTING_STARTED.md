# Getting Started

## Prerequisites
- Docker Desktop (or Docker Engine)
- Node.js v18 or v20
- Go 1.22+
- Python 3.10+ (for the inference server)
- PostgreSQL 16 and Redis 7 (local or Docker services)
- FFmpeg 6.0+ on host PATH

## Quick‑Start with Docker Compose
```bash
# Clone repository
git clone https://github.com/your-org/ai-video-generator.git
cd ai-video-generator

# Copy example env files
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
cp inference-server/.env.example inference-server/.env

# Launch all services
docker-compose -f docker/docker-compose.yml up --build -d
```

The web studio will be reachable at `http://localhost:3000`, the API at `http://localhost:8080`, and the inference server docs at `http://localhost:8000/docs`.

## Manual Local Development
1. **Backend** – `cd backend && go run cmd/api/main.go` (or `go run cmd/worker/main.go`).
2. **Frontend** – `cd frontend && npm install && npm run dev`.
3. **Inference Server** – `cd inference-server && pip install -r requirements.txt && uvicorn app.main:app --reload`.

Refer to the repository `README.md` for detailed environment variable descriptions.
