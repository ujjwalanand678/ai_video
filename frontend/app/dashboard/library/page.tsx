"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useMemo, useState } from "react";

import { VideoCard } from "@/components/VideoCard";
import { useWorkspace } from "@/components/WorkspaceContext";
import { ApiError } from "@/lib/api";
import { AspectRatioOption } from "@/lib/preferences";
import {
  importVideo,
  listVideos,
  resolveMediaUrl,
  VideoItem,
  VideoSortOption,
} from "@/lib/video";

const PAGE_LIMIT = 12;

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
  const [selected, setSelected] = useState<VideoItem | null>(null);

  // Import modal state (Google Flow companion workflow)
  const [importOpen, setImportOpen] = useState(false);
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importPrompt, setImportPrompt] = useState("");
  const [importAspect, setImportAspect] = useState<AspectRatioOption>("16:9");
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState("");
  const [importNotice, setImportNotice] = useState("");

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

  useEffect(() => {
    loadVideos();
  }, [loadVideos]);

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
      setImportNotice("Imported video saved to your Library (0 credits used).");
      closeImportModal();
      setPage(1);
      await loadVideos();
      setTimeout(() => setImportNotice(""), 5000);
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

  return (
    <div className="mt-8 space-y-6 nexa-fade-up">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">Video Library</h2>
          <p className="mt-1 text-sm text-slate-400">
            Browse, preview, import from Google Flow, sort, and download all your videos.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <span className="nexa-badge nexa-badge-cyan">{total} total</span>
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

      {importNotice && (
        <div className="rounded-xl border border-emerald-400/25 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200">
          ✓ {importNotice}
        </div>
      )}

      {/* Filters toolbar */}
      <div className="nexa-card flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex-1">
          <input
            id="library-search"
            name="search"
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search prompts, titles, or providers…"
            className="nexa-input text-sm"
            aria-label="Search library"
          />
        </div>
        <div className="flex items-center gap-3">
          <select
            id="library-sort"
            name="sort"
            value={sort}
            onChange={(e) => {
              setSort(e.target.value as VideoSortOption);
              setPage(1);
            }}
            className="nexa-select w-44 text-sm"
            aria-label="Sort videos"
          >
            <option value="newest">Newest first</option>
            <option value="oldest">Oldest first</option>
            <option value="duration">Longest duration</option>
          </select>
          <button
            type="button"
            onClick={loadVideos}
            disabled={loading}
            className="nexa-button-ghost shrink-0"
          >
            ↻ Refresh
          </button>
        </div>
      </div>

      {error && (
        <p
          role="alert"
          className="rounded-xl border border-rose-400/20 bg-rose-500/10 px-4 py-3 text-sm text-rose-200"
        >
          {error}
        </p>
      )}

      {loading ? (
        <div className="nexa-card flex flex-col items-center justify-center gap-3 py-20">
          <div className="nexa-spinner h-7 w-7" />
          <p className="text-sm text-slate-400">Loading library…</p>
        </div>
      ) : filteredVideos.length === 0 ? (
        <div className="nexa-card flex flex-col items-center justify-center gap-3 px-6 py-20 text-center">
          <span className="flex h-16 w-16 items-center justify-center rounded-3xl bg-violet-500/10 text-3xl text-violet-300/60">
            ▤
          </span>
          <p className="text-base font-medium text-slate-200">
            {search.trim() ? "No videos match your search" : "Your library is empty"}
          </p>
          <p className="max-w-sm text-xs text-slate-500">
            {search.trim()
              ? "Try a different keyword or clear the search box."
              : "Create a video or import an MP4 downloaded from Google Flow."}
          </p>
          {search.trim() ? (
            <button
              type="button"
              onClick={() => setSearch("")}
              className="nexa-button-ghost mt-2"
            >
              Clear search
            </button>
          ) : (
            <div className="mt-2 flex flex-wrap justify-center gap-2">
              <button
                type="button"
                onClick={() => setImportOpen(true)}
                className="nexa-button-ghost"
              >
                ↑ Import MP4
              </button>
              <Link href="/dashboard" className="nexa-button-primary">
                ✦ Create your first video
              </Link>
            </div>
          )}
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {filteredVideos.map((v) => (
              <VideoCard key={v.id} video={v} onSelect={setSelected} />
            ))}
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
                  className="nexa-button-ghost disabled:cursor-not-allowed disabled:opacity-40"
                >
                  ← Previous
                </button>
                <button
                  type="button"
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                  className="nexa-button-ghost disabled:cursor-not-allowed disabled:opacity-40"
                >
                  Next →
                </button>
              </div>
            </div>
          )}
        </>
      )}

      {/* Import MP4 modal */}
      {importOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
          role="dialog"
          aria-modal="true"
          aria-label="Import video into Library"
          onClick={closeImportModal}
        >
          <form
            onSubmit={handleImportSubmit}
            onClick={(e) => e.stopPropagation()}
            className="nexa-card w-full max-w-lg bg-[#141726] p-6"
          >
            <div className="flex items-start justify-between gap-3 border-b border-white/10 pb-4">
              <div>
                <h3 className="text-base font-bold text-white">Import Video (Google Flow)</h3>
                <p className="mt-1 text-xs text-slate-400">
                  Save an MP4/WebM/MOV you generated in{" "}
                  <a
                    href="https://flow.google"
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-cyan-300 underline underline-offset-2"
                  >
                    Google Flow
                  </a>{" "}
                  into your NEXA Library. Uses <strong className="text-emerald-300">0 credits</strong>.
                </p>
              </div>
              <button
                type="button"
                onClick={closeImportModal}
                className="nexa-button-ghost px-2.5 py-1 text-xs"
                aria-label="Close import modal"
              >
                ✕
              </button>
            </div>

            <div className="mt-5 space-y-4">
              <div>
                <label htmlFor="import-video-file" className="nexa-section-title block pb-1.5">
                  Video file
                </label>
                <input
                  id="import-video-file"
                  name="file"
                  type="file"
                  accept="video/mp4,video/webm,video/quicktime,.mp4,.webm,.mov"
                  onChange={(e) => {
                    setImportFile(e.target.files?.[0] ?? null);
                    setImportError("");
                  }}
                  className="nexa-input text-xs file:mr-3 file:rounded-lg file:border-0 file:bg-violet-500/20 file:px-3 file:py-1.5 file:text-xs file:font-semibold file:text-violet-200 hover:file:bg-violet-500/30"
                />
                {importFile && (
                  <p className="mt-1.5 text-[11px] text-slate-400">
                    Selected: {importFile.name} ({(importFile.size / (1024 * 1024)).toFixed(2)} MB)
                  </p>
                )}
              </div>

              <div>
                <label htmlFor="import-video-prompt" className="nexa-section-title block pb-1.5">
                  Prompt / description <span className="normal-case text-slate-600">(optional)</span>
                </label>
                <textarea
                  id="import-video-prompt"
                  name="prompt"
                  rows={3}
                  value={importPrompt}
                  onChange={(e) => setImportPrompt(e.target.value)}
                  placeholder="Paste the prompt you used in Google Flow…"
                  className="nexa-textarea min-h-[5rem] text-sm"
                />
              </div>

              <div>
                <label htmlFor="import-video-aspect" className="nexa-section-title block pb-1.5">
                  Aspect ratio
                </label>
                <select
                  id="import-video-aspect"
                  name="aspect_ratio"
                  value={importAspect}
                  onChange={(e) => setImportAspect(e.target.value as AspectRatioOption)}
                  className="nexa-select text-sm"
                >
                  <option value="16:9">16:9 Landscape</option>
                  <option value="9:16">9:16 Portrait</option>
                  <option value="1:1">1:1 Square</option>
                </select>
              </div>

              {importError && (
                <p
                  role="alert"
                  className="rounded-xl border border-rose-400/20 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
                >
                  {importError}
                </p>
              )}
            </div>

            <div className="mt-6 flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={closeImportModal}
                disabled={importing}
                className="nexa-button-ghost"
              >
                Cancel
              </button>
              <button type="submit" disabled={importing} className="nexa-button-primary">
                {importing ? (
                  <>
                    <span className="nexa-spinner" /> Importing…
                  </>
                ) : (
                  "↑ Import to Library"
                )}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Video preview modal */}
      {selected && selectedUrl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-sm"
          role="dialog"
          aria-modal="true"
          aria-label="Video preview"
          onClick={() => setSelected(null)}
        >
          <div
            className="nexa-card w-full max-w-4xl overflow-hidden bg-[#0e1122]"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between border-b border-white/10 px-5 py-4">
              <div className="min-w-0 pr-4">
                <h3 className="truncate text-sm font-semibold text-white">
                  {selected.title || "Generated Video"}
                </h3>
                <p className="truncate text-xs text-slate-400">“{selected.prompt}”</p>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <a href={selectedUrl} download className="nexa-button-primary">
                  ↓ Download
                </a>
                <button
                  type="button"
                  onClick={() => setSelected(null)}
                  className="nexa-button-ghost"
                  aria-label="Close preview"
                >
                  ✕
                </button>
              </div>
            </div>
            <div className="p-4">
              <video
                src={selectedUrl}
                poster={resolveMediaUrl(selected.poster_url || selected.thumb_url)}
                controls
                autoPlay
                className="max-h-[70vh] w-full rounded-xl bg-black"
              />
            </div>
          </div>
        </div>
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
          <p className="text-sm text-slate-400">Loading library…</p>
        </div>
      }
    >
      <LibraryContent />
    </Suspense>
  );
}
