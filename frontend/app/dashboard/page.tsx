"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";

import { clearToken, fetchProfile, getStoredToken, UserProfile } from "@/lib/auth";
import { ApiError } from "@/lib/api";
import {
  generateVideo,
  getJobStatus,
  listVideos,
  resolveMediaUrl,
  uploadImage,
  VideoItem,
  VideoJob,
} from "@/lib/video";

type JobState = "idle" | "submitting" | "processing" | "completed" | "failed";

const Spark = () => (
  <span className="inline-flex h-9 w-9 items-center justify-center rounded-xl bg-gradient-to-br from-violet-500 to-indigo-600 text-xl text-white shadow-lg shadow-violet-500/30">✦</span>
);

const NAV_ITEMS = [
  { icon: "▦", label: "Create", active: true },
  { icon: "▤", label: "Library" },
  { icon: "◈", label: "Credits" },
  { icon: "⚙", label: "Settings" },
];

function StatCard({ icon, iconBg, value, label, sub }: { icon: string; iconBg: string; value: string | number; label: string; sub?: string }) {
  return (
    <div className="nexa-stat-card nexa-fade-up">
      <div className={`stat-icon ${iconBg}`}>{icon}</div>
      <div className="stat-value">{value}</div>
      <div className="stat-label">{label}</div>
      {sub && <p className="mt-1 text-[.68rem] text-slate-500">{sub}</p>}
    </div>
  );
}

export default function DashboardPage() {
  const router = useRouter();
  const [profile, setProfile] = useState<UserProfile | null>(null);
  const [prompt, setPrompt] = useState("");
  const [image, setImage] = useState<File | null>(null);
  const [imagePreview, setImagePreview] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [jobState, setJobState] = useState<JobState>("idle");
  const [job, setJob] = useState<VideoJob | null>(null);
  const [video, setVideo] = useState<VideoItem | null>(null);
  const [videos, setVideos] = useState<VideoItem[]>([]);
  const [loadingProfile, setLoadingProfile] = useState(true);
  const [activeTab, setActiveTab] = useState("Create");
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current);
      pollRef.current = null;
    }
  }, []);

  const refreshProfile = useCallback(async (token: string) => {
    try {
      const p = await fetchProfile(token);
      setProfile(p);
    } catch {
      // ignore transient profile errors; credits refresh on next poll
    }
  }, []);

  const loadLibrary = useCallback(async (token: string) => {
    try {
      const lib = await listVideos(token, 1, 20);
      setVideos(lib.data);
    } catch {
      // ignore library load errors
    }
  }, []);

  // Initial auth check
  useEffect(() => {
    const token = getStoredToken();
    if (!token) {
      router.replace("/");
      return;
    }
    fetchProfile(token)
      .then((p) => {
        setProfile(p);
        setLoadingProfile(false);
      })
      .catch(() => {
        clearToken();
        router.replace("/");
      });
    loadLibrary(token);
  }, [router, loadLibrary]);

  // Cleanup polling on unmount
  useEffect(() => stopPolling, [stopPolling]);

  useEffect(() => () => {
    if (imagePreview) URL.revokeObjectURL(imagePreview);
  }, [imagePreview]);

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

    const token = getStoredToken();
    if (!token) {
      router.replace("/");
      return;
    }

    setJobState("submitting");
    try {
      let mediaUrl: string | undefined;
      const type = image ? "image_to_video" : "text_to_video";
      if (image) mediaUrl = await uploadImage(token, image);
      const res = await generateVideo(token, prompt.trim(), type, mediaUrl);
      setJob({ job_id: res.job_id, status: res.status, progress: 0, credits_cost: res.credits_cost, type });
      setJobState("processing");
      await refreshProfile(token);

      // Poll job status every 3 seconds
      stopPolling();
      pollRef.current = setInterval(async () => {
        try {
          const j = await getJobStatus(token, res.job_id);
          setJob(j);

          if (j.status === "COMPLETED") {
            stopPolling();
            setJobState("completed");
            await refreshProfile(token);
            // Find the generated video in the library
            const lib = await listVideos(token, 1, 20);
            setVideos(lib.data);
            const found = lib.data.find((v) => v.job_id === res.job_id);
            if (found) setVideo(found);
          } else if (j.status === "FAILED" || j.status === "CANCELLED") {
            stopPolling();
            setJobState("failed");
            setError(j.error_message || `Job ${j.status.toLowerCase()}.`);
            await refreshProfile(token);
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
        if (err.status === 401) {
          clearToken();
          router.replace("/");
        }
      } else {
        setError("Unable to connect to the server. Please try again.");
      }
    }
  }

  function handleLogout() {
    stopPolling();
    clearToken();
    router.replace("/");
  }

  if (loadingProfile) {
    return (
      <main className="relative flex min-h-screen items-center justify-center overflow-hidden bg-[#090b18]">
        <div className="nexa-orb left-[-10rem] top-[-8rem] bg-violet-600" />
        <div className="nexa-orb bottom-[-12rem] right-[-6rem] bg-cyan-500" />
        <div className="relative flex flex-col items-center gap-4">
          <div className="nexa-spinner h-8 w-8" />
          <p className="text-sm text-slate-400">Loading your workspace…</p>
        </div>
      </main>
    );
  }

  const videoUrl = video ? resolveMediaUrl(video.video_url) : undefined;
  const firstName = profile?.full_name?.split(" ")[0] || profile?.email?.split("@")[0] || "Creator";
  const tierLabel = profile?.tier_status ? profile.tier_status.charAt(0).toUpperCase() + profile.tier_status.slice(1) : "Free";

  return (
    <main className="relative min-h-screen overflow-hidden bg-[#090b18] text-white">
      {/* Ambient background */}
      <div className="nexa-orb left-[-12rem] top-[-10rem] bg-violet-600" />
      <div className="nexa-orb bottom-[-14rem] right-[-8rem] bg-cyan-500" />
      <div className="nexa-orb left-[30%] top-[40%] bg-fuchsia-600 opacity-10" />

      <div className="relative mx-auto flex min-h-screen max-w-[1400px]">
        {/* ── Sidebar ─────────────────────────────── */}
        <aside className="nexa-sidebar sticky top-0 hidden h-screen w-60 shrink-0 px-4 py-6 lg:flex">
          <div className="flex items-center gap-3 px-2">
            <Spark />
            <span className="text-lg font-bold tracking-[.18em]">NEXA</span>
          </div>

          <nav className="mt-10 flex flex-col gap-1.5">
            <p className="nexa-section-title px-3 pb-2">Workspace</p>
            {NAV_ITEMS.map((item) => (
              <button
                key={item.label}
                onClick={() => setActiveTab(item.label)}
                className={`nexa-nav-item ${activeTab === item.label ? "active" : ""}`}
              >
                <span className="text-base opacity-80">{item.icon}</span>
                {item.label}
              </button>
            ))}
          </nav>

          <div className="mt-auto">
            <div className="nexa-card p-4">
              <p className="text-[.68rem] font-semibold uppercase tracking-wider text-slate-500">Credits</p>
              <p className="mt-1 text-2xl font-bold text-white">{profile?.credits_left ?? 0}</p>
              <div className="nexa-progress mt-2">
                <div className="nexa-progress-bar" style={{ width: `${Math.min(100, ((profile?.credits_left ?? 0) / 100) * 100)}%` }} />
              </div>
              <p className="mt-2 text-[.68rem] text-slate-500">of 100 available</p>
            </div>
            <button onClick={handleLogout} className="nexa-button-ghost mt-3 w-full justify-center">
              <span>↪</span> Logout
            </button>
          </div>
        </aside>

        {/* ── Main content ────────────────────────── */}
        <div className="flex-1 px-5 py-6 sm:px-8 lg:px-10">
          {/* Top bar */}
          <header className="flex items-center justify-between">
            <div>
              <p className="text-sm text-slate-400">Welcome back,</p>
              <h1 className="mt-0.5 text-2xl font-bold tracking-tight">
                <span className="nexa-gradient">{firstName}</span> 👋
              </h1>
            </div>
            <div className="flex items-center gap-3">
              <span className="nexa-badge nexa-badge-violet">◈ {tierLabel}</span>
              <div className="flex h-10 w-10 items-center justify-center rounded-full bg-gradient-to-br from-violet-500 to-indigo-600 text-sm font-bold text-white shadow-lg shadow-violet-500/25">
                {firstName.charAt(0).toUpperCase()}
              </div>
            </div>
          </header>

          {/* Mobile nav */}
          <div className="mt-5 flex gap-2 overflow-x-auto pb-1 lg:hidden">
            {NAV_ITEMS.map((item) => (
              <button
                key={item.label}
                onClick={() => setActiveTab(item.label)}
                className={`nexa-badge ${activeTab === item.label ? "nexa-badge-violet" : "nexa-badge-slate"} whitespace-nowrap`}
              >
                {item.icon} {item.label}
              </button>
            ))}
          </div>

          {/* ── Stats row ─────────────────────────── */}
          <div className="mt-8 grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard icon="◈" iconBg="bg-violet-500/15 text-violet-300" value={profile?.credits_left ?? 0} label="Credits Available" sub="1 credit per generation" />
            <StatCard icon="▤" iconBg="bg-cyan-500/15 text-cyan-300" value={videos.length} label="Videos Created" sub="All time" />
            <StatCard icon="✦" iconBg="bg-fuchsia-500/15 text-fuchsia-300" value={tierLabel} label="Current Plan" sub="NEXA membership" />
            <StatCard icon="⚡" iconBg="bg-emerald-500/15 text-emerald-300" value={jobState === "processing" ? "Active" : "Ready"} label="Generation Status" sub={jobState === "processing" ? "Job in progress" : "Start a new creation"} />
          </div>

          {/* ── Create section ────────────────────── */}
          <section className="mt-8">
            <div className="flex items-center justify-between">
              <div>
                <h2 className="text-xl font-bold tracking-tight">Create Video</h2>
                <p className="mt-1 text-sm text-slate-400">Upload a reference image or describe your vision — NEXA brings it to life.</p>
              </div>
              {image && (
                <button
                  onClick={() => { setImage(null); setImagePreview(null); }}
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
                  <label className="nexa-section-title block pb-2">Source image <span className="normal-case text-slate-600">(optional)</span></label>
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
                        <img src={imagePreview} alt="Selected source" className="max-h-64 w-full rounded-lg object-contain" />
                        <span className="nexa-badge nexa-badge-emerald absolute right-2 top-2">✓ Image ready</span>
                      </div>
                    ) : (
                      <>
                        <span className="flex h-12 w-12 items-center justify-center rounded-2xl bg-violet-500/15 text-2xl text-violet-300">🖼</span>
                        <p className="text-sm font-medium text-slate-300">Drop an image here or <span className="text-violet-300 underline underline-offset-2">browse</span></p>
                        <p className="text-xs text-slate-500">PNG, JPG, WEBP · up to 100 MB</p>
                      </>
                    )}
                  </label>
                  {imagePreview && (
                    <p className="mt-2 text-xs text-slate-500">Image-to-video mode is active — NEXA will animate this image.</p>
                  )}
                </div>

                {/* Prompt */}
                <div className="flex flex-col">
                  <label htmlFor="prompt" className="nexa-section-title block pb-2">
                    {image ? "Describe the motion" : "Describe your video"}
                  </label>
                  <textarea
                    id="prompt"
                    rows={5}
                    value={prompt}
                    onChange={(e) => setPrompt(e.target.value)}
                    placeholder={image
                      ? "The camera slowly pushes in as the subject turns toward the light, cinematic depth of field…"
                      : "A cinematic shot of a futuristic city at sunset, neon lights reflecting on wet streets, camera gliding through the skyline…"}
                    className="nexa-textarea flex-1"
                  />
                  <div className="mt-3 flex items-center justify-between">
                    <p className="text-xs text-slate-500">
                      {prompt.trim().length > 0 ? `${prompt.trim().length} characters` : "Tip: be specific about camera movement, lighting & mood"}
                    </p>
                    <span className="nexa-badge nexa-badge-cyan">5s · 16:9</span>
                  </div>

                  {error && (
                    <p role="alert" className="mt-3 rounded-xl border border-rose-400/20 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">
                      {error}
                    </p>
                  )}

                  <button
                    type="submit"
                    disabled={jobState === "submitting" || jobState === "processing"}
                    className="nexa-button mt-4"
                  >
                    {jobState === "submitting" ? (
                      <><span className="nexa-spinner" /> Submitting…</>
                    ) : jobState === "processing" ? (
                      <><span className="nexa-spinner" /> Generating…</>
                    ) : (
                      <>✦ Generate Video <span>→</span></>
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
                  <span className="nexa-pulse-glow flex h-10 w-10 items-center justify-center rounded-xl bg-violet-500/15 text-lg text-violet-300">✦</span>
                  <div>
                    <p className="text-sm font-semibold text-white">Creating your video…</p>
                    <p className="text-xs text-slate-500">Job {job.job_id.slice(0, 8)} · {job.type.replace("_", " ")}</p>
                  </div>
                </div>
                <span className="nexa-badge nexa-badge-violet">{job.progress ?? 0}%</span>
              </div>
              <div className="nexa-progress mt-4">
                <div className="nexa-progress-bar" style={{ width: `${Math.max(5, job.progress ?? 0)}%` }} />
              </div>
              <p className="mt-3 text-xs text-slate-500">
                Status: <span className="font-medium text-slate-300">{job.status}</span> · This usually takes 30–90 seconds
              </p>
            </section>
          )}

          {/* ── Result ────────────────────────────── */}
          {jobState === "completed" && video && videoUrl && (
            <section className="nexa-card nexa-fade-up mt-6 overflow-hidden">
              <div className="flex items-center justify-between border-b border-white/5 px-6 py-4">
                <div className="flex items-center gap-3">
                  <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/15 text-lg text-emerald-300">✓</span>
                  <div>
                    <p className="text-sm font-semibold text-white">Video Generated</p>
                    <p className="text-xs text-slate-500">{video.duration}s · {video.aspect_ratio} · {video.provider_used}</p>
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
              <div className="flex items-center gap-3">
                <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/15 text-lg text-emerald-300">✓</span>
                <div>
                  <p className="text-sm font-semibold text-white">Generation complete!</p>
                  <p className="text-xs text-slate-500">The video file is being processed and will appear in your library shortly.</p>
                </div>
              </div>
            </section>
          )}

          {/* ── Library ───────────────────────────── */}
          <section className="mt-10">
            <div className="flex items-center justify-between">
              <div>
                <h2 className="text-xl font-bold tracking-tight">Your Library</h2>
                <p className="mt-1 text-sm text-slate-400">All your generated videos in one place.</p>
              </div>
              <span className="nexa-badge nexa-badge-slate">{videos.length} videos</span>
            </div>

            {videos.length === 0 ? (
              <div className="nexa-card mt-5 flex flex-col items-center justify-center gap-3 px-6 py-16 text-center">
                <span className="flex h-16 w-16 items-center justify-center rounded-3xl bg-violet-500/10 text-3xl text-violet-300/60">▤</span>
                <p className="text-sm font-medium text-slate-300">No videos yet</p>
                <p className="max-w-sm text-xs text-slate-500">Generate your first video above and it will appear here in your library.</p>
              </div>
            ) : (
              <div className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
                {videos.map((v) => {
                  const url = resolveMediaUrl(v.video_url);
                  return (
                    <div key={v.id} className="nexa-card nexa-card-hover overflow-hidden">
                      <div className="relative aspect-video bg-black">
                        <video
                          src={url}
                          poster={resolveMediaUrl(v.poster_url)}
                          className="h-full w-full object-cover"
                          preload="metadata"
                        />
                        <span className="nexa-badge nexa-badge-cyan absolute left-2 top-2">{v.duration}s</span>
                      </div>
                      <div className="p-4">
                        <p className="line-clamp-2 text-sm text-slate-300">“{v.prompt}”</p>
                        <div className="mt-3 flex items-center justify-between">
                          <span className="text-[.68rem] text-slate-500">{new Date(v.created_at).toLocaleDateString()}</span>
                          {url && (
                            <a href={url} download className="nexa-button-ghost px-3 py-1.5 text-xs">
                              <span>↓</span> Download
                            </a>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </section>

          <footer className="mt-12 border-t border-white/5 pt-6 pb-4 text-center text-xs text-slate-600">
            © {new Date().getFullYear()} NEXA · Creative intelligence
          </footer>
        </div>
      </div>
    </main>
  );
}