-- 0005_add_webhook_dedup.up.sql
-- Adds a provider reference column to credit_ledger so payment webhooks
-- (Stripe/Razorpay) are idempotent: a retried webhook cannot double-credit.
-- NOTE: provider_ref_id is an additive extension over the implementation_plan.md
-- §2 baseline schema, used for payment webhook idempotency and provider
-- transaction tracking. It does not alter any existing column semantics.
-- provider_ref_id stores e.g. 'stripe:cs_test_123' or 'razorpay:pay_123'.

ALTER TABLE credit_ledger
    ADD COLUMN provider_ref_id VARCHAR(255);

CREATE UNIQUE INDEX idx_credit_ledger_provider_ref
    ON credit_ledger (provider_ref_id)
    WHERE provider_ref_id IS NOT NULL;