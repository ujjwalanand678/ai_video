"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import { findModelById, FREE_VIDEO_MODELS, VideoModelOption } from "@/lib/models";
import { getAvailabilityDisplay, ModelCatalogEntry } from "@/lib/orchestrator";
import { modelIdToProviderKey, ProviderKeyID, ProviderKeyStatus } from "@/lib/provider-keys";

interface ModelSelectorProps {
  selectedModelId: string;
  onSelect: (modelId: string, displayName?: string) => void;
  creditsLeft: number;
  disabled?: boolean;
  providerKeys?: Partial<Record<ProviderKeyID, ProviderKeyStatus>>;
  catalog?: ModelCatalogEntry[];
  billingMode?: string;
}

function fallbackStatus(
  model: VideoModelOption,
  providerKeys?: Partial<Record<ProviderKeyID, ProviderKeyStatus>>
): { label: string; badgeClass: string } {
  if (model.readyOffline) return { label: "Available", badgeClass: "bg-emerald-500/15 text-emerald-300" };
  const keyId = modelIdToProviderKey(model.id);
  if (keyId && providerKeys?.[keyId]?.configured) {
    return { label: "Available", badgeClass: "bg-emerald-500/15 text-emerald-300" };
  }
  return { label: "Integration not configured", badgeClass: "bg-slate-500/20 text-slate-300" };
}

function shortBadgeClass(status: string, retired?: boolean): string {
  if (retired) return "bg-slate-500/20 text-slate-400";
  switch (status) {
    case "available":
      return "bg-emerald-500/15 text-emerald-300";
    case "processing":
      return "bg-cyan-500/15 text-cyan-300";
    case "paid_access_required":
    case "free_quota_exhausted":
    case "temporarily_unavailable":
      return "bg-amber-500/15 text-amber-300";
    default:
      return "bg-slate-500/20 text-slate-300";
  }
}

export function ModelSelector({
  selectedModelId,
  onSelect,
  creditsLeft,
  disabled = false,
  providerKeys,
  catalog,
  billingMode = "FREE_ONLY",
}: ModelSelectorProps) {
  const [open, setOpen] = useState(false);
  const [openUpward, setOpenUpward] = useState(true);
  const containerRef = useRef<HTMLDivElement | null>(null);

  const selectedEntry = catalog?.find((e) => e.metadata.id === selectedModelId);
  const fallbackSelected = findModelById(selectedModelId);
  const triggerName = selectedEntry?.metadata.display_name ?? fallbackSelected.name;
  const triggerProvider = selectedEntry?.metadata.provider_name ?? fallbackSelected.providerLabel;

  function togglePopover() {
    if (!open && containerRef.current) {
      const rect = containerRef.current.getBoundingClientRect();
      const spaceAbove = rect.top;
      const spaceBelow = window.innerHeight - rect.bottom;
      setOpenUpward(spaceAbove >= 420 || spaceAbove >= spaceBelow);
    }
    setOpen((prev) => !prev);
  }

  useEffect(() => {
    if (!open) return;
    function handleClickOutside(event: MouseEvent) {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [open]);

  const freeEntries = catalog
    ? catalog.filter(
        (e) =>
          !e.metadata.retired &&
          e.metadata.billing_tier !== "paid_only"
      )
    : [];
  const restrictedEntries = catalog
    ? catalog.filter(
        (e) =>
          e.metadata.retired || e.metadata.billing_tier === "paid_only"
      )
    : [];

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        disabled={disabled}
        onClick={togglePopover}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label="Select AI video model"
        className="inline-flex max-w-full items-center gap-2 rounded-full border border-white/10 bg-white/[0.06] px-3 py-1.5 text-xs font-medium text-slate-200 transition hover:border-violet-400/40 hover:bg-white/[0.1] disabled:cursor-not-allowed disabled:opacity-50"
      >
        <span className="text-violet-300">✦</span>
        <span className="truncate font-semibold text-white">{triggerName}</span>
        <span className="text-slate-400">{triggerProvider}</span>
        <span className={`text-[10px] text-slate-400 transition-transform ${open ? "rotate-180" : ""}`}>
          ▾
        </span>
      </button>

      {open && (
        <div
          role="listbox"
          aria-label="Available video models"
          className={`absolute left-0 z-50 w-[23rem] max-w-[calc(100vw-2.5rem)] max-h-[75vh] overflow-y-auto rounded-2xl border border-white/15 bg-[#141726] shadow-2xl shadow-black/80 sm:w-[25rem] ${
            openUpward ? "bottom-full mb-2" : "top-full mt-2"
          }`}
        >
          <div className="sticky top-0 z-10 flex items-center justify-between border-b border-white/[0.08] bg-[#141726] px-4 py-2">
            <div className="flex items-center gap-2">
              <span className="text-xs font-semibold text-slate-200">AI Models</span>
              <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide text-emerald-300">
                {billingMode}
              </span>
            </div>
            <button
              type="button"
              onClick={() => setOpen(false)}
              className="rounded-md px-1.5 py-0.5 text-xs text-slate-400 transition hover:bg-white/10 hover:text-white"
              aria-label="Close model picker"
            >
              ✕
            </button>
          </div>

          <div className="px-2 py-1.5">
            {catalog && freeEntries.length > 0 ? (
              <>
                <p className="px-2.5 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                  Free / Self-Hosted / Trial
                </p>
                {freeEntries.map((entry) => {
                  const active = entry.metadata.id === selectedModelId;
                  const disp = getAvailabilityDisplay(entry.availability.status, entry.metadata.retired);
                  return (
                    <button
                      key={entry.metadata.id}
                      type="button"
                      role="option"
                      aria-selected={active}
                      onClick={() => {
                        onSelect(entry.metadata.id, entry.metadata.display_name);
                        setOpen(false);
                      }}
                      title={entry.availability.reason || entry.metadata.description}
                      className={`flex w-full items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-left transition ${
                        active ? "bg-violet-500/20 text-white" : "text-slate-200 hover:bg-white/[0.07]"
                      }`}
                    >
                      <span className="text-sm text-cyan-300">✦</span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="truncate text-xs font-semibold">{entry.metadata.display_name}</span>
                          <span
                            className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium ${shortBadgeClass(
                              entry.availability.status,
                              entry.metadata.retired
                            )}`}
                          >
                            {disp.label}
                          </span>
                        </div>
                        <p className="truncate text-[10px] text-slate-400">
                          {entry.metadata.provider_name} · {entry.metadata.pricing_summary}
                        </p>
                      </div>
                      {active && <span className="text-xs font-bold text-violet-300">✓</span>}
                    </button>
                  );
                })}

                {restrictedEntries.length > 0 && (
                  <>
                    <p className="mt-2 px-2.5 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                      Blocked in {billingMode} mode
                    </p>
                    {restrictedEntries.map((entry) => {
                      const disp = getAvailabilityDisplay(entry.availability.status, entry.metadata.retired);
                      return (
                        <button
                          key={entry.metadata.id}
                          type="button"
                          disabled={entry.metadata.retired}
                          onClick={() => {
                            onSelect(entry.metadata.id, entry.metadata.display_name);
                            setOpen(false);
                          }}
                          title={entry.availability.reason || entry.metadata.config_note}
                          className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-left text-slate-400 opacity-75 transition hover:bg-white/[0.04] disabled:cursor-not-allowed disabled:opacity-50"
                        >
                          <span className="text-xs text-amber-300/80">◆</span>
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5">
                              <span className="truncate text-xs font-medium">{entry.metadata.display_name}</span>
                              <span
                                className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium ${shortBadgeClass(
                                  entry.availability.status,
                                  entry.metadata.retired
                                )}`}
                              >
                                {disp.label}
                              </span>
                            </div>
                            <p className="truncate text-[10px] text-slate-500">
                              {entry.metadata.provider_name} · {entry.metadata.pricing_summary}
                            </p>
                          </div>
                        </button>
                      );
                    })}
                  </>
                )}
              </>
            ) : (
              FREE_VIDEO_MODELS.map((model) => {
                const active = model.id === selectedModelId;
                const eff = fallbackStatus(model, providerKeys);
                return (
                  <button
                    key={model.id}
                    type="button"
                    role="option"
                    aria-selected={active}
                    onClick={() => {
                      onSelect(model.id, model.name);
                      setOpen(false);
                    }}
                    title={model.description}
                    className={`flex w-full items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-left transition ${
                      active ? "bg-violet-500/20 text-white" : "text-slate-200 hover:bg-white/[0.07]"
                    }`}
                  >
                    <span className="text-sm text-cyan-300">✦</span>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-xs font-semibold">{model.name}</span>
                        <span className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${eff.badgeClass}`}>
                          {eff.label}
                        </span>
                      </div>
                      <p className="truncate text-[10px] text-slate-400">{model.providerLabel}</p>
                    </div>
                    {active && <span className="text-xs font-bold text-violet-300">✓</span>}
                  </button>
                );
              })
            )}
          </div>

          <div className="flex items-center justify-between gap-3 border-t border-white/[0.07] bg-white/[0.03] px-3.5 py-2.5">
            <div className="min-w-0">
              <p className="truncate text-[11px] font-semibold text-white">Capability Registry</p>
              <p className="truncate text-[10px] text-slate-400">
                {creditsLeft} credits · Free-tier safety active
              </p>
            </div>
            <Link
              href="/dashboard/models"
              onClick={() => setOpen(false)}
              className="shrink-0 rounded-lg bg-white/[0.12] px-3 py-1.5 text-[11px] font-semibold text-white transition hover:bg-violet-500/80"
            >
              All Models
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}
