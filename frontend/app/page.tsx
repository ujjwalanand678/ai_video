"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";

import { ApiError } from "@/lib/api";
import { fetchProfile, getStoredToken, login } from "@/lib/auth";

const Spark = () => <span className="inline-flex h-9 w-9 items-center justify-center rounded-xl bg-violet-500 text-xl text-white shadow-lg shadow-violet-500/30">✦</span>;

export default function LoginPage() {
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    const token = getStoredToken();
    if (token) fetchProfile(token).then(() => router.replace("/dashboard")).catch(() => undefined);
  }, [router]);

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault(); setError("");
    if (!email.trim() || !password) return setError("Enter your email and password to continue.");
    setLoading(true);
    try { await login(email.trim(), password); router.replace("/dashboard"); }
    catch (err) { setError(err instanceof ApiError ? err.message : "Unable to reach NEXA. Please try again."); }
    finally { setLoading(false); }
  }

  return (
    <main className="relative min-h-screen overflow-hidden bg-[#090b18] px-5 py-6 text-white">
      <div className="nexa-orb left-[-10rem] top-[-8rem] bg-violet-600" /><div className="nexa-orb bottom-[-12rem] right-[-6rem] bg-cyan-500" />
      <div className="relative mx-auto grid min-h-[calc(100vh-3rem)] max-w-6xl overflow-hidden rounded-[2rem] border border-white/10 bg-white/[0.035] shadow-2xl shadow-black/40 backdrop-blur-xl lg:grid-cols-[1.18fr_.82fr]">
        <section className="flex flex-col justify-between p-8 sm:p-12">
          <div className="flex items-center gap-3"><Spark /><span className="text-xl font-bold tracking-[.18em]">NEXA</span></div>
          <div className="my-16 max-w-xl lg:my-0">
            <p className="mb-5 inline-flex rounded-full border border-violet-300/20 bg-violet-400/10 px-3 py-1 text-xs font-medium tracking-wide text-violet-200">NEXT-GENERATION VIDEO CREATION</p>
            <h1 className="text-4xl font-semibold leading-[1.05] tracking-tight sm:text-6xl">Create motion from <span className="nexa-gradient">a single idea.</span></h1>
            <p className="mt-6 max-w-md text-base leading-7 text-slate-300">Turn a reference image and a prompt into beautiful video—simply, quickly, and entirely in one workspace.</p>
            <div className="mt-10 grid max-w-md grid-cols-3 gap-3 text-center text-xs text-slate-300"><div className="nexa-stat"><b>01</b><span>Upload</span></div><div className="nexa-stat"><b>02</b><span>Describe</span></div><div className="nexa-stat"><b>03</b><span>Create</span></div></div>
          </div>
          <p className="text-sm text-slate-500">© {new Date().getFullYear()} NEXA · Creative intelligence</p>
        </section>
        <section className="flex items-center bg-white/[0.045] p-6 sm:p-10">
          <div className="w-full rounded-3xl border border-white/10 bg-[#111426]/85 p-7 shadow-xl sm:p-9">
            <div className="mb-8"><p className="text-sm font-medium text-violet-300">Welcome back</p><h2 className="mt-2 text-3xl font-semibold tracking-tight">Sign in to NEXA</h2><p className="mt-2 text-sm text-slate-400">Your next video is one prompt away.</p></div>
            <form onSubmit={onSubmit} className="space-y-5">
              <label className="block text-sm font-medium text-slate-200">Email<input id="email" type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@example.com" className="nexa-input mt-2" /></label>
              <label className="block text-sm font-medium text-slate-200">Password<input id="password" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="••••••••" className="nexa-input mt-2" /></label>
              {error && <p role="alert" className="rounded-xl border border-rose-400/20 bg-rose-500/10 px-3 py-2 text-sm text-rose-200">{error}</p>}
              <button type="submit" disabled={loading} className="nexa-button">{loading ? "Signing you in…" : "Continue to NEXA"}<span>→</span></button>
            </form>
            <p className="mt-7 text-center text-sm text-slate-400">New to NEXA? <Link href="/register" className="font-medium text-violet-300 hover:text-violet-200">Create an account</Link></p>
          </div>
        </section>
      </div>
    </main>
  );
}
