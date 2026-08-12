import { apiFetch, resolveApiUrl } from "./api";

export interface VideoJob {
  job_id: string;
  type: string;
  status: string;
  progress: number;
  credits_cost: number;
  prompt?: string;
  error_message?: string;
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
  job_id: string;
  video_url: string;
  poster_url: string;
  duration: number;
  aspect_ratio: string;
  provider_used: string;
  prompt: string;
  created_at: string;
}

export interface VideoListResponse {
  data: VideoItem[];
  pagination: {
    page: string;
    limit: string;
    total: number;
  };
}

export interface GenerateRequest {
  prompt: string;
  type?: string;
  model?: string;
  duration_sec?: number;
  aspect_ratio?: string;
  webhook_url?: string;
  settings?: Record<string, unknown>;
}

interface UploadURLResponse {
  url: string;
  key: string;
}

export async function uploadImage(token: string, file: File): Promise<string> {
  const upload = await apiFetch<UploadURLResponse>("/media/upload-url", {
    method: "POST",
    body: JSON.stringify({ file_name: file.name, content_type: file.type }),
  }, token);

  const isLocalUpload = upload.url.startsWith("/");
  const response = await fetch(resolveApiUrl(upload.url), {
    method: "PUT",
    headers: {
      "Content-Type": file.type || "application/octet-stream",
      ...(isLocalUpload ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: file,
  });
  if (!response.ok) throw new Error("Image upload failed");

  return `/uploads/${upload.key}`;
}

export async function generateVideo(
  token: string,
  prompt: string,
  type: "text_to_video" | "image_to_video" = "text_to_video",
  mediaUrl?: string,
  durationSec = 5,
  aspectRatio = "16:9"
): Promise<GenerateVideoResponse> {
  const body: GenerateRequest = {
    prompt,
    type,
    duration_sec: durationSec,
    aspect_ratio: aspectRatio,
    ...(mediaUrl ? { media_url: mediaUrl } : {}),
    settings: mediaUrl ? { media_url: mediaUrl } : {},
  };
  return apiFetch<GenerateVideoResponse>("/video/generate", {
    method: "POST",
    body: JSON.stringify(body),
  }, token);
}

export async function getJobStatus(
  token: string,
  jobId: string
): Promise<VideoJob> {
  return apiFetch<VideoJob>(`/jobs/${jobId}`, {}, token);
}

export async function listVideos(
  token: string,
  page = 1,
  limit = 20
): Promise<VideoListResponse> {
  return apiFetch<VideoListResponse>(
    `/videos?page=${page}&limit=${limit}`,
    {},
    token
  );
}

// Resolve a backend-relative media path to a full URL.
export function resolveMediaUrl(path?: string | null): string | undefined {
  if (!path) return undefined;
  if (path.startsWith("http://") || path.startsWith("https://")) return path;
  const apiBase = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081/api/v1";
  const goBase = apiBase.replace(/\/api\/v1\/?$/, "");
  return `${goBase}${path}`;
}
