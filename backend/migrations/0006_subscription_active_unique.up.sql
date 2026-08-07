-- 0006_subscription_active_unique.up.sql
-- Prevents two concurrently processed payments from creating duplicate active
-- subscription rows for the same user (races in payment_service.ApplyTopUp).
-- NOTE: run the dedup query below before applying in production if rows exist:
--   SELECT user_id, COUNT(*) FROM subscriptions WHERE status='active'
--   GROUP BY user_id HAVING COUNT(*) > 1;
CREATE UNIQUE INDEX IF NOT EXISTS idx_subscriptions_active_user
    ON subscriptions(user_id)
    WHERE status = 'active';