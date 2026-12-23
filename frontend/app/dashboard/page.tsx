"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";

import { ModelSelector } from "@/components/ModelSelector";
import { VideoCard } from "@/components/VideoCard";
import { useWorkspace } from "@/components/WorkspaceContext";
import { ApiError } from "@/lib/api";
import {
  DEFAULT_FREE_MODEL_ID,
  findModelById,
  loadSelectedModelId,
  saveSelectedModelId,
} from "@/lib/models";
import {
  fetchProviderKeys,
  modelIdToProviderKey,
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
  formatDurationSeconds,
  generateVideo,
  getJobStatus,
  listVideos,
  resolveMediaUrl,
  uploadImage,
  VideoItem,
  VideoJob,
} from "@/lib/video";

type JobState = "idle" | "submitting" | "processing" | "completed" | "failed";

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
  const [image, setImage] = useState<File | null>(null);
  const [imagePreview, setImagePreview] = useState<string | null>(null);
  const [durationSec, setDurationSec] = useState<DurationOption>(DEFAULT_PREFERENCES.defaultDurationSec);
  const [aspectRatio, setAspectRatio] = useState<AspectRatioOption>(DEFAULT_PREFERENCES.defaultAspectRatio);
  const [selectedModelId, setSelectedModelId] = useState<string>(DEFAULT_FREE_MODEL_ID);
  const [providerKeys, setProviderKeys] = useState<Partial<Record<ProviderKeyID, ProviderKeyStatus>>>({});
  const [error, setError] = useState("");
  const [jobState, setJobState] = useState<JobState>("idle");
  const [job, setJob] = useState<VideoJob | null>(null);
  const [video, setVideo] = useState<VideoItem | null>(null);
  const [recentVideos, setRecentVideos] = useState<VideoItem[]>([]);
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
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
    fetchProviderKeys(token)
      .then((items) => {
        const next: Partial<Record<ProviderKeyID, ProviderKeyStatus>> = {};
        for (const item of items) next[item.provider] = item;
        setProviderKeys(next);
      })
      .catch(() => undefined);
    loadRecent();
  }, [loadRecent, token]);

  useEffect(() => stopPolling, [stopPolling]);

  useEffect(
    () => () => {
      if (imagePreview) URL.revokeObjectURL(imagePreview);
    },
    [imagePreview]
  );

  function handleImageChange(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0] ?? null;
    if (!file) return;
    if (!file.type.startsWith("image/")) {
      setError("Please choose an image file.");
      return;
    }
    if (file.size > 100 * 1024 * 1024) {
      setError("Images must be 100 MB or smaller.");
      return;
    }
    if (imagePreview) URL.revokeObjectURL(imagePreview);
    setImage(file);
    setImagePreview(URL.createObjectURL(file));
    setError("");
  }

  async function handleGenerate(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setVideo(null);

    if (!prompt.trim()) {
      setError("Please describe the video you want to generate.");
      return;
    }

    setJobState("submitting");
    try {
      let mediaUrl: string | undefined;
      const type = image ? "image_to_video" : "text_to_video";
      if (image) mediaUrl = await uploadImage(token, image);
      const res = await generateVideo(
        token,
        prompt.trim(),
        type,
        mediaUrl,
        durationSec,
        aspectRatio,
        selectedModelId
      );
      setJob({
        job_id: res.job_id,
        status: res.status,
        progress: 0,
        credits_cost: res.credits_cost,
        type,
      });
      setJobState("processing");
      await refreshProfile();

      stopPolling();
      pollRef.current = setInterval(async () => {
        try {
          const j = await getJobStatus(token, res.job_id);
          setJob(j);

          if (j.status === "COMPLETED") {
            stopPolling();
            setJobState("completed");
            await refreshProfile();
            const lib = await listVideos(token, 1, 6, "newest");
            setRecentVideos(lib.data.slice(0, 3));
            setVideosCount(lib.pagination?.total ?? lib.data.length);
            const found = lib.data.find((v) => v.job_id === res.job_id);
            if (found) setVideo(found);
          } else if (j.status === "FAILED" || j.status === "CANCELLED") {
            stopPolling();
            setJobState("failed");
            setError(j.error_message || `Job ${j.status.toLowerCase()}.`);
            await refreshProfile();
          }
        } catch (err) {
          stopPolling();
          setJobState("failed");
          setError(err instanceof ApiError ? err.message : "Failed to check job status.");
        }
      }, 3000);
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

  const videoUrl = video ? resolveMediaUrl(video.video_url) : undefined;
  const tierLabel = profile.tier_status
    ? profile.tier_status.charAt(0).toUpperCase() + profile.tier_status.slice(1)
    : "Free";
  const estimatedCost = estimateCreditsCost(durationSec);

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
          icon="✦"
          iconBg="bg-fuchsia-500/15 text-fuchsia-300"
          value={tierLabel}
          label="Current Plan"
          sub="NEXA membership"
        />
        <StatCard
          icon="⚡"
          iconBg="bg-emerald-500/15 text-emerald-300"
          value={jobState === "processing" ? "Active" : "Ready"}
          label="Generation Status"
          sub={jobState === "processing" ? "Job in progress" : "Start a new creation"}
        />
      </div>

      {/* ── Create section ────────────────────── */}
      <section className="mt-8">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-xl font-bold tracking-tight">Create Video</h2>
            <p className="mt-1 text-sm text-slate-400">
              Upload a reference image or describe your vision — NEXA brings it to life.
            </p>
          </div>
          {image && (
            <button
              type="button"
              onClick={() => {
                if (imagePreview) URL.revokeObjectURL(imagePreview);
                setImage(null);
                setImagePreview(null);
              }}
              className="nexa-button-ghost text-xs"
            >
              ✕ Clear image
            </button>
          )}
        </div>

        <form onSubmit={handleGenerate} className="nexa-card mt-5 p-6 sm:p-8">
          <div className="grid gap-6 lg:grid-cols-[.9fr_1.1fr]">
            {/* Image upload */}
            <div>
              <label className="nexa-section-title block pb-2">
                Source image <span className="normal-case text-slate-600">(optional)</span>
              </label>
              <label className={`nexa-upload ${imagePreview ? "has-image" : ""}`}>
                <input
                  id="image"
                  type="file"
                  accept="image/*"
                  onChange={handleImageChange}
                  className="hidden"
                />
                {imagePreview ? (
                  <div className="relative w-full">
                    <img
                      src={imagePreview}
                      alt="Selected source"
                      className="max-h-64 w-full rounded-lg object-contain"
                    />
                    <span className="nexa-badge nexa-badge-emerald absolute right-2 top-2">
                      ✓ Image ready
                    </span>
                  </div>
                ) : (
                  <>
                    <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-violet-500/15 text-2xl text-violet-300">
                      🖼
                    </span>
                    <p className="text-sm font-medium text-slate-300">
                      Drop an image here or{" "}
                      <span className="text-violet-300 underline underline-offset-2">browse</span>
                    </p>
                    <p className="text-xs text-slate-500">PNG, JPG, WEBP · up to 100 MB</p>
                  </>
                )}
              </label>
              {imagePreview && (
                <p className="mt-2 text-xs text-slate-500">
                  Image-to-video mode is active — NEXA will animate this image.
                </p>
              )}
            </div>

            {/* Prompt & controls */}
            <div className="flex flex-col">
              <label htmlFor="prompt" className="nexa-section-title block pb-2">
                {image ? "Describe the motion" : "Describe your video"}
              </label>
              <textarea
                id="prompt"
                rows={5}
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                placeholder={
                  image
                    ? "The camera slowly pushes in as the subject turns toward the light, cinematic depth of field…"
                    : "A cinematic shot of a futuristic city at sunset, neon lights reflecting on wet streets, camera gliding through the skyline…"
                }
                className="nexa-textarea flex-1"
              />

              <div className="mt-4 grid grid-cols-2 gap-3">
                <label className="block">
                  <span className="nexa-section-title block pb-1.5">Duration</span>
                  <select
                    id="create-duration"
                    name="duration_sec"
                    value={durationSec}
                    onChange={(e) => setDurationSec(Number(e.target.value) as DurationOption)}
                    className="nexa-select text-sm"
                  >
                    <option value={5}>5 seconds (10 credits)</option>
                    <option value={10}>10 seconds (12 credits)</option>
                    <option value={15}>15 seconds (14 credits)</option>
                  </select>
                </label>
                <label className="block">
                  <span className="nexa-section-title block pb-1.5">Aspect ratio</span>
                  <select
                    id="create-aspect-ratio"
                    name="aspect_ratio"
                    value={aspectRatio}
                    onChange={(e) => setAspectRatio(e.target.value as AspectRatioOption)}
                    className="nexa-select text-sm"
                  >
                    <option value="16:9">16:9 Landscape</option>
                    <option value="9:16">9:16 Portrait</option>
                    <option value="1:1">1:1 Square</option>
                  </select>
                </label>
              </div>

              <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
                <ModelSelector
                  selectedModelId={selectedModelId}
                  onSelect={(model) => {
                    setSelectedModelId(model.id);
                    saveSelectedModelId(model.id);
                    setError("");
                    if (jobState === "failed") setJobState("idle");
                  }}
                  creditsLeft={profile.credits_left ?? 0}
                  disabled={jobState === "submitting" || jobState === "processing"}
                  providerKeys={providerKeys}
                />
                <span className="nexa-badge nexa-badge-cyan">
                  {durationSec}s · {aspectRatio} · {estimatedCost} cr
                </span>
              </div>

              {(() => {
                const activeModel = findModelById(selectedModelId);
                const keyId = modelIdToProviderKey(activeModel.id);
                const hasKey = Boolean(activeModel.readyOffline || (keyId && providerKeys[keyId]?.configured));
                return (
                  <p
                    className={`mt-2 text-[11px] ${
                      hasKey ? "text-slate-500" : "text-amber-300/90"
                    }`}
                  >
                    {!hasKey && "⚠ "}
                    {activeModel.description}{" "}
                    {keyId && !hasKey && (
                      <Link
                        href="/dashboard/settings"
                        className="font-semibold text-cyan-300 underline underline-offset-2 hover:text-cyan-200"
                      >
                        Add key in Settings →
                      </Link>
                    )}
                  </p>
                );
              })()}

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
                    ✦ Generate Video <span>→</span>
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
                <p className="text-sm font-semibold text-white">Creating your video…</p>
                <p className="text-xs text-slate-500">
                  Job {job.job_id.slice(0, 8)} · {job.type.replace(/_/g, " ")}
                </p>
              </div>
            </div>
            <span className="nexa-badge nexa-badge-violet">{job.progress ?? 0}%</span>
          </div>
          <div className="nexa-progress mt-4">
            <div
              className="nexa-progress-bar"
              style={{ width: `${Math.max(5, job.progress ?? 0)}%` }}
            />
          </div>
          <p className="mt-3 text-xs text-slate-500">
            Status: <span className="font-medium text-slate-300">{job.status}</span> · AI video with
            native audio usually takes 1–3 minutes
          </p>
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
            <a href={videoUrl} download className="nexa-button-primary">
              <span>↓</span> Download
            </a>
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

      {jobState === "completed" && !video && (
        <section className="nexa-card nexa-fade-up mt-6 p-6">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-3">
              <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/15 text-lg text-emerald-300">
                ✓
              </span>
              <div>
                <p className="text-sm font-semibold text-white">Generation complete!</p>
                <p className="text-xs text-slate-500">
                  The video file is being processed and will appear in your library shortly.
                </p>
              </div>
            </div>
            <Link href="/dashboard/library" className="nexa-button-ghost text-xs">
              Open Library →
            </Link>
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
