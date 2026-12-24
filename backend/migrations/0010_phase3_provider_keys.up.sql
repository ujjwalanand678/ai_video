-- 0010_phase3_provider_keys.up.sql
-- Allows storing AES-256-GCM encrypted BYOK API keys for official paid-gated
-- adapters (runway, luma, replicate). Still strictly blocked in FREE_ONLY mode.

ALTER TABLE provider_keys DROP CONSTRAINT IF EXISTS provider_keys_provider_check;
ALTER TABLE provider_keys
  ADD CONSTRAINT provider_keys_provider_check
  CHECK (provider IN ('gemini', 'fal_ai', 'pollinations', 'huggingface', 'json2video', 'runway', 'luma', 'replicate'));
