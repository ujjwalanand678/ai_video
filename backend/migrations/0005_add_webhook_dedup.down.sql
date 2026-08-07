-- 0005_add_webhook_dedup.down.sql
DROP INDEX IF EXISTS idx_credit_ledger_provider_ref;
ALTER TABLE credit_ledger DROP COLUMN IF EXISTS provider_ref_id;