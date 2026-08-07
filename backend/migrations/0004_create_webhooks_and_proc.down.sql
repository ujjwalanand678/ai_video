-- 0004_create_webhooks_and_proc.down.sql
-- Reverts 0004_create_webhooks_and_proc.up.sql.

DROP FUNCTION IF EXISTS deduct_user_credits(UUID, INT, UUID, VARCHAR);

DROP INDEX IF EXISTS idx_element_locks_user_id;
DROP TABLE IF EXISTS element_locks;

DROP INDEX IF EXISTS idx_failed_webhooks_job_id;
DROP TABLE IF EXISTS failed_webhooks;