-- 0008_add_json2video_provider.up.sql
-- Allows storing encrypted BYOK API keys for json2video.

ALTER TABLE provider_keys DROP CONSTRAINT IF EXISTS provider_keys_provider_check;
ALTER TABLE provider_keys
  ADD CONSTRAINT provider_keys_provider_check
  CHECK (provider IN ('gemini', 'fal_ai', 'pollinations', 'huggingface', 'json2video'));
