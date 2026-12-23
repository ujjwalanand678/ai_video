export type ModelTier = "free" | "paid";
export type ModelStatus = "ready" | "needs_key" | "needs_balance" | "needs_gpu";

export interface VideoModelOption {
  id: string;
  name: string;
  badge?: string;
  secondaryBadge?: string;
  status: ModelStatus;
  statusLabel: string;
  providerLabel: string;
  description: string;
  tier: ModelTier;
  supportsI2V: boolean;
  supportsAudio: boolean;
  /** True when the model works locally without external paid API credits. */
  readyOffline?: boolean;
}

export const FREE_VIDEO_MODELS: VideoModelOption[] = [
  {
    id: "local-ffmpeg/zoompan-v1",
    name: "NEXA Motion Lite",
    badge: "Free",
    secondaryBadge: "Ready",
    status: "ready",
    statusLabel: "Ready",
    providerLabel: "Local FFmpeg",
    description: "Instant local camera motion preview (works right now, $0, no audio).",
    tier: "free",
    supportsI2V: true,
    supportsAudio: false,
    readyOffline: true,
  },
  {
    id: "gemini/veo-flow",
    name: "Google Flow AI",
    badge: "Needs key",
    status: "needs_key",
    statusLabel: "Needs key",
    providerLabel: "Gemini Omni 1.2",
    description: "Official Gemini Omni 1.2 Flash video model with native audio. Manage GEMINI_API_KEY in Settings (NEXA credits auto-refund on failure).",
    tier: "free",
    supportsI2V: true,
    supportsAudio: true,
  },
  {
    id: "json2video/flux-movie",
    name: "JSON2Video AI",
    badge: "Needs key",
    status: "needs_key",
    statusLabel: "Needs key",
    providerLabel: "JSON2Video",
    description: "Renders an AI-generated scene (flux-schnell) into MP4 via JSON2Video v2. Paste your free JSON2Video API key in Settings (no audio/lip-sync).",
    tier: "free",
    supportsI2V: false,
    supportsAudio: false,
  },
  {
    id: "huggingface/flux-ffmpeg",
    name: "FLUX Motion",
    badge: "Needs token",
    status: "needs_key",
    statusLabel: "Needs token",
    providerLabel: "Hugging Face",
    description: "Generates a real AI image via FLUX.1-schnell + camera motion. Add HUGGINGFACE_TOKEN in backend/.env.",
    tier: "free",
    supportsI2V: false,
    supportsAudio: false,
  },
  {
    id: "pollinations/wan",
    name: "Wan 2.1",
    badge: "Needs balance",
    status: "needs_balance",
    statusLabel: "Needs balance",
    providerLabel: "Pollinations",
    description: "Pollinations requires a paid balance for video models ($0.50+ per clip; enter.pollinations.ai/top-up).",
    tier: "free",
    supportsI2V: true,
    supportsAudio: false,
  },
  {
    id: "fal-ai/ltx-video",
    name: "LTX-Video Fast",
    badge: "Needs balance",
    status: "needs_balance",
    statusLabel: "Needs balance",
    providerLabel: "fal.ai",
    description: "Your fal.ai account balance is exhausted. Top up at fal.ai/dashboard/billing to run this model.",
    tier: "free",
    supportsI2V: true,
    supportsAudio: false,
  },
  {
    id: "self-hosted/skyreels-v3",
    name: "SkyReels V3",
    badge: "Needs GPU",
    status: "needs_gpu",
    statusLabel: "Needs GPU",
    providerLabel: "Self-Hosted GPU",
    description: "Requires a running GPU inference server (16GB+ VRAM; not enabled on this machine).",
    tier: "free",
    supportsI2V: true,
    supportsAudio: false,
  },
];

export const ALL_VIDEO_MODELS: VideoModelOption[] = [...FREE_VIDEO_MODELS];

export const DEFAULT_FREE_MODEL_ID = FREE_VIDEO_MODELS[0].id;

const SELECTED_MODEL_KEY = "nexa_selected_model";

export function loadSelectedModelId(): string {
  if (typeof window === "undefined") return DEFAULT_FREE_MODEL_ID;
  try {
    const saved = localStorage.getItem(SELECTED_MODEL_KEY);
    if (saved && FREE_VIDEO_MODELS.some((m) => m.id === saved)) {
      return saved;
    }
  } catch {
    // ignore storage errors
  }
  return DEFAULT_FREE_MODEL_ID;
}

export function saveSelectedModelId(modelId: string): void {
  if (typeof window === "undefined") return;
  try {
    localStorage.setItem(SELECTED_MODEL_KEY, modelId);
  } catch {
    // ignore storage errors
  }
}

export function findModelById(modelId: string): VideoModelOption {
  return (
    ALL_VIDEO_MODELS.find((m) => m.id === modelId) ?? FREE_VIDEO_MODELS[0]
  );
}
