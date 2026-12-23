-- 0008_add_json2video_provider.down.sql
DELETE FROM provider_keys WHERE provider = 'json2video';
ALTER TABLE provider_keys DROP CONSTRAINT IF EXISTS provider_keys_provider_check;
ALTER TABLE provider_keys
  ADD CONSTRAINT provider_keys_provider_check
  CHECK (provider IN ('gemini', 'fal_ai', 'pollinations', 'huggingface'));
