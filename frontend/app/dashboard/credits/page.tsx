"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

export default function CreditsRedirectPage() {
  const router = useRouter();

  useEffect(() => {
    router.replace("/dashboard/models");
  }, [router]);

  return (
    <div className="nexa-card mt-8 flex flex-col items-center justify-center gap-3 py-20">
      <div className="nexa-spinner h-7 w-7" />
      <p className="text-sm text-slate-400">Redirecting to Models…</p>
    </div>
  );
}
