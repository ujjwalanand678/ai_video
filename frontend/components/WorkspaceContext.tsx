"use client";

import { createContext, useContext } from "react";

import type { UserProfile } from "@/lib/auth";

export interface WorkspaceContextValue {
  token: string;
  profile: UserProfile;
  videosCount: number;
  setVideosCount: (count: number) => void;
  refreshProfile: () => Promise<void>;
  refreshVideosCount: () => Promise<void>;
  logout: () => void;
}

export const WorkspaceContext = createContext<WorkspaceContextValue | null>(null);

export function useWorkspace(): WorkspaceContextValue {
  const ctx = useContext(WorkspaceContext);
  if (!ctx) {
    throw new Error("useWorkspace must be used inside WorkspaceContext.Provider");
  }
  return ctx;
}
