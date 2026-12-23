"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";

import {
  findModelById,
  FREE_VIDEO_MODELS,
  VideoModelOption,
} from "@/lib/models";
import { modelIdToProviderKey, ProviderKeyID, ProviderKeyStatus } from "@/lib/provider-keys";

interface ModelSelectorProps {
  selectedModelId: string;
  onSelect: (model: VideoModelOption) => void;
  creditsLeft: number;
  disabled?: boolean;
  providerKeys?: Partial<Record<ProviderKeyID, ProviderKeyStatus>>;
}

function getEffectiveStatus(
  model: VideoModelOption,
  providerKeys?: Partial<Record<ProviderKeyID, ProviderKeyStatus>>
): { ready: boolean; label: string } {
  if (model.readyOffline) return { ready: true, label: "Ready" };
  const keyId = modelIdToProviderKey(model.id);
  if (keyId && providerKeys?.[keyId]?.configured) {
    if (keyId === "fal_ai" || keyId === "pollinations") {
      return { ready: true, label: "Key set" };
    }
    return { ready: true, label: "Ready" };
  }
  return { ready: false, label: model.statusLabel };
}

export function ModelSelector({
  selectedModelId,
  onSelect,
  creditsLeft,
  disabled = false,
  providerKeys,
}: ModelSelectorProps) {
  const [open, setOpen] = useState(false);
  const [openUpward, setOpenUpward] = useState(true);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const selected = findModelById(selectedModelId);

  function togglePopover() {
    if (!open && containerRef.current) {
      const rect = containerRef.current.getBoundingClientRect();
      const spaceAbove = rect.top;
      const spaceBelow = window.innerHeight - rect.bottom;
      setOpenUpward(spaceAbove >= 480 || spaceAbove >= spaceBelow);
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

  return (
    <div ref={containerRef} className="relative">
      {/* Compact trigger pill (Antigravity-style) */}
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
        <span className="truncate font-semibold text-white">{selected.name}</span>
        <span className="text-slate-400">{selected.providerLabel}</span>
        <span
          className={`text-[10px] text-slate-400 transition-transform ${open ? "rotate-180" : ""}`}
        >
          ▾
        </span>
      </button>

      {/* Popover menu */}
      {open && (
        <div
          role="listbox"
          aria-label="Available video models"
          className={`absolute left-0 z-50 w-[21rem] max-w-[calc(100vw-2.5rem)] max-h-[80vh] overflow-y-auto rounded-2xl border border-white/15 bg-[#141726] shadow-2xl shadow-black/80 sm:w-[22.5rem] ${
            openUpward ? "bottom-full mb-2" : "top-full mt-2"
          }`}
        >
          {/* Header */}
          <div className="sticky top-0 z-10 flex items-center justify-between border-b border-white/[0.08] bg-[#141726] px-4 py-2">
            <span className="text-xs font-semibold text-slate-200">Model</span>
            <button
              type="button"
              onClick={() => setOpen(false)}
              className="rounded-md px-1.5 py-0.5 text-xs text-slate-400 transition hover:bg-white/10 hover:text-white"
              aria-label="Close model picker"
            >
              ✕
            </button>
          </div>

          {/* Free models (all 5 visible without inner clipping) */}
          <div className="px-2 py-1">
            {FREE_VIDEO_MODELS.map((model) => {
              const active = model.id === selected.id;
              const eff = getEffectiveStatus(model, providerKeys);
              return (
                <button
                  key={model.id}
                  type="button"
                  role="option"
                  aria-selected={active}
                  onClick={() => {
                    onSelect(model);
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
                      {eff.ready ? (
                        <span className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300">
                          {eff.label}
                        </span>
                      ) : (
                        <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                          {eff.label}
                        </span>
                      )}
                    </div>
                    <p className="truncate text-[10px] text-slate-400">{model.providerLabel}</p>
                  </div>
                  {active && <span className="text-xs font-bold text-violet-300">✓</span>}
                </button>
              );
            })}
          </div>

          {/* View models */}
          <div className="border-t border-white/[0.07] px-2 py-1.5">
            <Link
              href="/dashboard/models"
              onClick={() => setOpen(false)}
              className="flex items-center justify-between rounded-xl px-2.5 py-2 text-xs text-slate-300 transition hover:bg-white/[0.06] hover:text-white"
            >
              <span className="flex items-center gap-2">
                <span>◈</span>
                <span>View All Models</span>
              </span>
              <span className="text-[11px] text-slate-500">{creditsLeft} credits ›</span>
            </Link>
          </div>

          {/* Footer */}
          <div className="flex items-center justify-between gap-3 border-t border-white/[0.07] bg-white/[0.03] px-3.5 py-2.5">
            <div className="min-w-0">
              <p className="truncate text-[11px] font-semibold text-white">NEXA Models</p>
              <p className="truncate text-[10px] text-slate-400">
                Manage keys & check status
              </p>
            </div>
            <Link
              href="/dashboard/models"
              onClick={() => setOpen(false)}
              className="shrink-0 rounded-lg bg-white/[0.12] px-3 py-1.5 text-[11px] font-semibold text-white transition hover:bg-violet-500/80"
            >
              Models
            </Link>
          </div>
        </div>
      )}
    </div>
  );
}
