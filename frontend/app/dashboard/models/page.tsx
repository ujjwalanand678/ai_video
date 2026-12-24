"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import { useWorkspace } from "@/components/WorkspaceContext";
import { saveSelectedModelId } from "@/lib/models";
import {
  fetchOrchestratorModels,
  fetchOrchestratorStatus,
  fetchProviderUsage,
  formatOperationLabel,
  getAvailabilityDisplay,
  ModelCatalogEntry,
  OrchestratorStatusResponse,
  ProviderUsageRow,
} from "@/lib/orchestrator";

function CatalogCard({
  entry,
  onUseModel,
  billingMode,
}: {
  entry: ModelCatalogEntry;
  onUseModel: (modelId: string) => void;
  billingMode: string;
}) {
  const { metadata, capabilities, availability } = entry;
  const disp = getAvailabilityDisplay(availability.status, metadata.retired);
  const isAvailable = availability.status === "available";
  const isPaidBlocked = billingMode === "FREE_ONLY" && metadata.billing_tier === "paid_only";
  const canSelect = !metadata.retired;

  return (
    <article
      tabIndex={0}
      className={`group relative flex flex-col rounded-2xl border p-5 outline-none transition ${
        metadata.retired
          ? "border-white/[0.05] bg-white/[0.015] opacity-70"
          : isPaidBlocked
          ? "border-amber-500/20 bg-white/[0.025] hover:border-amber-400/40"
          : "border-white/[0.08] bg-white/[0.035] hover:border-violet-400/40 hover:bg-white/[0.055]"
      }`}
    >
      {/* Hover tooltip showing honest quota/key source */}
      <div
        role="tooltip"
        className="pointer-events-none invisible absolute -top-2 right-4 z-30 w-64 -translate-y-full rounded-xl border border-violet-400/35 bg-[#141726] px-3.5 py-2.5 text-left opacity-0 shadow-2xl shadow-black/80 transition-all duration-150 group-hover:visible group-hover:opacity-100 group-focus-visible:visible group-focus-visible:opacity-100"
      >
        <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-400">
          {metadata.provider_name} · {metadata.billing_tier.replace(/_/g, " ")}
        </p>
        <p className="mt-0.5 text-sm font-bold leading-snug text-white">
          {metadata.pricing_summary}
        </p>
        <p className="mt-1 text-[10px] leading-relaxed text-slate-400">
          {availability.reason || metadata.config_note || metadata.description}
        </p>
        {availability.key_source && availability.key_source !== "none" && (
          <p className="mt-1 text-[10px] text-emerald-300">
            Key source: {availability.key_source}{" "}
            {availability.key_hint ? `(${availability.key_hint})` : ""}
          </p>
        )}
      </div>

      {/* Header */}
      <div className="flex flex-col gap-2">
        <div className="flex items-start justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2">
            <span className={`shrink-0 ${metadata.verified_free && !metadata.retired ? "text-cyan-300" : "text-amber-300/90"}`}>
              {metadata.retired ? "⊘" : metadata.verified_free ? "✦" : "◆"}
            </span>
            <h3 className="text-base font-bold leading-snug text-white">{metadata.display_name}</h3>
          </div>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-xs text-slate-400">
            {metadata.provider_name} · {metadata.model_name}
          </p>
          <span className={`nexa-badge shrink-0 text-[10px] ${disp.badgeClass}`}>
            {disp.label}
          </span>
        </div>
      </div>

      {/* Description */}
      <p className="mt-3 flex-1 text-xs leading-relaxed text-slate-400">
        {metadata.description}
      </p>

      {/* Capability & resolution chips */}
      <div className="mt-4 flex flex-wrap gap-1.5">
        {capabilities.operations.length > 0 ? (
          capabilities.operations.map((op) => (
            <span key={op} className="nexa-badge nexa-badge-slate text-[10px]">
              {formatOperationLabel(op)}
            </span>
          ))
        ) : (
          <span className="nexa-badge nexa-badge-slate text-[10px]">No active ops</span>
        )}
        {metadata.supports_audio && (
          <span className="nexa-badge nexa-badge-cyan text-[10px]">Native audio</span>
        )}
        {metadata.resolutions.length > 0 && (
          <span className="nexa-badge nexa-badge-slate text-[10px]">
            {metadata.resolutions.join("/")}
          </span>
        )}
      </div>

      {/* Pricing & note */}
      <p className="mt-3 text-[11px] text-slate-500">
        {metadata.pricing_summary}
        {metadata.max_duration_sec > 0 ? ` · max ${metadata.max_duration_sec}s` : ""}
      </p>

      {/* Footer actions */}
      <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.06] pt-3.5">
        <span className="text-[11px] text-slate-500">
          {isAvailable
            ? "Ready now"
            : isPaidBlocked
            ? "Blocked in FREE_ONLY"
            : metadata.retired
            ? "Permanently retired"
            : "Needs config"}
        </span>
        <div className="flex shrink-0 items-center gap-2">
          {metadata.requires_key_id && !availability.key_configured && !metadata.retired && (
            <Link
              href="/dashboard/settings"
              className="nexa-button-ghost whitespace-nowrap px-3 py-1.5 text-xs"
            >
              Add key
            </Link>
          )}
          {canSelect && !isPaidBlocked && (
            <button
              type="button"
              onClick={() => onUseModel(metadata.id)}
              className="nexa-button-primary whitespace-nowrap px-3 py-1.5 text-xs"
            >
              Use model →
            </button>
          )}
          {isPaidBlocked && (
            <button
              type="button"
              onClick={() => onUseModel(metadata.id)}
              className="nexa-button-ghost whitespace-nowrap px-3 py-1.5 text-xs"
              title="With Auto-Switch enabled, selecting this falls back to a free provider."
            >
              Test fallback
            </button>
          )}
        </div>
      </div>
    </article>
  );
}

export default function ModelsPage() {
  const router = useRouter();
  const { token } = useWorkspace();
  const [models, setModels] = useState<ModelCatalogEntry[]>([]);
  const [billingMode, setBillingMode] = useState("FREE_ONLY");
  const [usage, setUsage] = useState<ProviderUsageRow[]>([]);
  const [opsStatus, setOpsStatus] = useState<OrchestratorStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const loadData = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [reg, u, st] = await Promise.all([
        fetchOrchestratorModels(token),
        fetchProviderUsage(token).catch(() => ({ usage: [] })),
        fetchOrchestratorStatus(token).catch(() => null),
      ]);
      setModels(reg.models);
      setBillingMode(reg.billing_mode);
      setUsage(u.usage);
      setOpsStatus(st);
    } catch {
      setError("Failed to load capability registry from the API server.");
    } finally {
      setLoading(false);
    }
  }, [token]);

  useEffect(() => {
    loadData();
  }, [loadData]);

  function handleUseModel(modelId: string) {
    saveSelectedModelId(modelId);
    router.push("/dashboard");
  }

  const freeAndOpen = models.filter(
    (m) => !m.metadata.retired && m.metadata.billing_tier !== "paid_only"
  );
  const disabledAndPaid = models.filter(
    (m) => m.metadata.retired || m.metadata.billing_tier === "paid_only"
  );
  const availableCount = freeAndOpen.filter((m) => m.availability.status === "available").length;

  return (
    <div className="mt-8 space-y-8 nexa-fade-up">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="text-2xl font-bold tracking-tight">AI Models &amp; Providers</h2>
          <p className="mt-1 text-sm text-slate-400">
            Live capability registry powered by the Hybrid Multi-Provider Orchestrator. Hover any
            card for verified pricing, key source, and configuration notes.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="nexa-badge nexa-badge-emerald">Mode: {billingMode}</span>
          <span className="nexa-badge nexa-badge-cyan">{availableCount} available</span>
          <span className="nexa-badge nexa-badge-slate">{models.length} registered</span>
          <Link href="/dashboard/settings" className="nexa-button-ghost">
            ⚙ Manage API Keys
          </Link>
        </div>
      </div>

      {error && (
        <p className="rounded-xl border border-rose-400/20 bg-rose-500/10 px-4 py-3 text-sm text-rose-200">
          {error}
        </p>
      )}

      {opsStatus && (
        <section className="nexa-card grid grid-cols-2 gap-3 p-4 sm:grid-cols-4 lg:grid-cols-6">
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Queue Stream</p>
            <p className="mt-0.5 text-lg font-bold text-white">{opsStatus.queues.video_jobs_stream_len}</p>
            <p className="text-[10px] text-slate-400">{opsStatus.queues.video_jobs_stream_pending} pending</p>
          </div>
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Completed</p>
            <p className="mt-0.5 text-lg font-bold text-emerald-300">{opsStatus.jobs.COMPLETED ?? 0}</p>
            <p className="text-[10px] text-slate-400">all-time jobs</p>
          </div>
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Processing</p>
            <p className="mt-0.5 text-lg font-bold text-cyan-300">{opsStatus.jobs.PROCESSING ?? 0}</p>
            <p className="text-[10px] text-slate-400">{opsStatus.jobs.QUEUED ?? 0} queued</p>
          </div>
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Failed / Cancel</p>
            <p className="mt-0.5 text-lg font-bold text-amber-300">
              {(opsStatus.jobs.FAILED ?? 0) + (opsStatus.jobs.CANCELLED ?? 0)}
            </p>
            <p className="text-[10px] text-slate-400">auto-refunded</p>
          </div>
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Media Stream</p>
            <p className="mt-0.5 text-lg font-bold text-white">{opsStatus.queues.media_jobs_stream_len}</p>
            <p className="text-[10px] text-slate-400">FFmpeg tasks</p>
          </div>
          <div>
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-500">Paid / Retired</p>
            <p className="mt-0.5 text-lg font-bold text-slate-300">
              {opsStatus.models.paid} / {opsStatus.models.retired}
            </p>
            <p className="text-[10px] text-emerald-300">{opsStatus.billing_mode}</p>
          </div>
        </section>
      )}

      {loading ? (
        <div className="nexa-card flex flex-col items-center justify-center gap-3 py-16">
          <div className="nexa-spinner h-7 w-7" />
          <p className="text-sm text-slate-400">Checking live adapter statuses…</p>
        </div>
      ) : (
        <>
          {/* Free / Trial / Self-Hosted */}
          <section>
            <div className="mb-4 flex items-center justify-between gap-2">
              <div>
                <h3 className="text-lg font-bold tracking-tight">
                  Free, Trial &amp; Open-Source Models
                </h3>
                <p className="mt-0.5 text-xs text-slate-400">
                  Eligible in <span className="font-semibold text-emerald-300">{billingMode}</span>{" "}
                  mode when available or configured. No automatic paid fallback.
                </p>
              </div>
              <span className="nexa-badge nexa-badge-cyan">{freeAndOpen.length} models</span>
            </div>
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
              {freeAndOpen.map((entry) => (
                <CatalogCard
                  key={entry.metadata.id}
                  entry={entry}
                  billingMode={billingMode}
                  onUseModel={handleUseModel}
                />
              ))}
            </div>
          </section>

          {/* Paid / Disabled / Retired */}
          <section>
            <div className="mb-4 flex items-center justify-between gap-2">
              <div>
                <h3 className="text-lg font-bold tracking-tight">
                  Paid-Only &amp; Retired Adapters (Disabled)
                </h3>
                <p className="mt-0.5 text-xs text-slate-400">
                  Structured adapters kept disabled during FREE_ONLY testing. No paid requests are
                  ever sent.
                </p>
              </div>
              <span className="nexa-badge nexa-badge-amber">{disabledAndPaid.length} disabled</span>
            </div>
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
              {disabledAndPaid.map((entry) => (
                <CatalogCard
                  key={entry.metadata.id}
                  entry={entry}
                  billingMode={billingMode}
                  onUseModel={handleUseModel}
                />
              ))}
            </div>
          </section>

          {/* Provider Usage Summary */}
          <section className="nexa-card p-5">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-bold text-white">Recent Provider Usage</h3>
              <button type="button" onClick={loadData} className="nexa-button-ghost px-2.5 py-1 text-xs">
                ↻ Refresh
              </button>
            </div>
            {usage.length === 0 ? (
              <p className="text-xs text-slate-500">
                No orchestrated provider requests recorded yet.
              </p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs">
                  <thead>
                    <tr className="border-b border-white/10 text-[10px] uppercase tracking-wider text-slate-500">
                      <th className="py-2 pr-3">Date</th>
                      <th className="py-2 pr-3">Provider</th>
                      <th className="py-2 pr-3">Model</th>
                      <th className="py-2 pr-3">Requests</th>
                      <th className="py-2 pr-3">OK / Fail</th>
                      <th className="py-2">Est. Cost</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-white/[0.05] text-slate-300">
                    {usage.map((u, idx) => (
                      <tr key={`${u.provider_id}-${u.model_id}-${u.usage_date}-${idx}`}>
                        <td className="py-2 pr-3 text-slate-400">{u.usage_date}</td>
                        <td className="py-2 pr-3 font-medium text-white">{u.provider_id}</td>
                        <td className="py-2 pr-3 text-slate-400">{u.model_id}</td>
                        <td className="py-2 pr-3">{u.requests_count}</td>
                        <td className="py-2 pr-3">
                          <span className="text-emerald-300">{u.success_count}</span> /{" "}
                          <span className="text-rose-300">{u.failure_count}</span>
                        </td>
                        <td className="py-2">${Number(u.estimated_cost_usd || 0).toFixed(4)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      )}
    </div>
  );
}
