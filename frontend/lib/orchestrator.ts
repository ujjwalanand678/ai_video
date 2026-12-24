import { apiFetch } from "./api";

export type AvailabilityStatus =
  | "available"
  | "processing"
  | "temporarily_unavailable"
  | "free_quota_exhausted"
  | "paid_access_required"
  | "integration_not_configured";

export type BillingTier =
  | "free_local"
  | "self_hosted"
  | "free_trial"
  | "paid_only"
  | "retired";

export interface ModelMetadata {
  id: string;
  provider_id: string;
  provider_name: string;
  category: string;
  model_name: string;
  display_name: string;
  description: string;
  billing_tier: BillingTier;
  pricing_summary: string;
  docs_url?: string;
  requires_key_id?: string;
  resolutions: string[];
  max_duration_sec: number;
  supports_audio: boolean;
  supports_cancel: boolean;
  priority: number;
  verified_free: boolean;
  is_generative_ai: boolean;
  retired?: boolean;
  config_note?: string;
}

export interface ModelCapabilities {
  operations: string[];
}

export interface AvailabilityInfo {
  status: AvailabilityStatus;
  reason?: string;
  quota_remaining?: number;
  key_configured: boolean;
  key_source?: string;
  key_hint?: string;
}

export interface ModelCatalogEntry {
  metadata: ModelMetadata;
  capabilities: ModelCapabilities;
  availability: AvailabilityInfo;
}

export interface OrchestratorModelsResponse {
  billing_mode: string;
  free_only: boolean;
  models: ModelCatalogEntry[];
}

export interface AttemptRecord {
  id?: string;
  attempt_number: number;
  provider_id: string;
  model_id: string;
  status: string;
  error_class?: string;
  error_message?: string;
  actual_cost_usd: number;
  started_at: string;
  finished_at?: string;
}

export interface SwitchRecord {
  id?: string;
  from_provider: string;
  from_model: string;
  to_provider: string;
  to_model: string;
  reason: string;
  error_class?: string;
  automatic: boolean;
  created_at: string;
}

export interface GenerationHistoryResponse {
  generation_id: string;
  attempts: AttemptRecord[];
  switches: SwitchRecord[];
}

export interface OrchestratorPreferences {
  auto_switch_enabled: boolean;
  preferred_model_id: string;
  default_resolution: "480p" | "720p" | "1080p";
  default_aspect_ratio: "16:9" | "9:16" | "1:1";
  default_duration_sec: number;
}

export interface ProviderUsageRow {
  provider_id: string;
  model_id: string;
  usage_date: string;
  requests_count: number;
  success_count: number;
  failure_count: number;
  estimated_cost_usd: number;
}

export interface OrchestratorStatusResponse {
  billing_mode: string;
  free_only: boolean;
  models: {
    total: number;
    available: number;
    paid: number;
    retired: number;
    unconfig: number;
  };
  jobs: Record<string, number>;
  queues: {
    video_jobs_stream_len: number;
    video_jobs_stream_pending: number;
    media_jobs_stream_len: number;
    legacy_video_list_len: number;
  };
  failed_webhooks: number;
  checked_at: string;
}

export interface ProjectItem {
  id: string;
  name: string;
  description: string;
  default_aspect_ratio: string;
  default_resolution: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectSegment {
  id: string;
  video_id: string;
  parent_video_id?: string;
  sequence_order: number;
  video_url: string;
  poster_url: string;
  duration: number;
  aspect_ratio: string;
  provider_used: string;
  prompt: string;
  model_id: string;
  continuity_note: string;
  created_at: string;
}

export interface DerivedVideoResponse {
  id: string;
  job_id: string;
  parent_video_id?: string;
  video_url: string;
  poster_url: string;
  reference_frame?: string;
  duration: number;
  aspect_ratio: string;
  previous_model?: string;
  provider_used: string;
  fallback_used?: boolean;
  continuity_note?: string;
  attempts?: AttemptRecord[];
  switches?: SwitchRecord[];
  prompt: string;
  created_at: string;
}

export function getAvailabilityDisplay(
  status: AvailabilityStatus,
  retired?: boolean
): { label: string; badgeClass: string } {
  if (retired) {
    return { label: "Retired / Unavailable", badgeClass: "nexa-badge-slate" };
  }
  switch (status) {
    case "available":
      return { label: "Available", badgeClass: "nexa-badge-emerald" };
    case "processing":
      return { label: "Processing", badgeClass: "nexa-badge-cyan" };
    case "temporarily_unavailable":
      return { label: "Temporarily unavailable", badgeClass: "nexa-badge-amber" };
    case "free_quota_exhausted":
      return { label: "Free quota exhausted", badgeClass: "nexa-badge-amber" };
    case "paid_access_required":
      return { label: "Paid access required", badgeClass: "nexa-badge-amber" };
    case "integration_not_configured":
    default:
      return { label: "Integration not configured", badgeClass: "nexa-badge-slate" };
  }
}

export function formatOperationLabel(op: string): string {
  switch (op) {
    case "text_to_video":
      return "T2V";
    case "image_to_video":
      return "I2V";
    case "video_to_video":
      return "V2V";
    case "video_extension":
      return "Extend";
    case "video_edit":
      return "Edit";
    case "reference_image":
      return "Ref Img";
    default:
      return op;
  }
}

export async function fetchOrchestratorModels(
  token: string
): Promise<OrchestratorModelsResponse> {
  return apiFetch<OrchestratorModelsResponse>("/orchestrator/models", {}, token);
}

export async function fetchGenerationHistory(
  token: string,
  generationId: string
): Promise<GenerationHistoryResponse> {
  return apiFetch<GenerationHistoryResponse>(
    `/generations/${encodeURIComponent(generationId)}/history`,
    {},
    token
  );
}

export async function fetchOrchestratorPreferences(
  token: string
): Promise<OrchestratorPreferences> {
  return apiFetch<OrchestratorPreferences>("/user/preferences", {}, token);
}

export async function updateOrchestratorPreferences(
  token: string,
  prefs: Partial<OrchestratorPreferences>
): Promise<OrchestratorPreferences> {
  return apiFetch<OrchestratorPreferences>(
    "/user/preferences",
    {
      method: "PUT",
      body: JSON.stringify(prefs),
    },
    token
  );
}

export async function fetchProviderUsage(
  token: string
): Promise<{ usage: ProviderUsageRow[] }> {
  return apiFetch<{ usage: ProviderUsageRow[] }>("/user/provider-usage", {}, token);
}

export async function fetchOrchestratorStatus(
  token: string
): Promise<OrchestratorStatusResponse> {
  return apiFetch<OrchestratorStatusResponse>("/orchestrator/status", {}, token);
}

export async function listProjects(
  token: string
): Promise<{ projects: ProjectItem[] }> {
  return apiFetch<{ projects: ProjectItem[] }>("/projects", {}, token);
}

export async function createProject(
  token: string,
  input: {
    name: string;
    description?: string;
    default_aspect_ratio?: string;
    default_resolution?: string;
  }
): Promise<ProjectItem> {
  return apiFetch<ProjectItem>(
    "/projects",
    {
      method: "POST",
      body: JSON.stringify(input),
    },
    token
  );
}

export async function getProjectDetail(
  token: string,
  projectId: string
): Promise<{ project: ProjectItem; segments: ProjectSegment[] }> {
  return apiFetch<{ project: ProjectItem; segments: ProjectSegment[] }>(
    `/projects/${encodeURIComponent(projectId)}`,
    {},
    token
  );
}

export async function addProjectSegment(
  token: string,
  projectId: string,
  videoId: string
): Promise<{ id: string; project_id: string; video_id: string; sequence_order: number }> {
  return apiFetch(
    `/projects/${encodeURIComponent(projectId)}/segments`,
    {
      method: "POST",
      body: JSON.stringify({ video_id: videoId }),
    },
    token
  );
}

export async function deleteProject(
  token: string,
  projectId: string
): Promise<{ deleted: boolean; id: string }> {
  return apiFetch(
    `/projects/${encodeURIComponent(projectId)}`,
    { method: "DELETE" },
    token
  );
}

export async function removeProjectSegment(
  token: string,
  projectId: string,
  segmentId: string
): Promise<{ deleted: boolean; id: string }> {
  return apiFetch(
    `/projects/${encodeURIComponent(projectId)}/segments/${encodeURIComponent(segmentId)}`,
    { method: "DELETE" },
    token
  );
}

export async function reorderProjectSegments(
  token: string,
  projectId: string,
  segmentIds: string[]
): Promise<{ project_id: string; segment_ids: string[] }> {
  return apiFetch(
    `/projects/${encodeURIComponent(projectId)}/segments/reorder`,
    {
      method: "PUT",
      body: JSON.stringify({ segment_ids: segmentIds }),
    },
    token
  );
}

export async function trimVideo(
  token: string,
  videoId: string,
  startMS: number,
  endMS: number
): Promise<DerivedVideoResponse> {
  return apiFetch<DerivedVideoResponse>(
    `/videos/${encodeURIComponent(videoId)}/trim`,
    {
      method: "POST",
      body: JSON.stringify({ start_ms: Math.round(startMS), end_ms: Math.round(endMS) }),
    },
    token
  );
}

export async function extendVideo(
  token: string,
  videoId: string,
  input: {
    prompt: string;
    model_id?: string;
    auto_switch: boolean;
    duration_sec: number;
    resolution: string;
  }
): Promise<DerivedVideoResponse> {
  return apiFetch<DerivedVideoResponse>(
    `/videos/${encodeURIComponent(videoId)}/extend`,
    {
      method: "POST",
      body: JSON.stringify(input),
    },
    token
  );
}

export async function mergeProjectClips(
  token: string,
  projectId: string,
  input: {
    video_ids: string[];
    title?: string;
    aspect_ratio: string;
    resolution: string;
  }
): Promise<DerivedVideoResponse> {
  const pid = projectId || "default";
  return apiFetch<DerivedVideoResponse>(
    `/projects/${encodeURIComponent(pid)}/merge`,
    {
      method: "POST",
      body: JSON.stringify(input),
    },
    token
  );
}
