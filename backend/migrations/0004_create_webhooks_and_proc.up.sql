-- 0004_create_webhooks_and_proc.up.sql
-- Creates failed_webhooks, element_locks tables and the atomic deduct_user_credits
-- stored procedure per implementation_plan.md §2.

-- 7. Failed Webhooks Table (Audit Trail)
CREATE TABLE failed_webhooks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    webhook_url TEXT NOT NULL,
    payload JSONB NOT NULL,
    last_error TEXT,
    retry_count INT DEFAULT 0,
    next_retry_at TIMESTAMP WITH TIME ZONE,
    failed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_failed_webhooks_job_id ON failed_webhooks(job_id);

-- 9. Element Locks Table (FR-2.4)
CREATE TABLE element_locks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL,
    image_url TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_element_locks_user_id ON element_locks(user_id);

-- Atomic Credit Transaction Stored Procedure
CREATE OR REPLACE FUNCTION deduct_user_credits(
    p_user_id UUID,
    p_cost INT,
    p_job_id UUID,
    p_reason VARCHAR
) RETURNS BOOLEAN AS $$
DECLARE
    v_balance INT;
BEGIN
    -- Select for update prevents race conditions on user's credit balance
    SELECT balance INTO v_balance FROM user_credits WHERE user_id = p_user_id FOR UPDATE;

    IF v_balance IS NULL OR v_balance < p_cost THEN
        RETURN FALSE;
    END IF;

    UPDATE user_credits SET balance = balance - p_cost, updated_at = CURRENT_TIMESTAMP WHERE user_id = p_user_id;

    INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
    VALUES (p_user_id, -p_cost, p_reason, p_job_id);

    RETURN TRUE;
END;
$$ LANGUAGE plpgsql;