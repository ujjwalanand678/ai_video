import { apiFetch } from "./api";

export type ProviderKeyID =
  | "gemini"
  | "json2video"
  | "fal_ai"
  | "pollinations"
  | "huggingface"
  | "runway"
  | "luma"
  | "replicate";

export interface ProviderKeyStatus {
  provider: ProviderKeyID;
  configured: boolean;
  source: "user" | "server" | "none";
  hint?: string;
  updated_at?: string;
}

export interface ProviderKeyMeta {
  id: ProviderKeyID;
  name: string;
  models: string;
  placeholder: string;
  docsUrl: string;
  docsLabel: string;
  note: string;
}

export const PROVIDER_KEY_META: ProviderKeyMeta[] = [
  {
    id: "gemini",
    name: "Google Gemini (Omni 1.2 Flash)",
    models: "Google Flow AI (Gemini Omni 1.2)",
    placeholder: "AIzaSy...",
    docsUrl: "https://aistudio.google.com/apikey",
    docsLabel: "Google AI Studio",
    note: "Uses gemini-omni-1.2-flash with native audio (replaces deprecated veo-3.1-generate-preview).",
  },
  {
    id: "json2video",
    name: "JSON2Video",
    models: "JSON2Video AI (FLUX scene renderer)",
    placeholder: "Paste your JSON2Video API key...",
    docsUrl: "https://json2video.com/dashboard/api-keys/",
    docsLabel: "JSON2Video Dashboard",
    note: "Free trial credits without a credit card. Renders AI scene images (flux-schnell) into MP4.",
  },
  {
    id: "fal_ai",
    name: "fal.ai",
    models: "LTX-Video Fast, Kling 3.0 Standard / Pro",
    placeholder: "fal_id:fal_secret",
    docsUrl: "https://fal.ai/dashboard/keys",
    docsLabel: "fal.ai Dashboard",
    note: "Requires a positive fal.ai account balance.",
  },
  {
    id: "pollinations",
    name: "Pollinations",
    models: "Wan 2.1",
    placeholder: "sk_...",
    docsUrl: "https://enter.pollinations.ai",
    docsLabel: "Pollinations",
    note: "Video models on Pollinations require a paid balance.",
  },
  {
    id: "huggingface",
    name: "Hugging Face",
    models: "FLUX Motion",
    placeholder: "hf_...",
    docsUrl: "https://huggingface.co/settings/tokens",
    docsLabel: "Hugging Face Tokens",
    note: "Free account token with Inference API permission (generates AI image + camera motion).",
  },
  {
    id: "runway",
    name: "Runway (Paid API — gated)",
    models: "Runway Gen-4.5",
    placeholder: "key_...",
    docsUrl: "https://docs.dev.runwayml.com",
    docsLabel: "Runway Developer Portal",
    note: "Stored encrypted for future ALLOW_PAID opt-in. Blocked in FREE_ONLY mode.",
  },
  {
    id: "luma",
    name: "Luma AI (Paid API — gated)",
    models: "Luma Ray",
    placeholder: "luma-...",
    docsUrl: "https://docs.lumalabs.ai",
    docsLabel: "Luma API Docs",
    note: "Stored encrypted for future ALLOW_PAID opt-in. Blocked in FREE_ONLY mode.",
  },
  {
    id: "replicate",
    name: "Replicate (Paid API — gated)",
    models: "Replicate (Wan / LTX)",
    placeholder: "r8_...",
    docsUrl: "https://replicate.com/account/api-tokens",
    docsLabel: "Replicate Tokens",
    note: "Stored encrypted for future ALLOW_PAID opt-in. Blocked in FREE_ONLY mode.",
  },
];

export async function fetchProviderKeys(token: string): Promise<ProviderKeyStatus[]> {
  const res = await apiFetch<{ providers: ProviderKeyStatus[] }>("/user/provider-keys", {}, token);
  return res.providers ?? [];
}

export async function saveProviderKey(
  token: string,
  provider: ProviderKeyID,
  apiKey: string
): Promise<ProviderKeyStatus> {
  return apiFetch<ProviderKeyStatus>(
    `/user/provider-keys/${provider}`,
    {
      method: "PUT",
      body: JSON.stringify({ api_key: apiKey }),
    },
    token
  );
}

export async function deleteProviderKey(
  token: string,
  provider: ProviderKeyID
): Promise<void> {
  await apiFetch(`/user/provider-keys/${provider}`, { method: "DELETE" }, token);
}

export function modelIdToProviderKey(modelId: string): ProviderKeyID | null {
  if (modelId.startsWith("gemini/")) return "gemini";
  if (modelId.startsWith("json2video/")) return "json2video";
  if (modelId.startsWith("fal-ai/")) return "fal_ai";
  if (modelId.startsWith("pollinations/")) return "pollinations";
  if (modelId.startsWith("huggingface/")) return "huggingface";
  if (modelId.startsWith("runway/")) return "runway";
  if (modelId.startsWith("luma/")) return "luma";
  if (modelId.startsWith("replicate/")) return "replicate";
  return null;
}
