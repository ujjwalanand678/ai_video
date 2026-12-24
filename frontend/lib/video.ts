import { ApiError, apiFetch, resolveApiUrl } from "./api";

export interface VideoJob {
  job_id: string;
  generation_id?: string;
  type: string;
  status: string;
  progress: number;
  credits_cost: number;
  prompt?: string;
  error_message?: string;
  provider_id?: string;
  model_id?: string;
  retry_count?: number;
  actual_cost_usd?: number;
  created_at?: string;
  updated_at?: string;
}

export interface GenerateVideoResponse {
  job_id: string;
  status: string;
  credits_cost: number;
}

export interface VideoItem {
  id: string;
  job_id?: string;
  title?: string;
  video_url?: string;
  poster_url?: string;
  thumb_url?: string;
  duration?: number;
  aspect_ratio?: string;
  provider_used?: string;
  prompt: string;
  created_at: string;
}

export interface VideoListResponse {
  data: VideoItem[];
  pagination: {
    page: string | number;
    limit: string | number;
    total: number;
  };
}

export interface GenerateRequest {
  prompt: string;
  negative_prompt?: string;
  type?: string;
  model?: string;
  duration_sec?: number;
  aspect_ratio?: string;
  resolution?: string;
  auto_switch?: boolean;
  project_id?: string;
  media_url?: string;
  source_video_url?: string;
  webhook_url?: string;
  settings?: Record<string, unknown>;
}

interface UploadURLResponse {
  url: string;
  key: string;
}

export async function uploadMedia(token: string, file: File): Promise<string> {
  const upload = await apiFetch<UploadURLResponse>("/media/upload-url", {
    method: "POST",
    body: JSON.stringify({ file_name: file.name, content_type: file.type }),
  }, token);

  const isLocalUpload = upload.url.startsWith("/");
  const targetUrl = resolveApiUrl(upload.url);
  let response: Response;
  try {
    response = await fetch(targetUrl, {
      method: "PUT",
      headers: {
        "Content-Type": file.type || "application/octet-stream",
        ...(isLocalUpload ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: file,
    });
  } catch {
    throw new ApiError(
      isLocalUpload
        ? "Could not reach the upload endpoint on the API server."
        : "Storage upload URL is unreachable. Configure real JWT/storage keys on the backend.",
      0
    );
  }
  if (!response.ok) {
    const errBody = await response.json().catch(() => ({} as { error?: string; message?: string }));
    throw new ApiError(
      errBody.error || errBody.message || `Media upload failed (HTTP ${response.status}).`,
      response.status
    );
  }

  return `/uploads/${upload.key}`;
}

export async function uploadImage(token: string, file: File): Promise<string> {
  return uploadMedia(token, file);
}

export async function generateVideo(
  token: string,
  prompt: string,
  type: "text_to_video" | "image_to_video" | "video_to_video" = "text_to_video",
  mediaUrl?: string,
  durationSec = 5,
  aspectRatio = "16:9",
  model?: string,
  options?: {
    resolution?: string;
    autoSwitch?: boolean;
    sourceVideoUrl?: string;
    projectId?: string;
    negativePrompt?: string;
    idempotencyKey?: string;
  }
): Promise<GenerateVideoResponse> {
  const body: GenerateRequest = {
    prompt,
    type,
    duration_sec: durationSec,
    aspect_ratio: aspectRatio,
    ...(options?.resolution ? { resolution: options.resolution } : {}),
    ...(typeof options?.autoSwitch === "boolean" ? { auto_switch: options.autoSwitch } : {}),
    ...(options?.projectId ? { project_id: options.projectId } : {}),
    ...(options?.negativePrompt ? { negative_prompt: options.negativePrompt } : {}),
    ...(model ? { model } : {}),
    ...(mediaUrl ? { media_url: mediaUrl } : {}),
    ...(options?.sourceVideoUrl ? { source_video_url: options.sourceVideoUrl } : {}),
    settings: {
      ...(mediaUrl ? { media_url: mediaUrl } : {}),
      ...(options?.sourceVideoUrl ? { source_video_url: options.sourceVideoUrl } : {}),
      ...(options?.resolution ? { resolution: options.resolution } : {}),
      ...(typeof options?.autoSwitch === "boolean" ? { auto_switch: options.autoSwitch } : {}),
      ...(options?.projectId ? { project_id: options.projectId } : {}),
      ...(options?.negativePrompt ? { negative_prompt: options.negativePrompt } : {}),
      ...(model ? { model } : {}),
    },
  };
  return apiFetch<GenerateVideoResponse>("/video/generate", {
    method: "POST",
    ...(options?.idempotencyKey ? { headers: { "X-Idempotency-Key": options.idempotencyKey } } : {}),
    body: JSON.stringify(body),
  }, token);
}

export async function getJobStatus(
  token: string,
  jobId: string
): Promise<VideoJob> {
  return apiFetch<VideoJob>(`/jobs/${jobId}`, {}, token);
}

export async function cancelJob(
  token: string,
  jobId: string
): Promise<{ job_id: string; status: string; message: string }> {
  return apiFetch<{ job_id: string; status: string; message: string }>(
    `/jobs/${encodeURIComponent(jobId)}`,
    { method: "DELETE" },
    token
  );
}

export type VideoSortOption = "newest" | "oldest" | "duration";

export async function listVideos(
  token: string,
  page = 1,
  limit = 20,
  sort: VideoSortOption = "newest"
): Promise<VideoListResponse> {
  const params = new URLSearchParams({
    page: String(page),
    limit: String(limit),
    sort,
  });
  return apiFetch<VideoListResponse>(`/videos?${params.toString()}`, {}, token);
}

export async function importVideo(
  token: string,
  file: File,
  prompt: string,
  aspectRatio = "16:9",
  source = "google-flow"
): Promise<VideoItem> {
  const apiBase = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081/api/v1";
  const form = new FormData();
  form.append("file", file);
  if (prompt.trim()) form.append("prompt", prompt.trim());
  form.append("aspect_ratio", aspectRatio);
  form.append("source", source);

  let res: Response;
  try {
    res = await fetch(`${apiBase}/videos/import`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${token}`,
      },
      body: form,
    });
  } catch {
    throw new ApiError("Could not reach the API server to import the video.", 0);
  }

  const data = await res.json().catch(() => ({} as { error?: string; message?: string }));
  if (!res.ok) {
    throw new ApiError(data.error || data.message || `Import failed (HTTP ${res.status}).`, res.status);
  }
  return data as VideoItem;
}

// Backend videos.duration stores milliseconds from ffprobe; handle seconds cleanly too.
export function formatDurationSeconds(duration?: number): string | undefined {
  if (typeof duration !== "number" || !Number.isFinite(duration) || duration <= 0) {
    return undefined;
  }
  const seconds = duration >= 100 ? Math.round(duration / 1000) : Math.round(duration);
  return `${seconds}s`;
}

// Resolve a backend-relative media path to a full URL.
export function resolveMediaUrl(path?: string | null): string | undefined {
  if (!path) return undefined;
  if (path.startsWith("http://") || path.startsWith("https://")) return path;
  const apiBase = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081/api/v1";
  const goBase = apiBase.replace(/\/api\/v1\/?$/, "");
  return `${goBase}${path}`;
}
