#!/usr/bin/env bash
set -euo pipefail

# Turnkey launcher for NEXA remote GPU inference server (Wan 2.2 / LTX-Video).
# Run on a 12-24 GB+ VRAM CUDA host (RunPod, Lambda Labs, Kaggle, or Colab).

if ! command -v python3 >/dev/null 2>&1; then
  echo "python3 is required" >&2
  exit 1
fi

export MEDIA_STORAGE_PATH="${MEDIA_STORAGE_PATH:-/data}"
export INFERENCE_API_TOKEN="${INFERENCE_API_TOKEN:-}"
export PORT="${PORT:-8000}"

if [[ -z "${INFERENCE_API_TOKEN}" ]]; then
  echo "[warn] INFERENCE_API_TOKEN is empty. Set a strong secret before exposing publicly!" >&2
fi

mkdir -p "${MEDIA_STORAGE_PATH}/generated" "${MEDIA_STORAGE_PATH}/uploads"
python3 -m pip install -r requirements.txt
exec python3 -m uvicorn app.main:app --host 0.0.0.0 --port "${PORT}"
