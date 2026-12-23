"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import { useWorkspace } from "@/components/WorkspaceContext";
import {
  ALL_VIDEO_MODELS,
  FREE_VIDEO_MODELS,
  saveSelectedModelId,
  VideoModelOption,
} from "@/lib/models";
import {
  fetchProviderKeys,
  modelIdToProviderKey,
  ProviderKeyID,
  ProviderKeyStatus,
} from "@/lib/provider-keys";

function resolveCardStatus(
  model: VideoModelOption,
  keyStatuses: Partial<Record<ProviderKeyID, ProviderKeyStatus>>
): { badgeClass: string; label: string; ready: boolean; detail: string } {
  if (model.readyOffline) {
    return {
      badgeClass: "nexa-badge-emerald",
      label: "Ready",
      ready: true,
      detail: "Runs locally via FFmpeg ($0, no external key required).",
    };
  }
  const keyId = modelIdToProviderKey(model.id);
  const status = keyId ? keyStatuses[keyId] : undefined;
  if (model.tier === "paid") {
    if (status?.configured) {
      return {
        badgeClass: "nexa-badge-cyan",
        label: status.source === "user" ? `Key saved (${status.hint ?? ""})` : "Server key",
        ready: false,
        detail: "Requires a paid provider balance / active plan to execute.",
      };
    }
    return {
      badgeClass: "nexa-badge-amber",
      label: "Paid plan",
      ready: false,
      detail: "Uses an external paid API provider key with active balance.",
    };
  }
  if (status?.configured) {
    return {
      badgeClass: "nexa-badge-emerald",
      label: status.source === "user" ? `Your key ${status.hint ?? ""}` : `Server key ${status.hint ?? ""}`,
      ready: true,
      detail: "API key is configured in NEXA (provider quota/balance still applies).",
    };
  }
  return {
    badgeClass: "nexa-badge-amber",
    label: model.statusLabel,
    ready: false,
    detail: model.description,
  };
}

function getQuotaInfo(
  model: VideoModelOption,
  keyStatuses: Partial<Record<ProviderKeyID, ProviderKeyStatus>>
): { heading: string; value: string; note: string } {
  if (model.readyOffline) {
    return {
      heading: "Local Execution",
      value: "Unlimited ($0)",
      note: "Runs locally via FFmpeg. No provider API credits used.",
    };
  }
  const keyId = modelIdToProviderKey(model.id);
  const st = keyId ? keyStatuses[keyId] : undefined;
  const keyState = st?.configured
    ? `${st.source === "user" ? "Your key" : "Server key"} ${st.hint ?? ""}`.trim()
    : "No API key set";

  switch (model.id) {
    case "gemini/veo-flow":
      return {
        heading: "Google AI Studio",
        value: keyState,
        note: "Balance API unavailable. Check live quota at aistudio.google.com/rate-limit.",
      };
    case "json2video/flux-movie":
      return {
        heading: "JSON2Video Quota",
        value: keyState,
        note: "Balance API unavailable. Check remaining seconds at json2video.com/dashboard/credits.",
      };
    case "pollinations/wan":
      return {
        heading: "Pollinations Balance",
        value: keyState,
        note: "Enable 'account:usage' permission or check enter.pollinations.ai (paid balance for video).",
      };
    case "fal-ai/ltx-video":
      return {
        heading: "fal.ai Balance",
        value: keyState,
        note: "Balance API unavailable. Check live balance at fal.ai/dashboard/billing.",
      };
    case "huggingface/flux-ffmpeg":
      return {
        heading: "Hugging Face",
        value: keyState,
        note: "Check inference quota at huggingface.co/settings/tokens.",
      };
    case "self-hosted/skyreels-v3":
      return {
        heading: "Self-Hosted GPU",
        value: "Server offline",
        note: "Requires a running 16 GB+ VRAM inference container (no external credits).",
      };
    default:
      return {
        heading: "Provider Quota",
        value: keyState,
        note: model.providerLabel,
      };
  }
}

function ModelCard({
  model,
  keyStatuses,
  onUseModel,
}: {
  model: VideoModelOption;
  keyStatuses: Partial<Record<ProviderKeyID, ProviderKeyStatus>>;
  onUseModel: (modelId: string) => void;
}) {
  const status = resolveCardStatus(model, keyStatuses);
  const quota = getQuotaInfo(model, keyStatuses);
  const keyId = modelIdToProviderKey(model.id);
  const isSelectable = model.tier === "free";

  return (
    <article
      tabIndex={0}
      className="group relative flex flex-col rounded-2xl border border-white/[0.08] bg-white/[0.035] p-5 outline-none transition hover:border-violet-400/40 hover:bg-white/[0.055] focus-visible:border-violet-400/60"
    >
      {/* Per-model live status & quota tooltip */}
      <div
        role="tooltip"
        className="pointer-events-none invisible absolute -top-2 right-4 z-30 w-60 -translate-y-full rounded-xl border border-violet-400/35 bg-[#141726] px-3.5 py-2.5 text-left opacity-0 shadow-2xl shadow-black/80 transition-all duration-150 group-hover:visible group-hover:opacity-100 group-focus-visible:visible group-focus-visible:opacity-100"
      >
        <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-400">
          {quota.heading}
        </p>
        <p className="mt-0.5 text-sm font-bold leading-snug text-white">{quota.value}</p>
        <p className="mt-1 text-[10px] leading-relaxed text-slate-400">{quota.note}</p>
      </div>

      {/* Header */}
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className={model.tier === "free" ? "text-cyan-300" : "text-amber-300/90"}>
              {model.tier === "free" ? "✦" : "◆"}
            </span>
            <h3 className="truncate text-base font-bold text-white">{model.name}</h3>
          </div>
          <p className="mt-0.5 text-xs text-slate-400">{model.providerLabel}</p>
        </div>
        <span className={`nexa-badge shrink-0 ${status.badgeClass}`}>{status.label}</span>
      </div>

      {/* Description */}
      <p className="mt-3 flex-1 text-xs leading-relaxed text-slate-400">{model.description}</p>

      {/* Capability chips */}
      <div className="mt-4 flex flex-wrap gap-1.5">
        <span className="nexa-badge nexa-badge-slate">T2V</span>
        {model.supportsI2V && <span className="nexa-badge nexa-badge-slate">I2V</span>}
        {model.supportsAudio && <span className="nexa-badge nexa-badge-cyan">Native audio</span>}
      </div>

      {/* Footer actions */}
      <div className="mt-5 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.06] pt-3.5">
        <span className="whitespace-nowrap text-[11px] text-slate-500">Hover for quota</span>
        <div className="flex shrink-0 items-center gap-2">
          {keyId && !status.ready && !keyStatuses[keyId]?.configured && (
            <Link
              href="/dashboard/settings"
              className="nexa-button-ghost whitespace-nowrap px-3 py-1.5 text-xs"
            >
              Add key
            </Link>
          )}
          {isSelectable ? (
            <button
              type="button"
              onClick={() => onUseModel(model.id)}
              className="nexa-button-primary whitespace-nowrap px-3 py-1.5 text-xs"
            >
              Use model →
            </button>
          ) : (
            <Link
              href="/dashboard/settings"
              className="nexa-button-ghost whitespace-nowrap px-3 py-1.5 text-xs"
            >
              Provider keys →
            </Link>
          )}
        </div>
      </div>
    </article>
  );
}

export default function ModelsPage() {
  const router = useRouter();
  const { token } = useWorkspace();
  const [keyStatuses, setKeyStatuses] = useState<Partial<Record<ProviderKeyID, ProviderKeyStatus>>>({});

  const loadKeys = useCallback(async () => {
    try {
      const items = await fetchProviderKeys(token);
      const next: Partial<Record<ProviderKeyID, ProviderKeyStatus>> = {};
      for (const item of items) next[item.provider] = item;
      setKeyStatuses(next);
    } catch {
      // ignore transient errors
    }
  }, [token]);

  useEffect(() => {
    loadKeys();
  }, [loadKeys]);

  function handleUseModel(modelId: string) {
    saveSelectedModelId(modelId);
    router.push("/dashboard");
  }

  const readyCount = FREE_VIDEO_MODELS.filter(
    (m) => resolveCardStatus(m, keyStatuses).ready
  ).length;

  return (
    <div className="mt-8 space-y-8 nexa-fade-up">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">AI Models</h2>
          <p className="mt-1 text-sm text-slate-400">
            All video generation models connected to NEXA. Move your cursor over any model to see
            its live key status and where its provider quota is tracked.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="nexa-badge nexa-badge-emerald">{readyCount} configured</span>
          <span className="nexa-badge nexa-badge-slate">{ALL_VIDEO_MODELS.length} total</span>
          <Link href="/dashboard/settings" className="nexa-button-ghost">
            ⚙ Manage API Keys
          </Link>
        </div>
      </div>

      {/* Free / BYOK Models */}
      <section>
        <div className="mb-4 flex items-center justify-between gap-2">
          <div>
            <h3 className="text-lg font-bold tracking-tight">Available &amp; Open Models</h3>
            <p className="mt-0.5 text-xs text-slate-400">
              Select a model to generate on the Create page. External models use your configured
              provider key and quota.
            </p>
          </div>
          <span className="nexa-badge nexa-badge-cyan">{FREE_VIDEO_MODELS.length} models</span>
        </div>
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {FREE_VIDEO_MODELS.map((model) => (
            <ModelCard
              key={model.id}
              model={model}
              keyStatuses={keyStatuses}
              onUseModel={handleUseModel}
            />
          ))}
        </div>
      </section>
    </div>
  );
}
