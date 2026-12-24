"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import { WorkspaceContext } from "@/components/WorkspaceContext";
import { fetchOrchestratorModels } from "@/lib/orchestrator";
import { clearToken, fetchProfile, getStoredToken, UserProfile } from "@/lib/auth";
import { listVideos } from "@/lib/video";

const Spark = () => (
  <span className="inline-flex h-9 w-9 items-center justify-center rounded-xl bg-gradient-to-br from-violet-500 to-indigo-600 text-xl text-white shadow-lg shadow-violet-500/30">
    ✦
  </span>
);

const NAV_ITEMS = [
  { icon: "▦", label: "Create", href: "/dashboard" },
  { icon: "▤", label: "Library", href: "/dashboard/library" },
  { icon: "◈", label: "Models", href: "/dashboard/models" },
  { icon: "⚙", label: "Settings", href: "/dashboard/settings" },
];

function isRouteActive(pathname: string, href: string): boolean {
  if (href === "/dashboard") return pathname === "/dashboard";
  return pathname === href || pathname.startsWith(`${href}/`);
}

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const [token, setToken] = useState<string | null>(null);
  const [profile, setProfile] = useState<UserProfile | null>(null);
  const [videosCount, setVideosCount] = useState(0);
  const [availableModelsCount, setAvailableModelsCount] = useState<number | null>(null);
  const [totalModelsCount, setTotalModelsCount] = useState<number | null>(null);
  const [loading, setLoading] = useState(true);

  const logout = useCallback(() => {
    clearToken();
    router.replace("/");
  }, [router]);

  const refreshProfile = useCallback(async () => {
    const activeToken = getStoredToken();
    if (!activeToken) return;
    try {
      const p = await fetchProfile(activeToken);
      setProfile(p);
    } catch {
      // ignore transient errors; auth check handles hard expiry
    }
  }, []);

  const refreshVideosCount = useCallback(async () => {
    const activeToken = getStoredToken();
    if (!activeToken) return;
    try {
      const lib = await listVideos(activeToken, 1, 1);
      setVideosCount(lib.pagination?.total ?? lib.data.length);
    } catch {
      // ignore transient library errors
    }
  }, []);

  useEffect(() => {
    const stored = getStoredToken();
    if (!stored) {
      router.replace("/");
      return;
    }
    setToken(stored);

    let cancelled = false;
    fetchProfile(stored)
      .then((p) => {
        if (cancelled) return;
        setProfile(p);
        setLoading(false);
      })
      .catch(() => {
        if (cancelled) return;
        clearToken();
        router.replace("/");
      });

    listVideos(stored, 1, 1)
      .then((lib) => {
        if (cancelled) return;
        setVideosCount(lib.pagination?.total ?? lib.data.length);
      })
      .catch(() => undefined);

    fetchOrchestratorModels(stored)
      .then((res) => {
        if (cancelled) return;
        setTotalModelsCount(res.models.length);
        setAvailableModelsCount(
          res.models.filter((m) => m.availability.status === "available").length
        );
      })
      .catch(() => undefined);

    return () => {
      cancelled = true;
    };
  }, [router]);

  if (loading || !profile || !token) {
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

  const firstName = profile.full_name?.split(" ")[0] || profile.email?.split("@")[0] || "Creator";
  const tierLabel = profile.tier_status
    ? profile.tier_status.charAt(0).toUpperCase() + profile.tier_status.slice(1)
    : "Free";
  const activeNav = NAV_ITEMS.find((item) => isRouteActive(pathname, item.href));

  return (
    <WorkspaceContext.Provider
      value={{
        token,
        profile,
        videosCount,
        setVideosCount,
        refreshProfile,
        refreshVideosCount,
        logout,
      }}
    >
      <main className="relative min-h-screen overflow-hidden bg-[#090b18] text-white">
        {/* Ambient background */}
        <div className="nexa-orb left-[-12rem] top-[-10rem] bg-violet-600" />
        <div className="nexa-orb bottom-[-14rem] right-[-8rem] bg-cyan-500" />
        <div className="nexa-orb left-[30%] top-[40%] bg-fuchsia-600 opacity-10" />

        <div className="relative mx-auto flex min-h-screen max-w-[1400px]">
          {/* ── Sidebar ─────────────────────────────── */}
          <aside className="nexa-sidebar sticky top-0 hidden h-screen w-60 shrink-0 px-4 py-6 lg:flex">
            <Link href="/dashboard" className="flex items-center gap-3 px-2">
              <Spark />
              <span className="text-lg font-bold tracking-[.18em]">NEXA</span>
            </Link>

            <nav aria-label="Workspace navigation" className="mt-10 flex flex-col gap-1.5">
              <p className="nexa-section-title px-3 pb-2">Workspace</p>
              {NAV_ITEMS.map((item) => {
                const active = isRouteActive(pathname, item.href);
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    aria-current={active ? "page" : undefined}
                    className={`nexa-nav-item ${active ? "active" : ""}`}
                  >
                    <span className="text-base opacity-80">{item.icon}</span>
                    {item.label}
                  </Link>
                );
              })}
            </nav>

            <div className="mt-auto">
              <Link
                href="/dashboard/models"
                className="nexa-card block p-4 transition hover:border-violet-400/35"
              >
                <p className="text-[.68rem] font-semibold uppercase tracking-wider text-slate-500">
                  Models
                </p>
                <p className="mt-1 text-2xl font-bold text-white">
                  {availableModelsCount ?? "—"}
                </p>
                <p className="mt-1 text-[.68rem] text-slate-400">
                  available now{totalModelsCount !== null ? ` · ${totalModelsCount} total` : ""}
                </p>
                <p className="mt-2.5 text-[.68rem] text-slate-500">Browse all AI models →</p>
              </Link>
              <button
                type="button"
                onClick={logout}
                className="nexa-button-ghost mt-3 w-full justify-center"
              >
                <span>↪</span> Logout
              </button>
            </div>
          </aside>

          {/* ── Main content ────────────────────────── */}
          <div className="flex min-w-0 flex-1 flex-col px-5 py-6 sm:px-8 lg:px-10">
            {/* Top bar */}
            <header className="flex items-center justify-between gap-4">
              <div className="min-w-0">
                <p className="text-sm text-slate-400">
                  {activeNav ? `${activeNav.label} · Welcome back,` : "Welcome back,"}
                </p>
                <h1 className="mt-0.5 truncate text-2xl font-bold tracking-tight">
                  <span className="nexa-gradient">{firstName}</span> 👋
                </h1>
              </div>
              <div className="flex shrink-0 items-center gap-3">
                <Link
                  href="/dashboard/models"
                  title={`${profile.credits_left ?? 0} credits available`}
                  className="nexa-badge nexa-badge-violet hover:brightness-110"
                >
                  ◈ {tierLabel}
                </Link>
                <Link
                  href="/dashboard/settings"
                  aria-label="Account settings"
                  className="flex h-10 w-10 items-center justify-center rounded-full bg-gradient-to-br from-violet-500 to-indigo-600 text-sm font-bold text-white shadow-lg shadow-violet-500/25 transition hover:scale-105"
                >
                  {firstName.charAt(0).toUpperCase()}
                </Link>
              </div>
            </header>

            {/* Mobile nav */}
            <nav aria-label="Mobile workspace navigation" className="mt-5 flex gap-2 overflow-x-auto pb-1 lg:hidden">
              {NAV_ITEMS.map((item) => {
                const active = isRouteActive(pathname, item.href);
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    aria-current={active ? "page" : undefined}
                    className={`nexa-badge whitespace-nowrap ${
                      active ? "nexa-badge-violet" : "nexa-badge-slate"
                    }`}
                  >
                    {item.icon} {item.label}
                  </Link>
                );
              })}
            </nav>

            <div className="flex-1">{children}</div>

            <footer className="mt-12 border-t border-white/5 pb-4 pt-6 text-center text-xs text-slate-600">
              © {new Date().getFullYear()} NEXA · Creative intelligence
            </footer>
          </div>
        </div>
      </main>
    </WorkspaceContext.Provider>
  );
}
