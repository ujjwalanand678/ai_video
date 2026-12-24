-- 0010_phase3_provider_keys.down.sql
DELETE FROM provider_keys WHERE provider IN ('runway', 'luma', 'replicate');
ALTER TABLE provider_keys DROP CONSTRAINT IF EXISTS provider_keys_provider_check;
ALTER TABLE provider_keys
  ADD CONSTRAINT provider_keys_provider_check
  CHECK (provider IN ('gemini', 'fal_ai', 'pollinations', 'huggingface', 'json2video'));
