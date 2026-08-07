-- 0002_create_credits.down.sql
-- Reverts 0002_create_credits.up.sql.

DROP INDEX IF EXISTS idx_credit_ledger_user_id;
DROP TABLE IF EXISTS credit_ledger;
DROP INDEX IF EXISTS idx_subscriptions_user_id;
DROP TABLE IF EXISTS subscriptions;
DROP TYPE IF EXISTS plan_tier_enum;
DROP TABLE IF EXISTS user_credits;