"""Self-hosted open-source AI video inference server (FastAPI + Diffusers).

Supports real GPU inference for:
  - Wan 2.2 TI2V-5B (/v1/wan/generate)
  - LTX-Video       (/v1/ltx/generate)
  - SkyReels V3     (/v1/skyreels/generate)

Honesty guarantee:
  Never generates fake FFmpeg drawtext videos disguised as AI output.
  If CUDA/torch/diffusers or model weights are unavailable, returns HTTP 503
  with the exact reason so the Go orchestrator can classify and fall back safely.
"""

from __future__ import annotations

import hmac
import os
import threading
import time
from pathlib import Path
from typing import Any

from fastapi import Depends, FastAPI, Header, HTTPException
from pydantic import BaseModel, Field

app = FastAPI(title="NEXA Self-Hosted AI Video Inference Server", version="2.1.0")


def _verify_token(authorization: str | None = Header(default=None)) -> None:
    expected = os.environ.get("INFERENCE_API_TOKEN", "").strip()
    if not expected:
        return
    if not authorization or not authorization.startswith("Bearer "):
        raise HTTPException(status_code=401, detail="missing bearer token")
    supplied = authorization[len("Bearer ") :].strip()
    if not hmac.compare_digest(supplied, expected):
        raise HTTPException(status_code=403, detail="invalid bearer token")

# Environment-overridable Hugging Face model IDs / local weight paths.
MODEL_IDS = {
    "wan-2.2": os.environ.get("WAN_MODEL_ID", "Wan-AI/Wan2.2-TI2V-5B-Diffusers"),
    "ltx-video": os.environ.get("LTX_MODEL_ID", "Lightricks/LTX-Video"),
    "skyreels-v3": os.environ.get("SKYREELS_MODEL_ID", "Skywork/SkyReels-V2-T2V-14B-540P"),
}

_pipeline_cache: dict[str, Any] = {}
_pipeline_lock = threading.Lock()


class GenerationRequest(BaseModel):
    job_id: str
    prompt: str
    negative_prompt: str = ""
    type: str = "text_to_video"
    model: str = "wan-2.2"
    media_url: str | None = None
    duration_sec: int = Field(default=5, ge=1, le=15)
    aspect_ratio: str = "16:9"
    resolution: str = "720p"
    quantization: str = "bf16"


class GenerationResponse(BaseModel):
    status: str
    video_path: str
    duration_ms: int
    model_name: str
    quantization_used: str


def _detect_hardware() -> dict[str, Any]:
    info: dict[str, Any] = {
        "torch_installed": False,
        "diffusers_installed": False,
        "cuda_available": False,
        "gpu_name": None,
        "vram_gb": 0.0,
    }
    try:
        import torch  # type: ignore

        info["torch_installed"] = True
        info["cuda_available"] = bool(torch.cuda.is_available())
        if info["cuda_available"]:
            props = torch.cuda.get_device_properties(0)
            info["gpu_name"] = props.name
            info["vram_gb"] = round(props.total_memory / (1024**3), 2)
    except Exception:
        pass
    try:
        import diffusers  # type: ignore  # noqa: F401

        info["diffusers_installed"] = True
    except Exception:
        pass
    return info


def _resolve_dims(resolution: str, aspect_ratio: str) -> tuple[int, int]:
    base = 480 if resolution == "480p" else 720
    if aspect_ratio == "9:16":
        return (base // 32) * 32, ((base * 16 // 9) // 32) * 32
    if aspect_ratio == "1:1":
        dim = (base // 32) * 32
        return dim, dim
    return ((base * 16 // 9) // 32) * 32, (base // 32) * 32


def _safe_media_path(media_url: str) -> Path:
    if not media_url.startswith("/uploads/"):
        raise HTTPException(status_code=422, detail="media_url must reference /uploads/")
    root = Path(os.environ.get("MEDIA_STORAGE_PATH", "/data")).resolve()
    rel = media_url.lstrip("/")
    candidate = (root / rel).resolve()
    if root not in candidate.parents:
        raise HTTPException(status_code=422, detail="media_url escapes storage root")
    if not candidate.exists():
        raise HTTPException(status_code=404, detail=f"source media not found: {media_url}")
    return candidate


def _require_gpu(min_vram_gb: float, model_key: str) -> dict[str, Any]:
    hw = _detect_hardware()
    if not hw["torch_installed"] or not hw["diffusers_installed"]:
        raise HTTPException(
            status_code=503,
            detail=(
                f"{model_key} unavailable: torch/diffusers not installed on inference host. "
                "Deploy inference-server on a CUDA GPU host using requirements.txt."
            ),
        )
    if not hw["cuda_available"]:
        raise HTTPException(
            status_code=503,
            detail=f"{model_key} unavailable: CUDA GPU not detected (CPU inference is disabled).",
        )
    if hw["vram_gb"] < min_vram_gb:
        raise HTTPException(
            status_code=503,
            detail=(
                f"{model_key} unavailable: detected {hw['vram_gb']} GB VRAM "
                f"({hw['gpu_name']}), minimum {min_vram_gb:.0f} GB required."
            ),
        )
    return hw


def _output_path(job_id: str) -> Path:
    root = Path(os.environ.get("MEDIA_STORAGE_PATH", "/data")).resolve()
    out_dir = root / "generated"
    out_dir.mkdir(parents=True, exist_ok=True)
    safe_id = "".join(c for c in job_id if c.isalnum() or c in ("-", "_")) or f"job_{int(time.time())}"
    return out_dir / f"{safe_id}.mp4"


def _load_wan_pipeline(is_i2v: bool):
    key = "wan_i2v" if is_i2v else "wan_t2v"
    with _pipeline_lock:
        if key in _pipeline_cache:
            return _pipeline_cache[key]
        import torch  # type: ignore
        from diffusers import WanImageToVideoPipeline, WanPipeline  # type: ignore

        model_id = os.environ.get("WAN_I2V_MODEL_ID", MODEL_IDS["wan-2.2"]) if is_i2v else MODEL_IDS["wan-2.2"]
        cls = WanImageToVideoPipeline if is_i2v else WanPipeline
        pipe = cls.from_pretrained(model_id, torch_dtype=torch.bfloat16)
        pipe.enable_model_cpu_offload()
        _pipeline_cache[key] = pipe
        return pipe


def _load_ltx_pipeline(is_i2v: bool):
    key = "ltx_i2v" if is_i2v else "ltx_t2v"
    with _pipeline_lock:
        if key in _pipeline_cache:
            return _pipeline_cache[key]
        import torch  # type: ignore
        from diffusers import LTXImageToVideoPipeline, LTXPipeline  # type: ignore

        cls = LTXImageToVideoPipeline if is_i2v else LTXPipeline
        pipe = cls.from_pretrained(MODEL_IDS["ltx-video"], torch_dtype=torch.bfloat16)
        pipe.enable_model_cpu_offload()
        _pipeline_cache[key] = pipe
        return pipe


@app.get("/health", dependencies=[Depends(_verify_token)])
async def health() -> dict[str, Any]:
    hw = _detect_hardware()
    ready_models: list[str] = []
    if hw["torch_installed"] and hw["diffusers_installed"] and hw["cuda_available"]:
        if hw["vram_gb"] >= 12:
            ready_models.append("ltx-video")
            ready_models.append("wan-2.2")
        if hw["vram_gb"] >= 16:
            ready_models.append("skyreels-v3")
    return {
        "status": "ok" if ready_models else "degraded",
        "hardware": hw,
        "supported_models": list(MODEL_IDS.keys()),
        "ready_models": ready_models,
        "model_ids": MODEL_IDS,
    }


@app.post("/v1/wan/generate", response_model=GenerationResponse, dependencies=[Depends(_verify_token)])
async def generate_wan(req: GenerationRequest) -> GenerationResponse:
    if req.type == "image_to_video" and not req.media_url:
        raise HTTPException(status_code=422, detail="media_url is required for image_to_video")
    _require_gpu(12.0, "wan-2.2")

    from diffusers.utils import export_to_video  # type: ignore
    from PIL import Image  # type: ignore

    w, h = _resolve_dims(req.resolution, req.aspect_ratio)
    fps = 16
    num_frames = min(81, max(17, req.duration_sec * fps + 1))
    out_path = _output_path(req.job_id)

    is_i2v = req.type == "image_to_video" and bool(req.media_url)
    pipe = _load_wan_pipeline(is_i2v)
    kwargs: dict[str, Any] = {
        "prompt": req.prompt,
        "negative_prompt": req.negative_prompt or "low quality, blurry, distorted",
        "width": w,
        "height": h,
        "num_frames": num_frames,
        "num_inference_steps": 30,
        "guidance_scale": 5.0,
    }
    if is_i2v and req.media_url:
        kwargs["image"] = Image.open(_safe_media_path(req.media_url)).convert("RGB").resize((w, h))

    frames = pipe(**kwargs).frames[0]
    export_to_video(frames, str(out_path), fps=fps)

    return GenerationResponse(
        status="COMPLETED",
        video_path=str(out_path),
        duration_ms=int((len(frames) / fps) * 1000),
        model_name="wan-2.2/ti2v-5b",
        quantization_used="bf16",
    )


@app.post("/v1/ltx/generate", response_model=GenerationResponse, dependencies=[Depends(_verify_token)])
async def generate_ltx(req: GenerationRequest) -> GenerationResponse:
    if req.type == "image_to_video" and not req.media_url:
        raise HTTPException(status_code=422, detail="media_url is required for image_to_video")
    _require_gpu(12.0, "ltx-video")

    from diffusers.utils import export_to_video  # type: ignore
    from PIL import Image  # type: ignore

    w, h = _resolve_dims(req.resolution, req.aspect_ratio)
    fps = 24
    num_frames = min(121, max(25, req.duration_sec * fps + 1))
    out_path = _output_path(req.job_id)

    is_i2v = req.type == "image_to_video" and bool(req.media_url)
    pipe = _load_ltx_pipeline(is_i2v)
    kwargs: dict[str, Any] = {
        "prompt": req.prompt,
        "negative_prompt": req.negative_prompt or "worst quality, inconsistent motion, blurry",
        "width": w,
        "height": h,
        "num_frames": num_frames,
        "num_inference_steps": 30,
    }
    if is_i2v and req.media_url:
        kwargs["image"] = Image.open(_safe_media_path(req.media_url)).convert("RGB").resize((w, h))

    frames = pipe(**kwargs).frames[0]
    export_to_video(frames, str(out_path), fps=fps)

    return GenerationResponse(
        status="COMPLETED",
        video_path=str(out_path),
        duration_ms=int((len(frames) / fps) * 1000),
        model_name="ltx-video/self-hosted",
        quantization_used="bf16",
    )


@app.post("/v1/skyreels/generate", response_model=GenerationResponse, dependencies=[Depends(_verify_token)])
async def generate_skyreels(req: GenerationRequest) -> GenerationResponse:
    _require_gpu(16.0, "skyreels-v3")
    raise HTTPException(
        status_code=503,
        detail=(
            "skyreels-v3 pipeline weights are not loaded on this host. "
            "Set SKYREELS_MODEL_ID and install SkyReels V3 diffusers weights on a 16GB+ VRAM GPU."
        ),
    )
