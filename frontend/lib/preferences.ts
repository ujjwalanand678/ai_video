export type AspectRatioOption = "16:9" | "9:16" | "1:1";
export type DurationOption = 5 | 10 | 15;

export interface GenerationPreferences {
  defaultAspectRatio: AspectRatioOption;
  defaultDurationSec: DurationOption;
}

const PREFS_KEY = "nexa_generation_prefs";

export const DEFAULT_PREFERENCES: GenerationPreferences = {
  defaultAspectRatio: "16:9",
  defaultDurationSec: 5,
};

const VALID_ASPECT_RATIOS = new Set<AspectRatioOption>(["16:9", "9:16", "1:1"]);
const VALID_DURATIONS = new Set<DurationOption>([5, 10, 15]);

export function loadPreferences(): GenerationPreferences {
  if (typeof window === "undefined") return DEFAULT_PREFERENCES;
  try {
    const raw = localStorage.getItem(PREFS_KEY);
    if (!raw) return DEFAULT_PREFERENCES;
    const parsed = JSON.parse(raw) as Partial<GenerationPreferences>;
    return {
      defaultAspectRatio:
        parsed.defaultAspectRatio && VALID_ASPECT_RATIOS.has(parsed.defaultAspectRatio)
          ? parsed.defaultAspectRatio
          : DEFAULT_PREFERENCES.defaultAspectRatio,
      defaultDurationSec:
        parsed.defaultDurationSec && VALID_DURATIONS.has(parsed.defaultDurationSec)
          ? parsed.defaultDurationSec
          : DEFAULT_PREFERENCES.defaultDurationSec,
    };
  } catch {
    return DEFAULT_PREFERENCES;
  }
}

export function savePreferences(prefs: GenerationPreferences): void {
  if (typeof window === "undefined") return;
  localStorage.setItem(PREFS_KEY, JSON.stringify(prefs));
}

// Mirrors backend/internal/handlers/real.go credit cost formula.
export function estimateCreditsCost(durationSec: number): number {
  const cost = 10 + Math.floor((durationSec - 5) / 5) * 2;
  return cost < 10 ? 10 : cost;
}
