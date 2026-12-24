"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";

import { VideoCard } from "@/components/VideoCard";
import { useWorkspace } from "@/components/WorkspaceContext";
import { ApiError } from "@/lib/api";
import {
  addProjectSegment,
  createProject,
  deleteProject,
  extendVideo,
  fetchGenerationHistory,
  fetchOrchestratorModels,
  GenerationHistoryResponse,
  getAvailabilityDisplay,
  getProjectDetail,
  listProjects,
  mergeProjectClips,
  ModelCatalogEntry,
  ProjectItem,
  ProjectSegment,
  removeProjectSegment,
  reorderProjectSegments,
  trimVideo,
} from "@/lib/orchestrator";
import { AspectRatioOption } from "@/lib/preferences";
import {
  importVideo,
  listVideos,
  resolveMediaUrl,
  VideoItem,
  VideoSortOption,
} from "@/lib/video";

const PAGE_LIMIT = 12;

type ModalTab = "preview" | "extend" | "trim" | "history";

function LibraryContent() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { token, setVideosCount, logout } = useWorkspace();

  const [videos, setVideos] = useState<VideoItem[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [sort, setSort] = useState<VideoSortOption>("newest");
  const [search, setSearch] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  // Projects & merge timeline
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [activeProjectId, setActiveProjectId] = useState<string>("");
  const [projectSegments, setProjectSegments] = useState<ProjectSegment[]>([]);
  const [newProjectName, setNewProjectName] = useState("");
  const [mergeMode, setMergeMode] = useState(false);
  const [mergeSelection, setMergeSelection] = useState<string[]>([]);
  const [mergeTitle, setMergeTitle] = useState("");
  const [mergeAspect, setMergeAspect] = useState<AspectRatioOption>("16:9");
  const [mergeRes, setMergeRes] = useState<"480p" | "720p" | "1080p">("720p");
  const [merging, setMerging] = useState(false);

  // Preview / Edit / Extend / History modal state
  const [selected, setSelected] = useState<VideoItem | null>(null);
  const [modalTab, setModalTab] = useState<ModalTab>("preview");
  const [models, setModels] = useState<ModelCatalogEntry[]>([]);
  const [history, setHistory] = useState<GenerationHistoryResponse | null>(null);
  const [actionBusy, setActionBusy] = useState(false);
  const [actionError, setActionError] = useState("");
  const [actionNote, setActionNote] = useState("");
  const [lastRefFrame, setLastRefFrame] = useState<string | null>(null);
  const [lastLineage, setLastLineage] = useState<string>("");

  // Extend form
  const [extendPrompt, setExtendPrompt] = useState("");
  const [extendModel, setExtendModel] = useState("local-ffmpeg/zoompan-v1");
  const [extendAutoSwitch, setExtendAutoSwitch] = useState(true);
  const [extendRes, setExtendRes] = useState<"480p" | "720p" | "1080p">("720p");
  const [extendDur, setExtendDur] = useState(5);

  // Trim form (seconds for user ergonomics)
  const [trimStartSec, setTrimStartSec] = useState("0");
  const [trimEndSec, setTrimEndSec] = useState("3");

  // Import modal state
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importPrompt, setImportPrompt] = useState("");
  const [importAspect, setImportAspect] = useState<AspectRatioOption>("16:9");
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState("");

  useEffect(() => {
    if (searchParams.get("import") === "1") {
      setImportOpen(true);
    }
  }, [searchParams]);

  const loadVideos = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const res = await listVideos(token, page, PAGE_LIMIT, sort);
      const count = res.pagination?.total ?? res.data.length;
      setVideos(res.data);
      setTotal(count);
      setVideosCount(count);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        logout();
        return;
      }
      setError(err instanceof ApiError ? err.message : "Failed to load your video library.");
    } finally {
      setLoading(false);
    }
  }, [token, page, sort, setVideosCount, logout]);

  const loadProjectTimeline = useCallback(
    async (pid: string) => {
      if (!pid) {
        setProjectSegments([]);
        return;
      }
      try {
        const detail = await getProjectDetail(token, pid);
        setProjectSegments(detail.segments);
      } catch {
        setProjectSegments([]);
      }
    },
    [token]
  );

  useEffect(() => {
    loadVideos();
    listProjects(token)
      .then((res) => setProjects(res.projects))
      .catch(() => undefined);
    fetchOrchestratorModels(token)
      .then((res) => setModels(res.models.filter((m) => !m.metadata.retired)))
      .catch(() => undefined);
  }, [loadVideos, token]);

  useEffect(() => {
    loadProjectTimeline(activeProjectId);
  }, [activeProjectId, loadProjectTimeline]);

  function openVideoModal(v: VideoItem) {
    setSelected(v);
    setModalTab("preview");
    setActionError("");
    setActionNote("");
    setLastRefFrame(null);
    setLastLineage("");
    setHistory(null);
    setExtendPrompt(v.prompt || "");
    const durSec = v.duration ? Math.max(1, Math.round(v.duration / (v.duration >= 100 ? 1000 : 1))) : 5;
    setTrimStartSec("0");
    setTrimEndSec(String(Math.max(1, Math.min(durSec, 3))));
    if (v.job_id) {
      fetchGenerationHistory(token, v.job_id)
        .then(setHistory)
        .catch(() => undefined);
    }
  }

  function flashNotice(msg: string) {
    setNotice(msg);
    setTimeout(() => setNotice(""), 6000);
  }

  async function handleCreateProject(e: React.FormEvent) {
    e.preventDefault();
    if (!newProjectName.trim()) return;
    try {
      const p = await createProject(token, { name: newProjectName.trim() });
      setProjects((prev) => [p, ...prev]);
      setActiveProjectId(p.id);
      setNewProjectName("");
      flashNotice(`Project "${p.name}" created.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to create project.");
    }
  }

  function toggleMergeSelect(videoId: string) {
    setMergeSelection((prev) =>
      prev.includes(videoId) ? prev.filter((id) => id !== videoId) : [...prev, videoId]
    );
  }

  async function handleMerge() {
    if (mergeSelection.length < 2) {
      setError("Select at least 2 videos to merge.");
      return;
    }
    setMerging(true);
    setError("");
    try {
      const res = await mergeProjectClips(token, activeProjectId || "default", {
        video_ids: mergeSelection,
        title: mergeTitle.trim() || undefined,
        aspect_ratio: mergeAspect,
        resolution: mergeRes,
      });
      setMergeSelection([]);
      setMergeTitle("");
      setMergeMode(false);
      flashNotice(`Merged ${res.prompt} saved to your Library via FFmpeg.`);
      setPage(1);
      await loadVideos();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "FFmpeg merge failed.");
    } finally {
      setMerging(false);
    }
  }

  async function handleExtendSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setActionBusy(true);
    setActionError("");
    setActionNote("");
    try {
      const res = await extendVideo(token, selected.id, {
        prompt: extendPrompt.trim(),
        model_id: extendModel,
        auto_switch: extendAutoSwitch,
        duration_sec: extendDur,
        resolution: extendRes,
      });
      setActionNote(res.continuity_note || "Continuation segment merged via FFmpeg.");
      setLastRefFrame(res.reference_frame ? resolveMediaUrl(res.reference_frame) ?? null : null);
      setLastLineage(
        res.previous_model ? `${res.previous_model} → ${res.provider_used}` : res.provider_used
      );
      flashNotice(`Extended video created using ${res.provider_used}.`);
      await loadVideos();
      if (activeProjectId) await loadProjectTimeline(activeProjectId);
      setSelected({
        id: res.id,
        job_id: res.job_id,
        video_url: res.video_url,
        poster_url: res.poster_url,
        duration: res.duration,
        aspect_ratio: res.aspect_ratio,
        provider_used: res.provider_used,
        prompt: res.prompt,
        created_at: res.created_at,
      });
      setModalTab("preview");
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Failed to extend video.");
    } finally {
      setActionBusy(false);
    }
  }

  async function handleTrimSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    const startMS = Math.max(0, Math.round(parseFloat(trimStartSec || "0") * 1000));
    const endMS = Math.round(parseFloat(trimEndSec || "0") * 1000);
    if (!Number.isFinite(startMS) || !Number.isFinite(endMS) || endMS <= startMS) {
      setActionError("End time must be greater than start time.");
      return;
    }
    setActionBusy(true);
    setActionError("");
    setActionNote("");
    try {
      const res = await trimVideo(token, selected.id, startMS, endMS);
      flashNotice("Trimmed clip saved to your Library via FFmpeg.");
      await loadVideos();
      setSelected({
        id: res.id,
        job_id: res.job_id,
        video_url: res.video_url,
        poster_url: res.poster_url,
        duration: res.duration,
        aspect_ratio: res.aspect_ratio,
        provider_used: res.provider_used,
        prompt: res.prompt,
        created_at: res.created_at,
      });
      setModalTab("preview");
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Trim failed.");
    } finally {
      setActionBusy(false);
    }
  }

  async function handleAddToProject() {
    if (!selected || !activeProjectId) return;
    try {
      await addProjectSegment(token, activeProjectId, selected.id);
      setActionNote("Added to selected project timeline.");
      await loadProjectTimeline(activeProjectId);
    } catch (err) {
      setActionError(err instanceof ApiError ? err.message : "Failed to add to project.");
    }
  }

  async function handleMoveSegment(index: number, delta: -1 | 1) {
    if (!activeProjectId) return;
    const nextIdx = index + delta;
    if (nextIdx < 0 || nextIdx >= projectSegments.length) return;
    const reordered = [...projectSegments];
    const [moved] = reordered.splice(index, 1);
    reordered.splice(nextIdx, 0, moved);
    setProjectSegments(reordered);
    try {
      await reorderProjectSegments(
        token,
        activeProjectId,
        reordered.map((s) => s.id)
      );
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to reorder timeline.");
      await loadProjectTimeline(activeProjectId);
    }
  }

  async function handleRemoveSegment(segmentId: string) {
    if (!activeProjectId) return;
    try {
      await removeProjectSegment(token, activeProjectId, segmentId);
      setProjectSegments((prev) => prev.filter((s) => s.id !== segmentId));
      flashNotice("Segment removed from project timeline.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to remove segment.");
    }
  }

  async function handleDeleteActiveProject() {
    if (!activeProjectId) return;
    try {
      await deleteProject(token, activeProjectId);
      setProjects((prev) => prev.filter((p) => p.id !== activeProjectId));
      setActiveProjectId("");
      setProjectSegments([]);
      flashNotice("Project deleted (video clips preserved in Library).");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to delete project.");
    }
  }

  async function handleMergeTimeline() {
    if (!activeProjectId || projectSegments.length < 2) return;
    setMerging(true);
    setError("");
    try {
      const projName = projects.find((p) => p.id === activeProjectId)?.name || "Timeline";
      const res = await mergeProjectClips(token, activeProjectId, {
        video_ids: projectSegments.map((s) => s.video_id),
        title: `${projName} (merged timeline)`,
        aspect_ratio: mergeAspect,
        resolution: mergeRes,
      });
      flashNotice(`Merged timeline "${res.prompt}" saved to Library via FFmpeg.`);
      await loadVideos();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Failed to merge project timeline.");
    } finally {
      setMerging(false);
    }
  }

  function closeImportModal() {
    setImportOpen(false);
    setImportError("");
    if (searchParams.get("import") === "1") {
      router.replace("/dashboard/library");
    }
  }

  async function handleImportSubmit(e: React.FormEvent) {
    e.preventDefault();
    setImportError("");
    if (!importFile) {
      setImportError("Please select an MP4, WebM, or MOV video file.");
      return;
    }
    if (importFile.size > 100 * 1024 * 1024) {
      setImportError("Video file must be 100 MB or smaller.");
      return;
    }
    setImporting(true);
    try {
      await importVideo(token, importFile, importPrompt, importAspect, "google-flow");
      setImportFile(null);
      setImportPrompt("");
      flashNotice("Imported video saved to your Library (0 credits used).");
      closeImportModal();
      setPage(1);
      await loadVideos();
    } catch (err) {
      setImportError(err instanceof ApiError ? err.message : "Failed to import video.");
    } finally {
      setImporting(false);
    }
  }

  const filteredVideos = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return videos;
    return videos.filter(
      (v) =>
        v.prompt?.toLowerCase().includes(q) ||
        v.title?.toLowerCase().includes(q) ||
        v.provider_used?.toLowerCase().includes(q)
    );
  }, [videos, search]);

  const totalPages = Math.max(1, Math.ceil(total / PAGE_LIMIT));
  const selectedUrl = selected ? resolveMediaUrl(selected.video_url) : undefined;
  const selectedDurationSec = selected?.duration
    ? Number((selected.duration >= 100 ? selected.duration / 1000 : selected.duration).toFixed(1))
    : undefined;
  const extendableModels = useMemo(
    () =>
      models.filter((m) =>
        m.capabilities.operations.includes("video_extension") ||
        m.capabilities.operations.includes("image_to_video")
      ),
    [models]
  );

  return (
    <div className="mt-8 space-y-6 nexa-fade-up">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">Unified Video Workspace</h2>
          <p className="mt-1 text-sm text-slate-400">
            Preview, trim, merge clips with FFmpeg, continue across models, and inspect switching history.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="nexa-badge nexa-badge-cyan">{total} clips</span>
          <button
            type="button"
            onClick={() => {
              setMergeMode((prev) => !prev);
              setMergeSelection([]);
            }}
            className={mergeMode ? "nexa-button-primary" : "nexa-button-ghost"}
          >
            {mergeMode ? "✕ Exit Merge" : "⊞ Merge Timeline"}
          </button>
          <button
            type="button"
            onClick={() => {
              setImportError("");
              setImportOpen(true);
            }}
            className="nexa-button-ghost"
          >
            ↑ Import MP4
          </button>
          <Link href="/dashboard" className="nexa-button-primary">
            ✦ New Video
          </Link>
        </div>
      </div>

      {notice && (
        <div className="rounded-xl border border-emerald-400/25 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200">
          ✓ {notice}
        </div>
      )}

      {/* Projects bar */}
      <div className="nexa-card flex flex-wrap items-center gap-3 p-4">
        <select
          id="active-project-select"
          name="active_project"
          value={activeProjectId}
          onChange={(e) => setActiveProjectId(e.target.value)}
          className="nexa-select w-56 text-xs"
          aria-label="Active project"
        >
          <option value="">All Library Clips (no project)</option>
          {projects.map((p) => (
            <option key={p.id} value={p.id}>
              Project: {p.name}
            </option>
          ))}
        </select>
        <form onSubmit={handleCreateProject} className="flex flex-1 items-center gap-2 min-w-[14rem]">
          <input
            id="new-project-name"
            name="project_name"
            type="text"
            value={newProjectName}
            onChange={(e) => setNewProjectName(e.target.value)}
            placeholder="New project name…"
            aria-label="New project name"
            className="nexa-input text-xs"
          />
          <button type="submit" className="nexa-button-ghost shrink-0 text-xs">
            + Create
          </button>
        </form>
        {activeProjectId && (
          <button
            type="button"
            onClick={handleDeleteActiveProject}
            className="nexa-button-ghost shrink-0 text-xs text-rose-300 hover:border-rose-400/40"
          >
            Delete Project
          </button>
        )}
      </div>

      {/* Ordered Project Segment Timeline */}
      {activeProjectId && (
        <section className="nexa-card border-cyan-400/20 bg-cyan-500/[0.03] p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 className="text-sm font-bold text-white">
                Project Segment Timeline ({projectSegments.length} clips)
              </h3>
              <p className="text-xs text-slate-400">
                Reorder segments, inspect cross-model continuity lineage, or merge the entire sequence via FFmpeg.
              </p>
            </div>
            <button
              type="button"
              disabled={merging || projectSegments.length < 2}
              onClick={handleMergeTimeline}
              className="nexa-button-primary px-4 py-1.5 text-xs disabled:opacity-40"
            >
              {merging ? "Merging…" : "Merge Entire Timeline (FFmpeg) →"}
            </button>
          </div>
          {projectSegments.length === 0 ? (
            <p className="mt-3 text-xs text-slate-500">
              No segments yet. Open any clip below and click <strong className="text-slate-300">+ Project</strong> to add it to this timeline.
            </p>
          ) : (
            <div className="mt-3 flex gap-3 overflow-x-auto pb-2">
              {projectSegments.map((seg, idx) => (
                <div
                  key={seg.id}
                  className="flex w-56 shrink-0 flex-col rounded-xl border border-white/10 bg-[#121629] p-2.5"
                >
                  <div className="relative aspect-video overflow-hidden rounded-lg bg-black">
                    {seg.poster_url ? (
                      <img
                        src={resolveMediaUrl(seg.poster_url)}
                        alt={seg.prompt}
                        className="h-full w-full object-cover"
                      />
                    ) : (
                      <video src={resolveMediaUrl(seg.video_url)} className="h-full w-full object-cover" preload="metadata" />
                    )}
                    <span className="absolute left-1.5 top-1.5 rounded-full bg-violet-600/90 px-2 py-0.5 text-[10px] font-bold text-white">
                      #{idx + 1}
                    </span>
                    {seg.parent_video_id && (
                      <span className="absolute bottom-1.5 left-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[9px] text-cyan-200">
                        ↳ Continued
                      </span>
                    )}
                  </div>
                  <p className="mt-2 line-clamp-2 text-[11px] text-slate-200">{seg.prompt || "Clip"}</p>
                  <p className="mt-0.5 truncate text-[10px] text-slate-500">{seg.model_id || seg.provider_used}</p>
                  {seg.continuity_note && (
                    <p className="mt-1 line-clamp-2 text-[9px] text-amber-200/80">{seg.continuity_note}</p>
                  )}
                  <div className="mt-2 flex items-center justify-between gap-1 border-t border-white/[0.06] pt-2">
                    <div className="flex gap-1">
                      <button
                        type="button"
                        disabled={idx === 0}
                        onClick={() => handleMoveSegment(idx, -1)}
                        className="rounded bg-white/10 px-1.5 py-0.5 text-[10px] text-slate-200 disabled:opacity-30"
                        aria-label="Move segment left"
                      >
                        ←
                      </button>
                      <button
                        type="button"
                        disabled={idx === projectSegments.length - 1}
                        onClick={() => handleMoveSegment(idx, 1)}
                        className="rounded bg-white/10 px-1.5 py-0.5 text-[10px] text-slate-200 disabled:opacity-30"
                        aria-label="Move segment right"
                      >
                        →
                      </button>
                    </div>
                    <button
                      type="button"
                      onClick={() => handleRemoveSegment(seg.id)}
                      className="rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] text-rose-300 hover:bg-rose-500/30"
                      aria-label="Remove segment"
                    >
                      ✕
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {/* Merge timeline panel */}
      {mergeMode && (
        <div className="nexa-card border-violet-400/30 bg-violet-500/[0.06] p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <p className="text-sm font-semibold text-white">
                FFmpeg Clip Merger ({mergeSelection.length} selected)
              </p>
              <p className="text-xs text-slate-400">
                Click videos below in the exact playback order you want to concatenate.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="text"
                value={mergeTitle}
                onChange={(e) => setMergeTitle(e.target.value)}
                placeholder="Merged title (optional)"
                className="nexa-input w-44 text-xs"
              />
              <select
                value={mergeAspect}
                onChange={(e) => setMergeAspect(e.target.value as AspectRatioOption)}
                className="nexa-select w-24 text-xs"
              >
                <option value="16:9">16:9</option>
                <option value="9:16">9:16</option>
                <option value="1:1">1:1</option>
              </select>
              <select
                value={mergeRes}
                onChange={(e) => setMergeRes(e.target.value as "480p" | "720p" | "1080p")}
                className="nexa-select w-24 text-xs"
              >
                <option value="480p">480p</option>
                <option value="720p">720p</option>
                <option value="1080p">1080p</option>
              </select>
              <button
                type="button"
                disabled={merging || mergeSelection.length < 2}
                onClick={handleMerge}
                className="nexa-button-primary px-4 py-1.5 text-xs disabled:opacity-40"
              >
                {merging ? "Merging…" : "Merge Clips →"}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Search / sort bar */}
      <div className="nexa-card flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex-1">
          <input
            id="library-search"
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search prompts, titles, or providers…"
            className="nexa-input text-sm"
          />
        </div>
        <div className="flex items-center gap-3">
          <select
            id="library-sort"
            value={sort}
            onChange={(e) => {
              setSort(e.target.value as VideoSortOption);
              setPage(1);
            }}
            className="nexa-select w-44 text-sm"
          >
            <option value="newest">Newest first</option>
            <option value="oldest">Oldest first</option>
            <option value="duration">Longest duration</option>
          </select>
          <button type="button" onClick={loadVideos} disabled={loading} className="nexa-button-ghost shrink-0">
            ↻ Refresh
          </button>
        </div>
      </div>

      {error && (
        <p role="alert" className="rounded-xl border border-rose-400/20 bg-rose-500/10 px-4 py-3 text-sm text-rose-200">
          {error}
        </p>
      )}

      {loading ? (
        <div className="nexa-card flex flex-col items-center justify-center gap-3 py-20">
          <div className="nexa-spinner h-7 w-7" />
          <p className="text-sm text-slate-400">Loading workspace…</p>
        </div>
      ) : filteredVideos.length === 0 ? (
        <div className="nexa-card flex flex-col items-center justify-center gap-3 px-6 py-20 text-center">
          <span className="flex h-16 w-16 items-center justify-center rounded-3xl bg-violet-500/10 text-3xl text-violet-300/60">
            ▤
          </span>
          <p className="text-base font-medium text-slate-200">No videos yet</p>
          <Link href="/dashboard" className="nexa-button-primary mt-2">
            ✦ Create your first video
          </Link>
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {filteredVideos.map((v) => {
              const mergeIdx = mergeSelection.indexOf(v.id);
              return (
                <div
                  key={v.id}
                  className={`relative rounded-2xl transition ${
                    mergeMode && mergeIdx >= 0 ? "ring-2 ring-violet-400" : ""
                  }`}
                >
                  {mergeMode && mergeIdx >= 0 && (
                    <span className="pointer-events-none absolute left-3 top-3 z-20 rounded-full bg-violet-600 px-2.5 py-0.5 text-xs font-bold text-white shadow-lg">
                      #{mergeIdx + 1}
                    </span>
                  )}
                  <VideoCard
                    video={v}
                    onSelect={mergeMode ? (item) => toggleMergeSelect(item.id) : openVideoModal}
                  />
                </div>
              );
            })}
          </div>

          {totalPages > 1 && (
            <div className="flex items-center justify-between border-t border-white/5 pt-4">
              <p className="text-xs text-slate-500">
                Page {page} of {totalPages} · {total} videos
              </p>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  className="nexa-button-ghost disabled:opacity-40"
                >
                  ← Previous
                </button>
                <button
                  type="button"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                  className="nexa-button-ghost disabled:opacity-40"
                >
                  Next →
                </button>
              </div>
            </div>
          )}
        </>
      )}

      {/* Import MP4 modal (portaled to body to escape .nexa-fade-up transform) */}
      {importOpen &&
        typeof document !== "undefined" &&
        createPortal(
          <div
            className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
            role="dialog"
            aria-modal="true"
            onClick={closeImportModal}
          >
            <form
              onSubmit={handleImportSubmit}
              onClick={(e) => e.stopPropagation()}
              className="nexa-card w-full max-w-lg bg-[#141726] p-6"
            >
              <div className="flex items-start justify-between gap-3 border-b border-white/10 pb-4">
                <div>
                  <h3 className="text-base font-bold text-white">Import Video</h3>
                  <p className="mt-1 text-xs text-slate-400">
                    Save an MP4/WebM/MOV into your NEXA workspace. Uses 0 credits.
                  </p>
                </div>
                <button type="button" onClick={closeImportModal} className="nexa-button-ghost px-2.5 py-1 text-xs">
                  ✕
                </button>
              </div>
              <div className="mt-5 space-y-4">
                <input
                  id="import-file"
                  name="import_file"
                  type="file"
                  accept="video/mp4,video/webm,video/quicktime,.mp4,.webm,.mov"
                  onChange={(e) => {
                    setImportFile(e.target.files?.[0] ?? null);
                    setImportError("");
                  }}
                  aria-label="Choose video file"
                  className="nexa-input text-xs"
                />
                <textarea
                  id="import-prompt"
                  name="import_prompt"
                  rows={3}
                  value={importPrompt}
                  onChange={(e) => setImportPrompt(e.target.value)}
                  placeholder="Prompt / description (optional)"
                  aria-label="Import prompt"
                  className="nexa-textarea min-h-[5rem] text-sm"
                />
                <select
                  id="import-aspect"
                  name="import_aspect"
                  value={importAspect}
                  onChange={(e) => setImportAspect(e.target.value as AspectRatioOption)}
                  aria-label="Import aspect ratio"
                  className="nexa-select text-sm"
                >
                  <option value="16:9">16:9 Landscape</option>
                  <option value="9:16">9:16 Portrait</option>
                  <option value="1:1">1:1 Square</option>
                </select>
                {importError && <p className="text-xs text-rose-300">{importError}</p>}
              </div>
              <div className="mt-6 flex justify-end gap-2">
                <button type="button" onClick={closeImportModal} className="nexa-button-ghost">
                  Cancel
                </button>
                <button type="submit" disabled={importing} className="nexa-button-primary">
                  {importing ? "Importing…" : "↑ Import to Library"}
                </button>
              </div>
            </form>
          </div>,
          document.body
        )}

      {/* Enhanced Video Workspace Modal (portaled to body to escape .nexa-fade-up transform) */}
      {selected &&
        selectedUrl &&
        typeof document !== "undefined" &&
        createPortal(
          <div
            className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
            role="dialog"
            aria-modal="true"
            onClick={() => setSelected(null)}
          >
            <div
              className="nexa-card max-h-[90vh] w-full max-w-4xl overflow-y-auto bg-[#0e1122]"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 px-5 py-4">
                <div className="min-w-0 pr-4">
                  <h3 className="truncate text-sm font-semibold text-white">
                    {selected.provider_used || "Generated Video"}
                  </h3>
                  <p className="truncate text-xs text-slate-400">“{selected.prompt}”</p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  {activeProjectId && (
                    <button type="button" onClick={handleAddToProject} className="nexa-button-ghost text-xs">
                      + Project
                    </button>
                  )}
                  <a href={selectedUrl} download className="nexa-button-primary text-xs">
                    ↓ Download
                  </a>
                  <button type="button" onClick={() => setSelected(null)} className="nexa-button-ghost text-xs">
                    ✕
                  </button>
                </div>
              </div>

              {/* Action Tabs */}
              <div className="flex flex-wrap gap-1 border-b border-white/[0.06] px-5 pt-3">
                {(["preview", "extend", "trim", "history"] as ModalTab[]).map((tab) => (
                  <button
                    key={tab}
                    type="button"
                    onClick={() => {
                      setModalTab(tab);
                      setActionError("");
                    }}
                    className={`rounded-t-lg px-4 py-2 text-xs font-semibold capitalize transition ${
                      modalTab === tab
                        ? "border-b-2 border-violet-400 bg-white/[0.05] text-white"
                        : "text-slate-400 hover:text-white"
                    }`}
                  >
                    {tab === "extend" ? "Continue / Extend" : tab === "trim" ? "Trim (FFmpeg)" : tab}
                  </button>
                ))}
              </div>

              <div className="p-5">
                {actionNote && (
                  <div className="mb-3 rounded-xl border border-emerald-400/20 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-200">
                    <p>{actionNote}</p>
                    {(lastRefFrame || lastLineage) && (
                      <div className="mt-2 flex flex-wrap items-center gap-3">
                        {lastRefFrame && (
                          <img
                            src={lastRefFrame}
                            alt="Extracted reference frame"
                            className="h-14 w-24 rounded-lg border border-white/15 object-cover"
                          />
                        )}
                        {lastLineage && (
                          <span className="nexa-badge nexa-badge-cyan text-[10px]">
                            Lineage: {lastLineage}
                          </span>
                        )}
                      </div>
                    )}
                  </div>
                )}
                {actionError && (
                  <p className="mb-3 rounded-xl border border-rose-400/20 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
                    {actionError}
                  </p>
                )}

                {modalTab === "preview" && (
                  <video
                    src={selectedUrl}
                    poster={resolveMediaUrl(selected.poster_url || selected.thumb_url)}
                    controls
                    autoPlay
                    className="max-h-[65vh] w-full rounded-xl bg-black"
                  />
                )}

                {modalTab === "extend" && (
                  <form onSubmit={handleExtendSubmit} className="space-y-4">
                    <p className="rounded-xl border border-amber-400/20 bg-amber-500/10 px-3 py-2 text-xs text-amber-100">
                      Cross-model continuation extracts the final frame of this clip, generates the
                      next segment using a compatible free model, and merges both segments with FFmpeg.
                      Different models do not share internal motion/character state.
                    </p>
                    <label className="block" htmlFor="extend-prompt">
                      <span className="nexa-section-title block pb-1.5">Continuation Prompt</span>
                      <textarea
                        id="extend-prompt"
                        name="extend_prompt"
                        rows={3}
                        value={extendPrompt}
                        onChange={(e) => setExtendPrompt(e.target.value)}
                        className="nexa-textarea text-sm"
                      />
                    </label>
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                      <label className="block" htmlFor="extend-model">
                        <span className="nexa-section-title block pb-1.5">Next Model</span>
                        <select
                          id="extend-model"
                          name="extend_model"
                          value={extendModel}
                          onChange={(e) => setExtendModel(e.target.value)}
                          className="nexa-select text-xs"
                        >
                          {extendableModels.map((m) => {
                            const disp = getAvailabilityDisplay(m.availability.status, m.metadata.retired);
                            return (
                              <option key={m.metadata.id} value={m.metadata.id}>
                                {m.metadata.display_name} — {disp.label}
                              </option>
                            );
                          })}
                        </select>
                      </label>
                      <label className="block" htmlFor="extend-duration">
                        <span className="nexa-section-title block pb-1.5">Duration</span>
                        <select
                          id="extend-duration"
                          name="extend_duration"
                          value={extendDur}
                          onChange={(e) => setExtendDur(Number(e.target.value))}
                          className="nexa-select text-xs"
                        >
                          <option value={5}>5 seconds</option>
                          <option value={10}>10 seconds</option>
                        </select>
                      </label>
                      <label className="block" htmlFor="extend-resolution">
                        <span className="nexa-section-title block pb-1.5">Resolution</span>
                        <select
                          id="extend-resolution"
                          name="extend_resolution"
                          value={extendRes}
                          onChange={(e) => setExtendRes(e.target.value as "480p" | "720p" | "1080p")}
                          className="nexa-select text-xs"
                        >
                          <option value="480p">480p</option>
                          <option value="720p">720p</option>
                          <option value="1080p">1080p</option>
                        </select>
                      </label>
                    </div>
                    <label className="inline-flex items-center gap-2 text-xs text-slate-300" htmlFor="extend-auto-switch">
                      <input
                        id="extend-auto-switch"
                        name="extend_auto_switch"
                        type="checkbox"
                        checked={extendAutoSwitch}
                        onChange={(e) => setExtendAutoSwitch(e.target.checked)}
                        className="accent-violet-500"
                      />
                      Automatic free-only fallback if selected model cannot extend
                    </label>
                    <div className="flex justify-end">
                      <button type="submit" disabled={actionBusy} className="nexa-button-primary">
                        {actionBusy ? "Extending & Merging…" : "Generate Continuation →"}
                      </button>
                    </div>
                  </form>
                )}

                {modalTab === "trim" && (
                  <form onSubmit={handleTrimSubmit} className="space-y-4">
                    <p className="text-xs text-slate-400">
                      Real FFmpeg trim creates a new MP4 clip without modifying the original video
                      {selectedDurationSec ? ` (source length: ${selectedDurationSec}s)` : ""}.
                    </p>
                    <div className="grid grid-cols-2 gap-4">
                      <label className="block" htmlFor="trim-start">
                        <span className="nexa-section-title block pb-1.5">Start (seconds)</span>
                        <input
                          id="trim-start"
                          name="trim_start"
                          type="number"
                          step="0.1"
                          min="0"
                          {...(selectedDurationSec ? { max: selectedDurationSec } : {})}
                          value={trimStartSec}
                          onChange={(e) => setTrimStartSec(e.target.value)}
                          className="nexa-input text-sm"
                        />
                      </label>
                      <label className="block" htmlFor="trim-end">
                        <span className="nexa-section-title block pb-1.5">End (seconds)</span>
                        <input
                          id="trim-end"
                          name="trim_end"
                          type="number"
                          step="0.1"
                          min="0.1"
                          {...(selectedDurationSec ? { max: selectedDurationSec } : {})}
                          value={trimEndSec}
                          onChange={(e) => setTrimEndSec(e.target.value)}
                          className="nexa-input text-sm"
                        />
                      </label>
                    </div>
                    <div className="flex justify-end">
                      <button type="submit" disabled={actionBusy} className="nexa-button-primary">
                        {actionBusy ? "Trimming…" : "Trim & Save Copy →"}
                      </button>
                    </div>
                  </form>
                )}

                {modalTab === "history" && (
                  <div className="space-y-3 text-xs">
                    {!history || (history.attempts.length === 0 && history.switches.length === 0) ? (
                      <p className="text-slate-500">
                        No orchestration attempt or switch records for this clip yet.
                      </p>
                    ) : (
                      <>
                        {history.switches.map((s, i) => (
                          <div key={s.id || i} className="rounded-xl border border-amber-400/20 bg-amber-500/10 px-3 py-2 text-amber-100">
                            {s.from_model} → <strong>{s.to_model}</strong> · {s.reason}
                          </div>
                        ))}
                        {history.attempts.map((a, i) => (
                          <div key={a.id || i} className="flex items-center justify-between rounded-lg bg-white/[0.04] px-3 py-2 text-slate-300">
                            <span>
                              Attempt #{a.attempt_number}: <strong>{a.model_id}</strong>
                            </span>
                            <span className={a.status === "COMPLETED" ? "text-emerald-300" : "text-rose-300"}>
                              {a.status} {a.error_class ? `(${a.error_class})` : ""}
                            </span>
                          </div>
                        ))}
                      </>
                    )}
                  </div>
                )}
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}

export default function LibraryPage() {
  return (
    <Suspense
      fallback={
        <div className="nexa-card mt-8 flex flex-col items-center justify-center gap-3 py-20">
          <div className="nexa-spinner h-7 w-7" />
          <p className="text-sm text-slate-400">Loading workspace…</p>
        </div>
      }
    >
      <LibraryContent />
    </Suspense>
  );
}
