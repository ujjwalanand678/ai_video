# Database Design & Schema Specifications

**Project**: AI Video Generator Platform  
**Database**: PostgreSQL 16  
**ORM**: GORM (Go) / Native SQL Migrations  
**Document Version**: 1.0.0  

---

## 1. Entity Relationship Diagram (ERD)

```text
+-------------------+        +-------------------+        +-------------------+
|       users       |        |   user_credits    |        |   subscriptions   |
+-------------------+        +-------------------+        +-------------------+
| id (UUID, PK)     |1  --  1| user_id (UUID, FK)|    1  | id (UUID, PK)     |
| email (VARCHAR)   |        | balance (INT)     |   ---  | user_id (UUID, FK)|
| password_hash     |        | updated_at (TS)   |    1   | plan_tier (ENUM)  |
| google_id (VARCHAR|        +-------------------+        | stripe_sub_id     |
| created_at (TS)   |                                     | status (VARCHAR)  |
+-------------------+                                     +-------------------+
        |
        | 1
        |
        | N
+-------------------+        +-------------------+        +-------------------+
|       jobs        |        |      videos       |        |   credit_ledger   |
+-------------------+        +-------------------+        +-------------------+
| id (UUID, PK)     |1  --  1| id (UUID, PK)     |        | id (UUID, PK)     |
| user_id (UUID, FK)|        | job_id (UUID, FK) |        | user_id (UUID, FK)|
| type (ENUM)       |        | user_id (UUID, FK)|        | amount (INT)      |
| status (ENUM)     |        | video_url (TEXT)  |        | reason (VARCHAR)  |
| credits_cost (INT)|        | poster_url (TEXT) |        | created_at (TS)   |
| created_at (TS)   |        | duration (INT)    |        +-------------------+
+-------------------+        +-------------------+
```

---

## 2. Complete SQL Migration Schema (`schema.sql`)

```sql
-- Enable UUID extension
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 1. Users Table
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255),
    google_id VARCHAR(255) UNIQUE,
    full_name VARCHAR(100),
    avatar_url TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_google_id ON users(google_id);

-- 2. User Credits Balance Table
CREATE TABLE user_credits (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    balance INT NOT NULL DEFAULT 50 CHECK (balance >= 0),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- 3. Subscriptions Table
CREATE TYPE plan_tier_enum AS ENUM ('free', 'pro', 'premium');

CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    plan_tier plan_tier_enum NOT NULL DEFAULT 'free',
    stripe_customer_id VARCHAR(255),
    stripe_subscription_id VARCHAR(255) UNIQUE,
    status VARCHAR(50) NOT NULL DEFAULT 'active',
    current_period_start TIMESTAMP WITH TIME ZONE,
    current_period_end TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_subscriptions_user_id ON subscriptions(user_id);

-- 4. Credit Ledger Table (Audit Log)
CREATE TABLE credit_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount INT NOT NULL, -- Positive for top-ups/refunds, negative for video generation
    reason VARCHAR(255) NOT NULL, -- 'SIGNUP_BONUS', 'VIDEO_GEN_KLIING', 'REFUND_TIMEOUT', 'STRIPE_TOPUP'
    reference_id UUID, -- Optional foreign key to job_id or payment_id
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_credit_ledger_user_id ON credit_ledger(user_id);

### Phase 2 Extensions (additive, over `implementation_plan.md` §2 baseline)

Migration `0005_add_webhook_dedup.up.sql` adds `credit_ledger.provider_ref_id`:

* `credit_ledger.provider_ref_id VARCHAR(255)` — provider-scoped transaction
  reference (e.g. `stripe:cs_test_123`, `razorpay:pay_123`). Used for payment
  webhook **idempotency** and provider transaction tracking. A retried webhook
  hits the unique partial index below and is treated as a duplicate.
* Partial unique index:
  ```sql
  CREATE UNIQUE INDEX idx_credit_ledger_provider_ref
      ON credit_ledger (provider_ref_id)
      WHERE provider_ref_id IS NOT NULL;
  ```

Migration `0006_subscription_active_unique.up.sql` guarantees one active
subscription per user (prevents duplicates from concurrently processed
webhooks):

```sql
CREATE UNIQUE INDEX idx_subscriptions_active_user
    ON subscriptions(user_id)
    WHERE status = 'active';
```

`PaymentService.ApplyTopUp` combines this index with a single
`INSERT ... ON CONFLICT (user_id) WHERE status = 'active' DO UPDATE ...`
upsert so the balance top-up, ledger audit row, and subscription upgrade
commit atomically.

-- 5. Jobs Table (Async Processing Lifecycle Tracker)
CREATE TYPE job_type_enum AS ENUM ('text_to_video', 'image_to_video', 'video_to_video', 'video_edit');
CREATE TYPE job_status_enum AS ENUM ('QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED');

CREATE TABLE jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type job_type_enum NOT NULL,
    status job_status_enum NOT NULL DEFAULT 'QUEUED',
    progress INT NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 100),
    credits_cost INT NOT NULL,
    prompt TEXT,
    settings JSONB NOT NULL DEFAULT '{}'::jsonb, -- aspect_ratio, quality_tier, duration, provider
    error_message TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_jobs_user_id ON jobs(user_id);
CREATE INDEX idx_jobs_status ON jobs(status);

-- 6. Videos Table (Generated Output Metadata)
CREATE TABLE videos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id UUID UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    video_url TEXT NOT NULL,
    poster_url TEXT NOT NULL,
    duration INT NOT NULL, -- in seconds
    aspect_ratio VARCHAR(20) NOT NULL DEFAULT '16:9',
    resolution VARCHAR(20) NOT NULL DEFAULT '1080p',
    provider_used VARCHAR(50) NOT NULL,
    watermarked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_videos_user_id ON videos(user_id);
CREATE INDEX idx_videos_created_at ON videos(created_at DESC);
```

---

## 3. Credit Deduction & Refund Stored Procedures

### Atomic Credit Deduction Function
```sql
CREATE OR REPLACE FUNCTION deduct_user_credits(
    p_user_id UUID,
    p_cost INT,
    p_job_id UUID,
    p_reason VARCHAR
) RETURNS BOOLEAN AS $$
DECLARE
    v_balance INT;
BEGIN
    -- Lock row for update to prevent race conditions
    SELECT balance INTO v_balance FROM user_credits WHERE user_id = p_user_id FOR UPDATE;
    
    IF v_balance IS NULL OR v_balance < p_cost THEN
        RETURN FALSE;
    END IF;
    
    -- Deduct credits
    UPDATE user_credits SET balance = balance - p_cost, updated_at = CURRENT_TIMESTAMP WHERE user_id = p_user_id;
    
    -- Log transaction in ledger
    INSERT INTO credit_ledger (user_id, amount, reason, reference_id)
    VALUES (p_user_id, -p_cost, p_reason, p_job_id);
    
    RETURN TRUE;
END;
$$ LANGUAGE plpgsql;
```
