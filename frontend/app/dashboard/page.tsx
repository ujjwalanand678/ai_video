"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";

import { ModelSelector } from "@/components/ModelSelector";
import { VideoCard } from "@/components/VideoCard";
import { useWorkspace } from "@/components/WorkspaceContext";
import { ApiError } from "@/lib/api";
import {
  DEFAULT_FREE_MODEL_ID,
  loadSelectedModelId,
  saveSelectedModelId,
} from "@/lib/models";
import {
  fetchGenerationHistory,
  fetchOrchestratorModels,
  fetchOrchestratorPreferences,
  GenerationHistoryResponse,
  getAvailabilityDisplay,
  listProjects,
  ModelCatalogEntry,
  ProjectItem,
  updateOrchestratorPreferences,
} from "@/lib/orchestrator";
import {
  fetchProviderKeys,
  ProviderKeyID,
  ProviderKeyStatus,
} from "@/lib/provider-keys";
import {
  AspectRatioOption,
  DEFAULT_PREFERENCES,
  DurationOption,
  estimateCreditsCost,
  loadPreferences,
} from "@/lib/preferences";
import {
  cancelJob,
  formatDurationSeconds,
  generateVideo,
  getJobStatus,
  listVideos,
  resolveMediaUrl,
  uploadMedia,
  VideoItem,
  VideoJob,
} from "@/lib/video";

type JobState = "idle" | "submitting" | "processing" | "completed" | "failed";
type ResolutionOption = "480p" | "720p" | "1080p";

function StatCard({
  icon,
  iconBg,
  value,
  label,
  sub,
}: {
  icon: string;
  iconBg: string;
  value: string | number;
  label: string;
  sub?: string;
}) {
  return (
    <div className="nexa-stat-card nexa-fade-up">
      <div className={`stat-icon ${iconBg}`}>{icon}</div>
      <div className="stat-value">{value}</div>
      <div className="stat-label">{label}</div>
      {sub && <p className="mt-1 text-[.68rem] text-slate-500">{sub}</p>}
    </div>
  );
}

export default function CreatePage() {
  const { token, profile, videosCount, setVideosCount, refreshProfile, logout } = useWorkspace();

  const [prompt, setPrompt] = useState("");
  const [negativePrompt, setNegativePrompt] = useState("");
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [selectedProjectId, setSelectedProjectId] = useState("");
  const [mediaFile, setMediaFile] = useState<File | null>(null);
  const [mediaPreview, setMediaPreview] = useState<string | null>(null);
  const [mediaKind, setMediaKind] = useState<"image" | "video" | null>(null);
  const [isDragging, setIsDragging] = useState(false);

  const [durationSec, setDurationSec] = useState<DurationOption>(DEFAULT_PREFERENCES.defaultDurationSec);
  const [aspectRatio, setAspectRatio] = useState<AspectRatioOption>(DEFAULT_PREFERENCES.defaultAspectRatio);
  const [resolution, setResolution] = useState<ResolutionOption>("720p");
  const [autoSwitch, setAutoSwitch] = useState(true);

  const [selectedModelId, setSelectedModelId] = useState<string>(DEFAULT_FREE_MODEL_ID);
  const [catalog, setCatalog] = useState<ModelCatalogEntry[]>([]);
  const [billingMode, setBillingMode] = useState("FREE_ONLY");
  const [providerKeys, setProviderKeys] = useState<Partial<Record<ProviderKeyID, ProviderKeyStatus>>>({});

  const [error, setError] = useState("");
  const [jobState, setJobState] = useState<JobState>("idle");
  const [job, setJob] = useState<VideoJob | null>(null);
  const [history, setHistory] = useState<GenerationHistoryResponse | null>(null);
  const [video, setVideo] = useState<VideoItem | null>(null);
  const [recentVideos, setRecentVideos] = useState<VideoItem[]>([]);
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
    }
    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }
  }, []);

  const loadRecent = useCallback(async () => {
    try {
      const lib = await listVideos(token, 1, 3, "newest");
      setRecentVideos(lib.data);
      setVideosCount(lib.pagination?.total ?? lib.data.length);
    } catch {
      // ignore transient errors
    }
  }, [token, setVideosCount]);

  useEffect(() => {
    const prefs = loadPreferences();
    setDurationSec(prefs.defaultDurationSec);
    setAspectRatio(prefs.defaultAspectRatio);
    setSelectedModelId(loadSelectedModelId());

    fetchOrchestratorModels(token)
      .then((res) => {
        setCatalog(res.models);
        setBillingMode(res.billing_mode);
      })
      .catch(() => undefined);

    fetchOrchestratorPreferences(token)
      .then((op) => {
        setAutoSwitch(op.auto_switch_enabled);
        if (op.default_resolution === "480p" || op.default_resolution === "720p" || op.default_resolution === "1080p") {
          setResolution(op.default_resolution);
        }
      })
      .catch(() => undefined);

    fetchProviderKeys(token)
      .then((items) => {
        const next: Partial<Record<ProviderKeyID, ProviderKeyStatus>> = {};
        for (const item of items) next[item.provider] = item;
        setProviderKeys(next);
      })
      .catch(() => undefined);

    listProjects(token)
      .then((res) => setProjects(res.projects))
      .catch(() => undefined);

    loadRecent();
  }, [loadRecent, token]);

  useEffect(() => stopPolling, [stopPolling]);

  useEffect(
    () => () => {
      if (mediaPreview) URL.revokeObjectURL(mediaPreview);
    },
    [mediaPreview]
  );

  function applyMediaFile(file: File | null) {
    if (!file) return;
    const isImg = file.type.startsWith("image/");
    const isVid = file.type === "video/mp4" || file.type === "video/webm";
    if (!isImg && !isVid) {
      setError("Please choose a PNG/JPG/WEBP image or MP4/WebM video file.");
      return;
    }
    if (file.size > 100 * 1024 * 1024) {
      setError("Media files must be 100 MB or smaller.");
      return;
    }
    if (mediaPreview) URL.revokeObjectURL(mediaPreview);
    setMediaFile(file);
    setMediaKind(isVid ? "video" : "image");
    setMediaPreview(URL.createObjectURL(file));
    setError("");
  }

  function handleClearMedia() {
    if (mediaPreview) URL.revokeObjectURL(mediaPreview);
    setMediaFile(null);
    setMediaPreview(null);
    setMediaKind(null);
  }

  async function handleToggleAutoSwitch(next: boolean) {
    setAutoSwitch(next);
    try {
      await updateOrchestratorPreferences(token, {
        auto_switch_enabled: next,
        preferred_model_id: selectedModelId,
        default_resolution: resolution,
        default_aspect_ratio: aspectRatio,
        default_duration_sec: durationSec,
      });
    } catch {
      // non-fatal preference persistence error
    }
  }

  async function handleGenerate(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setVideo(null);
    setHistory(null);

    if (!prompt.trim()) {
      setError("Please describe the video you want to generate.");
      return;
    }

    setJobState("submitting");
    try {
      let mediaUrl: string | undefined;
      let sourceVideoUrl: string | undefined;
      let type: "text_to_video" | "image_to_video" | "video_to_video" = "text_to_video";

      if (mediaFile && mediaKind === "image") {
        type = "image_to_video";
        mediaUrl = await uploadMedia(token, mediaFile);
      } else if (mediaFile && mediaKind === "video") {
        type = "video_to_video";
        sourceVideoUrl = await uploadMedia(token, mediaFile);
      }

      const idemKey =
        typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
          ? crypto.randomUUID()
          : `${Date.now()}-${Math.random().toString(36).slice(2)}`;

      const res = await generateVideo(
        token,
        prompt.trim(),
        type,
        mediaUrl,
        durationSec,
        aspectRatio,
        selectedModelId,
        {
          resolution,
          autoSwitch,
          sourceVideoUrl,
          negativePrompt: negativePrompt.trim() || undefined,
          projectId: selectedProjectId || undefined,
          idempotencyKey: idemKey,
        }
      );

      setJob({
        job_id: res.job_id,
        generation_id: res.job_id,
        status: res.status,
        progress: 0,
        credits_cost: res.credits_cost,
        type,
      });
      setJobState("processing");
      await refreshProfile();

      stopPolling();

      // Best-effort real-time WebSocket progress alongside polling fallback.
      const wsBase = process.env.NEXT_PUBLIC_WS_URL;
      if (wsBase) {
        try {
          const sep = wsBase.includes("?") ? "&" : "?";
          const ws = new WebSocket(`${wsBase}${sep}token=${encodeURIComponent(token)}`);
          wsRef.current = ws;
          ws.onmessage = (ev) => {
            try {
              const msg = JSON.parse(ev.data) as {
                job_id?: string;
                progress?: number;
                error_message?: string;
              };
              if (msg.job_id !== res.job_id) return;
              if (typeof msg.progress === "number") {
                setJob((prev) => (prev ? { ...prev, progress: msg.progress! } : prev));
              }
            } catch {
              // ignore malformed WS frames
            }
          };
        } catch {
          // polling below handles status reliably
        }
      }

      pollRef.current = setInterval(async () => {
        try {
          const j = await getJobStatus(token, res.job_id);
          setJob(j);

          if (j.status === "COMPLETED") {
            stopPolling();
            setJobState("completed");
            await refreshProfile();
            const [lib, hist] = await Promise.all([
              listVideos(token, 1, 6, "newest"),
              fetchGenerationHistory(token, res.job_id).catch(() => null),
            ]);
            if (hist) setHistory(hist);
            setRecentVideos(lib.data.slice(0, 3));
            setVideosCount(lib.pagination?.total ?? lib.data.length);
            const found = lib.data.find((v) => v.job_id === res.job_id);
            if (found) setVideo(found);
          } else if (j.status === "FAILED" || j.status === "CANCELLED") {
            stopPolling();
            setJobState("failed");
            setError(j.error_message || `Job ${j.status.toLowerCase()}.`);
            const hist = await fetchGenerationHistory(token, res.job_id).catch(() => null);
            if (hist) setHistory(hist);
            await refreshProfile();
          }
        } catch (err) {
          stopPolling();
          setJobState("failed");
          setError(err instanceof ApiError ? err.message : "Failed to check job status.");
        }
      }, 2500);
    } catch (err) {
      setJobState("failed");
      if (err instanceof ApiError) {
        setError(err.message);
        if (err.status === 401) logout();
      } else if (err instanceof Error && err.message) {
        setError(err.message);
      } else {
        setError("Unable to connect to the server. Please try again.");
      }
    }
  }

  const [cancelling, setCancelling] = useState(false);

  async function handleCancelActiveJob() {
    if (!job || cancelling) return;
    setCancelling(true);
    try {
      await cancelJob(token, job.job_id);
      stopPolling();
      setJobState("failed");
      setError("Job cancelled. Credits refunded to your balance.");
      await refreshProfile();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to cancel job.");
    } finally {
      setCancelling(false);
    }
  }

  const videoUrl = video ? resolveMediaUrl(video.video_url) : undefined;
  const tierLabel = profile.tier_status
    ? profile.tier_status.charAt(0).toUpperCase() + profile.tier_status.slice(1)
    : "Free";
  const estimatedCost = estimateCreditsCost(durationSec);
  const activeEntry = catalog.find((c) => c.metadata.id === selectedModelId);
  const activeDisp = activeEntry
    ? getAvailabilityDisplay(activeEntry.availability.status, activeEntry.metadata.retired)
    : null;

  return (
    <>
      {/* ── Stats row ─────────────────────────── */}
      <div className="mt-8 grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          icon="◈"
          iconBg="bg-violet-500/15 text-violet-300"
          value={profile.credits_left ?? 0}
          label="Credits Available"
          sub={`${estimatedCost} credits for ${durationSec}s clip`}
        />
        <StatCard
          icon="▤"
          iconBg="bg-cyan-500/15 text-cyan-300"
          value={videosCount}
          label="Videos Created"
          sub="All time"
        />
        <StatCard
          icon="🛡"
          iconBg="bg-emerald-500/15 text-emerald-300"
          value={billingMode}
          label="Billing Guard"
          sub={`${tierLabel} plan · No paid calls`}
        />
        <StatCard
          icon="⚡"
          iconBg="bg-fuchsia-500/15 text-fuchsia-300"
          value={jobState === "processing" ? "Active" : "Ready"}
          label="Generation Status"
          sub={autoSwitch ? "Auto-switch ON" : "Manual model only"}
        />
      </div>

      {/* ── Create section ────────────────────── */}
      <section className="mt-8">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-xl font-bold tracking-tight">Create Video</h2>
            <p className="mt-1 text-sm text-slate-400">
              Text-to-video, image-to-video, or video-to-video with safe free-tier orchestration.
            </p>
          </div>
          {mediaFile && (
            <button type="button" onClick={handleClearMedia} className="nexa-button-ghost text-xs">
              ✕ Clear {mediaKind}
            </button>
          )}
        </div>

        <form onSubmit={handleGenerate} className="nexa-card mt-5 p-6 sm:p-8">
          <div className="grid gap-6 lg:grid-cols-[.9fr_1.1fr]">
            {/* Image / Video Drag-and-Drop Upload */}
            <div>
              <label className="nexa-section-title block pb-2">
                Source image or video <span className="normal-case text-slate-600">(optional)</span>
              </label>
              <label
                onDragOver={(e) => {
                  e.preventDefault();
                  setIsDragging(true);
                }}
                onDragLeave={() => setIsDragging(false)}
                onDrop={(e) => {
                  e.preventDefault();
                  setIsDragging(false);
                  const f = e.dataTransfer.files?.[0] ?? null;
                  applyMediaFile(f);
                }}
                className={`nexa-upload ${mediaPreview ? "has-image" : ""} ${
                  isDragging ? "border-violet-400 bg-violet-500/10" : ""
                }`}
              >
                <input
                  id="media-upload"
                  type="file"
                  accept="image/*,video/mp4,video/webm"
                  onChange={(e) => applyMediaFile(e.target.files?.[0] ?? null)}
                  className="hidden"
                />
                {mediaPreview && mediaKind === "image" ? (
                  <div className="relative w-full">
                    <img
                      src={mediaPreview}
                      alt="Selected source"
                      className="max-h-64 w-full rounded-lg object-contain"
                    />
                    <span className="nexa-badge nexa-badge-emerald absolute right-2 top-2">
                      ✓ Image ready (I2V)
                    </span>
                  </div>
                ) : mediaPreview && mediaKind === "video" ? (
                  <div className="relative w-full">
                    <video
                      src={mediaPreview}
                      controls
                      className="max-h-64 w-full rounded-lg bg-black object-contain"
                    />
                    <span className="nexa-badge nexa-badge-cyan absolute right-2 top-2">
                      ✓ Video ready (V2V)
                    </span>
                  </div>
                ) : (
                  <>
                    <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-violet-500/15 text-2xl text-violet-300">
                      🎞
                    </span>
                    <p className="text-sm font-medium text-slate-300">
                      Drop an image or video here or{" "}
                      <span className="text-violet-300 underline underline-offset-2">browse</span>
                    </p>
                    <p className="text-xs text-slate-500">
                      PNG, JPG, WEBP, MP4, WebM · up to 100 MB
                    </p>
                  </>
                )}
              </label>
              {mediaKind && (
                <p className="mt-2 text-xs text-slate-500">
                  {mediaKind === "video"
                    ? "Video-to-video mode active — compatible models will transform this clip."
                    : "Image-to-video mode active — NEXA will animate this image."}
                </p>
              )}
            </div>

            {/* Prompt & controls */}
            <div className="flex flex-col">
              <label htmlFor="prompt" className="nexa-section-title block pb-2">
                {mediaKind ? "Describe the motion or edit" : "Describe your video"}
              </label>
              <textarea
                id="prompt"
                rows={4}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                placeholder="A cinematic shot of a futuristic city at sunset, neon lights reflecting on wet streets, smooth camera glide…"
                className="nexa-textarea flex-1"
              />

              <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-[1fr_14rem]">
                <label className="block" htmlFor="negative-prompt">
                  <span className="nexa-section-title block pb-1">
                    Negative prompt <span className="normal-case text-slate-600">(optional)</span>
                  </span>
                  <input
                    id="negative-prompt"
                    name="negative_prompt"
                    type="text"
                    value={negativePrompt}
                    onChange={(e) => setNegativePrompt(e.target.value)}
                    placeholder="blurry, distorted, low quality, flicker…"
                    className="nexa-input py-2 text-xs"
                  />
                </label>
                <label className="block" htmlFor="create-project">
                  <span className="nexa-section-title block pb-1">Project</span>
                  <select
                    id="create-project"
                    name="project_id"
                    value={selectedProjectId}
                    onChange={(e) => setSelectedProjectId(e.target.value)}
                    className="nexa-select py-2 text-xs"
                  >
                    <option value="">No project</option>
                    {projects.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </label>
              </div>

              <div className="mt-4 grid grid-cols-3 gap-3">
                <label className="block">
                  <span className="nexa-section-title block pb-1.5">Duration</span>
                  <select
                    id="create-duration"
                    value={durationSec}
                    onChange={(e) => setDurationSec(Number(e.target.value) as DurationOption)}
                    className="nexa-select text-sm"
                  >
                    <option value={5}>5 sec ({estimateCreditsCost(5)} cr)</option>
                    <option value={10}>10 sec ({estimateCreditsCost(10)} cr)</option>
                    <option value={15}>15 sec ({estimateCreditsCost(15)} cr)</option>
                  </select>
                </label>
                <label className="block">
                  <span className="nexa-section-title block pb-1.5">Aspect ratio</span>
                  <select
                    id="create-aspect-ratio"
                    value={aspectRatio}
                    onChange={(e) => setAspectRatio(e.target.value as AspectRatioOption)}
                    className="nexa-select text-sm"
                  >
                    <option value="16:9">16:9</option>
                    <option value="9:16">9:16</option>
                    <option value="1:1">1:1</option>
                  </select>
                </label>
                <label className="block">
                  <span className="nexa-section-title block pb-1.5">Resolution</span>
                  <select
                    id="create-resolution"
                    value={resolution}
                    onChange={(e) => setResolution(e.target.value as ResolutionOption)}
                    className="nexa-select text-sm"
                  >
                    <option value="480p">480p</option>
                    <option value="720p">720p</option>
                    <option value="1080p">1080p</option>
                  </select>
                </label>
              </div>

              <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
                <ModelSelector
                  selectedModelId={selectedModelId}
                  onSelect={(modelId) => {
                    setSelectedModelId(modelId);
                    saveSelectedModelId(modelId);
                    setError("");
                    if (jobState === "failed") setJobState("idle");
                  }}
                  creditsLeft={profile.credits_left ?? 0}
                  disabled={jobState === "submitting" || jobState === "processing"}
                  providerKeys={providerKeys}
                  catalog={catalog}
                  billingMode={billingMode}
                />

                <label className="inline-flex cursor-pointer items-center gap-2 rounded-full border border-white/10 bg-white/[0.04] px-3 py-1.5 text-[11px] font-medium text-slate-300">
                  <input
                    id="auto-switch-toggle"
                    type="checkbox"
                    checked={autoSwitch}
                    onChange={(e) => handleToggleAutoSwitch(e.target.checked)}
                    className="h-3.5 w-3.5 accent-violet-500"
                  />
                  Auto-switch (free only)
                </label>
              </div>

              {activeEntry && (
                <div className="mt-2 space-y-2 text-[11px] text-slate-400">
                  <div className="flex flex-wrap items-start gap-2">
                    {activeDisp && (
                      <span className={`nexa-badge shrink-0 text-[10px] ${activeDisp.badgeClass}`}>
                        {activeDisp.label}
                      </span>
                    )}
                    <span>
                      {activeEntry.availability.reason || activeEntry.metadata.description}{" "}
                      {activeEntry.metadata.requires_key_id &&
                        !activeEntry.availability.key_configured &&
                        activeEntry.metadata.billing_tier !== "paid_only" && (
                          <Link
                            href="/dashboard/settings"
                            className="font-semibold text-cyan-300 underline underline-offset-2 hover:text-cyan-200"
                          >
                            Add key in Settings →
                          </Link>
                        )}
                    </span>
                  </div>
                  {activeEntry.availability.status !== "available" && (() => {
                    const alternatives = catalog.filter(
                      (c) =>
                        c.metadata.id !== activeEntry.metadata.id &&
                        c.availability.status === "available" &&
                        !c.metadata.retired &&
                        c.metadata.billing_tier !== "paid_only"
                    );
                    if (alternatives.length === 0) return null;
                    return (
                      <div className="flex flex-wrap items-center gap-1.5 rounded-xl border border-cyan-400/15 bg-cyan-500/[0.06] px-3 py-2">
                        <span className="text-[10px] font-semibold uppercase tracking-wide text-cyan-200">
                          Alternatives available now:
                        </span>
                        {alternatives.map((alt) => (
                          <button
                            key={alt.metadata.id}
                            type="button"
                            onClick={() => {
                              setSelectedModelId(alt.metadata.id);
                              saveSelectedModelId(alt.metadata.id);
                              setError("");
                              if (jobState === "failed") setJobState("idle");
                            }}
                            className="rounded-full border border-emerald-400/30 bg-emerald-500/15 px-2.5 py-0.5 text-[10px] font-semibold text-emerald-200 transition hover:bg-emerald-500/25"
                          >
                            Switch to {alt.metadata.display_name}
                          </button>
                        ))}
                      </div>
                    );
                  })()}
                </div>
              )}

              {error && (
                <p
                  role="alert"
                  className="mt-3 rounded-xl border border-rose-400/20 bg-rose-500/10 px-3 py-2 text-sm text-rose-200"
                >
                  {error}
                </p>
              )}

              <button
                type="submit"
                disabled={jobState === "submitting" || jobState === "processing"}
                className="nexa-button mt-4"
              >
                {jobState === "submitting" ? (
                  <>
                    <span className="nexa-spinner" /> Submitting…
                  </>
                ) : jobState === "processing" ? (
                  <>
                    <span className="nexa-spinner" /> Generating…
                  </>
                ) : (
                  <>
                    ✦ Generate Video ({resolution}) <span>→</span>
                  </>
                )}
              </button>
            </div>
          </div>
        </form>
      </section>

      {/* ── Job progress ──────────────────────── */}
      {jobState === "processing" && job && (
        <section className="nexa-card nexa-fade-up mt-6 p-6">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-3">
              <span className="nexa-pulse-glow flex h-10 w-10 items-center justify-center rounded-xl bg-violet-500/15 text-lg text-violet-300">
                ✦
              </span>
              <div>
                <p className="text-sm font-semibold text-white">Orchestrating generation…</p>
                <p className="text-xs text-slate-500">
                  Job {job.job_id.slice(0, 8)} · {job.type.replace(/_/g, " ")}
                  {job.model_id ? ` · ${job.model_id}` : ""}
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <span className="nexa-badge nexa-badge-violet">{job.progress ?? 0}%</span>
              <button
                type="button"
                disabled={cancelling}
                onClick={handleCancelActiveJob}
                className="nexa-button-ghost px-3 py-1 text-xs border-rose-400/25 text-rose-200 hover:bg-rose-500/15"
              >
                {cancelling ? "Cancelling…" : "Cancel"}
              </button>
            </div>
          </div>
          <div className="nexa-progress mt-4">
            <div
              className="nexa-progress-bar"
              style={{ width: `${Math.max(5, job.progress ?? 0)}%` }}
            />
          </div>
        </section>
      )}

      {/* ── Switching / Fallback History panel ─── */}
      {history && (history.switches.length > 0 || history.attempts.length > 0) && (
        <section className="nexa-card nexa-fade-up mt-6 p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-bold text-white">Orchestration &amp; Switching History</h3>
            <span className="nexa-badge nexa-badge-slate text-[10px]">
              {history.attempts.length} attempt(s) · {history.switches.length} switch(es)
            </span>
          </div>
          {history.switches.length > 0 && (
            <div className="mt-3 space-y-2">
              {history.switches.map((sw, idx) => (
                <div
                  key={sw.id || idx}
                  className="rounded-xl border border-amber-400/20 bg-amber-500/10 px-3 py-2 text-xs text-amber-100"
                >
                  <span className="font-semibold">
                    {sw.automatic ? "Auto-switched:" : "Switched:"}
                  </span>{" "}
                  {sw.from_model} → <span className="font-semibold text-white">{sw.to_model}</span>{" "}
                  <span className="text-amber-200/80">({sw.reason})</span>
                </div>
              ))}
            </div>
          )}
          <div className="mt-3 space-y-1.5 text-xs text-slate-400">
            {history.attempts.map((a, idx) => (
              <div key={a.id || idx} className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-white/[0.03] px-3 py-1.5">
                <span>
                  #{a.attempt_number} · <span className="text-white">{a.model_id}</span>
                </span>
                <span className={a.status === "COMPLETED" ? "text-emerald-300" : "text-rose-300"}>
                  {a.status}
                  {a.error_class ? ` (${a.error_class})` : ""} · ${Number(a.actual_cost_usd || 0).toFixed(2)}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* ── Result ────────────────────────────── */}
      {jobState === "completed" && video && videoUrl && (
        <section className="nexa-card nexa-fade-up mt-6 overflow-hidden">
          <div className="flex items-center justify-between border-b border-white/5 px-6 py-4">
            <div className="flex items-center gap-3">
              <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/15 text-lg text-emerald-300">
                ✓
              </span>
              <div>
                <p className="text-sm font-semibold text-white">Video Generated</p>
                <p className="text-xs text-slate-500">
                  {formatDurationSeconds(video.duration) ?? `${durationSec}s`} · {video.aspect_ratio ?? aspectRatio}
                  {video.provider_used ? ` · ${video.provider_used}` : ""}
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Link href="/dashboard/library" className="nexa-button-ghost text-xs">
                Extend / Edit in Library →
              </Link>
              <a href={videoUrl} download className="nexa-button-primary">
                <span>↓</span> Download
              </a>
            </div>
          </div>
          <div className="p-4 sm:p-6">
            <video
              controls
              src={videoUrl}
              poster={resolveMediaUrl(video.poster_url)}
              className="w-full rounded-xl bg-black shadow-2xl shadow-black/50"
            />
            <p className="mt-3 text-xs text-slate-500">“{video.prompt}”</p>
          </div>
        </section>
      )}

      {/* ── Recent previews ───────────────────── */}
      <section className="mt-10">
        <div className="flex items-center justify-between gap-3">
          <div>
            <h2 className="text-xl font-bold tracking-tight">Recent Creations</h2>
            <p className="mt-1 text-sm text-slate-400">Your latest generated videos.</p>
          </div>
          <Link href="/dashboard/library" className="nexa-button-ghost text-xs">
            View all in Library ({videosCount}) →
          </Link>
        </div>

        {recentVideos.length === 0 ? (
          <div className="nexa-card mt-5 flex flex-col items-center justify-center gap-3 px-6 py-14 text-center">
            <span className="flex h-14 w-14 items-center justify-center rounded-2xl bg-violet-500/10 text-2xl text-violet-300/60">
              ▤
            </span>
            <p className="text-sm font-medium text-slate-300">No videos yet</p>
            <p className="max-w-sm text-xs text-slate-500">
              Generate your first video above and it will appear here and in your Library.
            </p>
          </div>
        ) : (
          <div className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {recentVideos.map((v) => (
              <VideoCard key={v.id} video={v} />
            ))}
          </div>
        )}
      </section>
    </>
  );
}
