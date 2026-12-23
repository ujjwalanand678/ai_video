"use client";

import { useCallback, useEffect, useState } from "react";

import { useWorkspace } from "@/components/WorkspaceContext";
import { ApiError } from "@/lib/api";
import { requestPasswordReset } from "@/lib/billing";
import {
  AspectRatioOption,
  DEFAULT_PREFERENCES,
  DurationOption,
  loadPreferences,
  savePreferences,
} from "@/lib/preferences";
import {
  deleteProviderKey,
  fetchProviderKeys,
  PROVIDER_KEY_META,
  ProviderKeyID,
  ProviderKeyStatus,
  saveProviderKey,
} from "@/lib/provider-keys";

export default function SettingsPage() {
  const { token, profile, logout } = useWorkspace();

  const [aspectRatio, setAspectRatio] = useState<AspectRatioOption>(
    DEFAULT_PREFERENCES.defaultAspectRatio
  );
  const [durationSec, setDurationSec] = useState<DurationOption>(
    DEFAULT_PREFERENCES.defaultDurationSec
  );
  const [prefsSaved, setPrefsSaved] = useState(false);

  const [keyStatuses, setKeyStatuses] = useState<Partial<Record<ProviderKeyID, ProviderKeyStatus>>>({});
  const [keyDrafts, setKeyDrafts] = useState<Partial<Record<ProviderKeyID, string>>>({});
  const [keyBusy, setKeyBusy] = useState<ProviderKeyID | null>(null);
  const [keyMessage, setKeyMessage] = useState("");
  const [keyError, setKeyError] = useState("");

  const [resetLoading, setResetLoading] = useState(false);
  const [resetMessage, setResetMessage] = useState("");
  const [resetError, setResetError] = useState("");
  const [copiedId, setCopiedId] = useState(false);

  const loadKeys = useCallback(async () => {
    try {
      const items = await fetchProviderKeys(token);
      const next: Partial<Record<ProviderKeyID, ProviderKeyStatus>> = {};
      for (const item of items) {
        next[item.provider] = item;
      }
      setKeyStatuses(next);
    } catch {
      // ignore if endpoint unavailable in mock mode
    }
  }, [token]);

  useEffect(() => {
    const prefs = loadPreferences();
    setAspectRatio(prefs.defaultAspectRatio);
    setDurationSec(prefs.defaultDurationSec);
    loadKeys();
  }, [loadKeys]);

  async function handleSaveProviderKey(provider: ProviderKeyID) {
    const raw = (keyDrafts[provider] ?? "").trim();
    if (!raw) {
      setKeyError("Paste an API key before saving.");
      return;
    }
    setKeyBusy(provider);
    setKeyError("");
    setKeyMessage("");
    try {
      await saveProviderKey(token, provider, raw);
      setKeyDrafts((prev) => ({ ...prev, [provider]: "" }));
      setKeyMessage("API key encrypted and saved. It takes effect immediately—no restart needed.");
      await loadKeys();
    } catch (err) {
      setKeyError(err instanceof ApiError ? err.message : "Failed to save API key.");
    } finally {
      setKeyBusy(null);
    }
  }

  async function handleDeleteProviderKey(provider: ProviderKeyID) {
    setKeyBusy(provider);
    setKeyError("");
    setKeyMessage("");
    try {
      await deleteProviderKey(token, provider);
      setKeyMessage("Saved key removed.");
      await loadKeys();
    } catch (err) {
      setKeyError(err instanceof ApiError ? err.message : "Failed to remove API key.");
    } finally {
      setKeyBusy(null);
    }
  }

  function handleSavePreferences(e: React.FormEvent) {
    e.preventDefault();
    savePreferences({
      defaultAspectRatio: aspectRatio,
      defaultDurationSec: durationSec,
    });
    setPrefsSaved(true);
    setTimeout(() => setPrefsSaved(false), 3000);
  }

  async function handlePasswordReset() {
    if (!profile.email) return;
    setResetLoading(true);
    setResetMessage("");
    setResetError("");
    try {
      const res = await requestPasswordReset(profile.email);
      setResetMessage(
        res.message || "If that email exists, a password reset link has been sent."
      );
    } catch (err) {
      setResetError(
        err instanceof ApiError ? err.message : "Failed to request password reset."
      );
    } finally {
      setResetLoading(false);
    }
  }

  async function handleCopyId() {
    try {
      await navigator.clipboard.writeText(profile.id);
      setCopiedId(true);
      setTimeout(() => setCopiedId(false), 2000);
    } catch {
      // ignore clipboard restrictions
    }
  }

  const tierLabel = profile.tier_status
    ? profile.tier_status.charAt(0).toUpperCase() + profile.tier_status.slice(1)
    : "Free";

  return (
    <div className="mt-8 space-y-6 nexa-fade-up">
      <div>
        <h2 className="text-2xl font-bold tracking-tight">Settings</h2>
        <p className="mt-1 text-sm text-slate-400">
          Review your account details, default video settings, and security options.
        </p>
      </div>

      {/* Account Profile */}
      <section className="nexa-card p-6">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/5 pb-4">
          <div>
            <h3 className="text-base font-bold text-white">Account Profile</h3>
            <p className="text-xs text-slate-500">
              Identity and workspace plan associated with your session.
            </p>
          </div>
          <span className="nexa-badge nexa-badge-violet">◈ {tierLabel} Plan</span>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <span className="nexa-section-title block pb-1.5">Full name</span>
            <p className="nexa-input cursor-default opacity-80">
              {profile.full_name || "—"}
            </p>
          </div>
          <div>
            <span className="nexa-section-title block pb-1.5">Email address</span>
            <p className="nexa-input cursor-default opacity-80">{profile.email}</p>
          </div>
          <div className="sm:col-span-2">
            <span className="nexa-section-title block pb-1.5">Account ID</span>
            <div className="flex items-center gap-2">
              <p className="nexa-input cursor-default truncate font-mono text-xs opacity-80">
                {profile.id}
              </p>
              <button
                type="button"
                onClick={handleCopyId}
                className="nexa-button-ghost shrink-0"
              >
                {copiedId ? "✓ Copied" : "Copy"}
              </button>
            </div>
          </div>
        </div>
        <p className="mt-4 text-xs text-slate-500">
          Profile editing is not yet enabled on the backend API and is displayed read-only.
        </p>
      </section>

      {/* Provider API Keys (BYOK) */}
      <section className="nexa-card p-6">
        <div className="border-b border-white/5 pb-4">
          <h3 className="text-base font-bold text-white">AI Provider API Keys</h3>
          <p className="text-xs text-slate-500">
            Save, swap, or clear your own API keys directly here instead of editing{" "}
            <code className="rounded bg-white/5 px-1 py-0.5 text-slate-300">backend/.env</code>.
            Keys are encrypted with AES-256-GCM on the server and never sent back in plaintext.
          </p>
        </div>

        {keyMessage && (
          <p className="mt-4 rounded-xl border border-emerald-400/20 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-200">
            ✓ {keyMessage}
          </p>
        )}
        {keyError && (
          <p
            role="alert"
            className="mt-4 rounded-xl border border-rose-400/20 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-200"
          >
            {keyError}
          </p>
        )}

        <div className="mt-5 space-y-4">
          {PROVIDER_KEY_META.map((meta) => {
            const st = keyStatuses[meta.id];
            const configured = Boolean(st?.configured);
            const busy = keyBusy === meta.id;
            return (
              <div
                key={meta.id}
                className="rounded-xl border border-white/[0.08] bg-white/[0.025] p-4"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <p className="text-sm font-semibold text-white">{meta.name}</p>
                    <p className="mt-0.5 text-[11px] text-slate-400">
                      Models: {meta.models} ·{" "}
                      <a
                        href={meta.docsUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-cyan-300 underline underline-offset-2 hover:text-cyan-200"
                      >
                        Get key at {meta.docsLabel}
                      </a>
                    </p>
                  </div>
                  <div className="flex items-center gap-2">
                    {configured ? (
                      <span className="nexa-badge nexa-badge-emerald">
                        {st?.source === "user" ? "Your key" : "Server key"} {st?.hint ?? ""}
                      </span>
                    ) : (
                      <span className="nexa-badge nexa-badge-amber">Not set</span>
                    )}
                  </div>
                </div>

                <div className="mt-3 flex flex-col gap-2 sm:flex-row">
                  <input
                    id={`provider-key-${meta.id}`}
                    name={`provider_key_${meta.id}`}
                    type="password"
                    autoComplete="off"
                    value={keyDrafts[meta.id] ?? ""}
                    onChange={(e) =>
                      setKeyDrafts((prev) => ({ ...prev, [meta.id]: e.target.value }))
                    }
                    placeholder={
                      configured
                        ? `Enter new key to replace (${st?.hint ?? "saved"})`
                        : meta.placeholder
                    }
                    className="nexa-input flex-1 font-mono text-xs"
                  />
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleSaveProviderKey(meta.id)}
                    className="nexa-button-primary shrink-0 justify-center"
                  >
                    {busy ? <span className="nexa-spinner" /> : "Save key"}
                  </button>
                  {st?.source === "user" && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => handleDeleteProviderKey(meta.id)}
                      className="nexa-button-ghost shrink-0 justify-center border-rose-400/20 text-rose-200 hover:bg-rose-500/15"
                    >
                      Remove
                    </button>
                  )}
                </div>
                <p className="mt-2 text-[11px] text-slate-500">{meta.note}</p>
              </div>
            );
          })}
        </div>
      </section>

      {/* Default Generation Preferences */}
      <form onSubmit={handleSavePreferences} className="nexa-card p-6">
        <div className="border-b border-white/5 pb-4">
          <h3 className="text-base font-bold text-white">Generation Defaults</h3>
          <p className="text-xs text-slate-500">
            Pre-selected options used whenever you open the Create page. Stored locally in your
            browser.
          </p>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2">
          <label className="block">
            <span className="nexa-section-title block pb-1.5">Default duration</span>
            <select
              id="settings-duration"
              name="default_duration_sec"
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
            <span className="nexa-section-title block pb-1.5">Default aspect ratio</span>
            <select
              id="settings-aspect-ratio"
              name="default_aspect_ratio"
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

        <div className="mt-5 flex flex-wrap items-center gap-3">
          <button type="submit" className="nexa-button-primary">
            Save preferences
          </button>
          {prefsSaved && (
            <span className="nexa-badge nexa-badge-emerald">✓ Saved for this browser</span>
          )}
        </div>
      </form>

      {/* Security */}
      <section className="nexa-card p-6">
        <div className="border-b border-white/5 pb-4">
          <h3 className="text-base font-bold text-white">Security</h3>
          <p className="text-xs text-slate-500">
            Request a password reset link or sign out of your current session.
          </p>
        </div>

        <div className="mt-5 flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <p className="text-sm font-medium text-white">Password reset</p>
            <p className="text-xs text-slate-400">
              Send reset instructions to <span className="text-slate-200">{profile.email}</span>.
            </p>
          </div>
          <button
            type="button"
            disabled={resetLoading}
            onClick={handlePasswordReset}
            className="nexa-button-ghost shrink-0"
          >
            {resetLoading ? (
              <>
                <span className="nexa-spinner" /> Sending…
              </>
            ) : (
              "Send reset link"
            )}
          </button>
        </div>

        {resetMessage && (
          <p className="mt-4 rounded-xl border border-emerald-400/20 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-200">
            {resetMessage}
          </p>
        )}
        {resetError && (
          <p
            role="alert"
            className="mt-4 rounded-xl border border-rose-400/20 bg-rose-500/10 px-4 py-3 text-xs text-rose-200"
          >
            {resetError}
          </p>
        )}

        <div className="nexa-divider my-6" />

        <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <p className="text-sm font-medium text-white">Sign out</p>
            <p className="text-xs text-slate-400">
              Clears your session token from this browser.
            </p>
          </div>
          <button
            type="button"
            onClick={logout}
            className="nexa-button-ghost shrink-0 border-rose-400/25 text-rose-200 hover:border-rose-400/50 hover:bg-rose-500/15"
          >
            ↪ Logout
          </button>
        </div>
      </section>
    </div>
  );
}
