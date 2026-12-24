# NEXA Self-Hosted GPU Inference Server

Runs real open-source video diffusion models (`Wan 2.2 TI2V-5B`, `LTX-Video`, and `SkyReels V3`) via FastAPI + Hugging Face Diffusers.

> **Hardware requirement:** A local 4 GB VRAM GPU (e.g. RTX 2050) **cannot** run these models. Deploy this directory on a remote CUDA GPU (12–24 GB VRAM recommended, e.g., RunPod, Lambda Labs, Kaggle, or Google Colab).

## Quick Start (Remote GPU Host)

```bash
cd inference-server
export INFERENCE_API_TOKEN="$(openssl rand -hex 24)"
export MEDIA_STORAGE_PATH=/data
bash start_remote.sh
```

## Connect to NEXA Backend

Set both values in `backend/.env` and restart `api` + `worker`:

```env
INFERENCE_BASE_URL=https://YOUR_GPU_HOST
INFERENCE_API_TOKEN=YOUR_MATCHING_BEARER_TOKEN
```

When `INFERENCE_API_TOKEN` is set, every endpoint (`/health`, `/v1/wan/generate`, `/v1/ltx/generate`, `/v1/skyreels/generate`) enforces constant-time `Authorization: Bearer <token>` authentication.

NEXA automatically probes `GET ${INFERENCE_BASE_URL}/health` (cached for 15 seconds) and updates model availability on `/dashboard/models` (`Available`, `Temporarily unavailable`, or `Integration not configured`).

## Honesty Guarantee

If CUDA, `torch`/`diffusers`, or sufficient VRAM are missing, endpoints return HTTP `503 Service Unavailable` so the orchestrator safely falls back instead of producing fake output.
