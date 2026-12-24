"use client";

import { formatDurationSeconds, resolveMediaUrl, VideoItem } from "@/lib/video";

interface VideoCardProps {
  video: VideoItem;
  onSelect?: (video: VideoItem) => void;
}

export function VideoCard({ video, onSelect }: VideoCardProps) {
  const videoUrl = resolveMediaUrl(video.video_url);
  const posterUrl = resolveMediaUrl(video.poster_url || video.thumb_url);

  return (
    <article className="nexa-card nexa-card-hover flex h-full flex-col overflow-hidden">
      <div
        className={`group relative aspect-video bg-black ${videoUrl && onSelect ? "cursor-pointer" : ""}`}
        onClick={() => videoUrl && onSelect?.(video)}
        role={videoUrl && onSelect ? "button" : undefined}
        tabIndex={videoUrl && onSelect ? 0 : undefined}
        onKeyDown={(e) => {
          if (videoUrl && onSelect && (e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            onSelect(video);
          }
        }}
        aria-label={videoUrl && onSelect ? `Preview video: ${video.prompt}` : undefined}
      >
        {videoUrl ? (
          <video
            src={videoUrl}
            poster={posterUrl}
            className="h-full w-full object-cover"
            preload="metadata"
          />
        ) : posterUrl ? (
          <img
            src={posterUrl}
            alt={video.title || video.prompt}
            className="h-full w-full object-cover"
            onError={(e) => {
              // Hide broken external mock URLs cleanly.
              e.currentTarget.style.display = "none";
            }}
          />
        ) : null}

        {!videoUrl && (
          <div className="absolute inset-0 flex flex-col items-center justify-center bg-gradient-to-br from-violet-950/80 via-[#0d1024] to-cyan-950/60 p-4 text-center">
            <span className="text-2xl text-violet-300/70">▤</span>
            <span className="mt-2 text-[.7rem] font-medium text-slate-400">Preview unavailable</span>
          </div>
        )}

        {videoUrl && onSelect && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition group-hover:bg-black/30 group-hover:opacity-100 hover:bg-black/30 hover:opacity-100">
            <span className="flex h-11 w-11 items-center justify-center rounded-full bg-black/60 text-base text-white ring-1 ring-white/25 backdrop-blur-sm">
              ▶
            </span>
          </div>
        )}

        <div className="absolute left-2 top-2 flex items-center gap-1.5">
          {formatDurationSeconds(video.duration) && (
            <span className="inline-flex items-center rounded-full border border-cyan-300/35 bg-black/70 px-2.5 py-0.5 text-[11px] font-semibold text-cyan-200 backdrop-blur-sm">
              {formatDurationSeconds(video.duration)}
            </span>
          )}
          {video.aspect_ratio && (
            <span className="inline-flex items-center rounded-full border border-white/20 bg-black/70 px-2.5 py-0.5 text-[11px] font-semibold text-slate-200 backdrop-blur-sm">
              {video.aspect_ratio}
            </span>
          )}
        </div>
      </div>

      <div className="flex flex-1 flex-col p-4">
        {video.title && (
          <h3 className="mb-1 line-clamp-1 text-sm font-semibold text-white">{video.title}</h3>
        )}
        <p className="line-clamp-2 text-sm text-slate-300">“{video.prompt}”</p>
        <div className="mt-auto flex items-center justify-between gap-2 pt-3">
          <div className="min-w-0">
            <span className="block truncate text-[.68rem] text-slate-500">
              {new Date(video.created_at).toLocaleDateString()}
              {video.provider_used ? ` · ${video.provider_used}` : ""}
            </span>
          </div>
          {videoUrl ? (
            <div className="flex shrink-0 items-center gap-2">
              {onSelect && (
                <button
                  type="button"
                  onClick={() => onSelect(video)}
                  className="nexa-button-ghost px-3 py-1.5 text-xs"
                >
                  ▶ Play
                </button>
              )}
              <a href={videoUrl} download className="nexa-button-ghost px-3 py-1.5 text-xs">
                <span>↓</span> Download
              </a>
            </div>
          ) : (
            <span className="nexa-badge nexa-badge-slate shrink-0">Sample</span>
          )}
        </div>
      </div>
    </article>
  );
}
