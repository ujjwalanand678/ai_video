-- 0007_create_provider_keys.up.sql
-- Stores per-user encrypted BYOK provider API keys (never returned in plaintext).

CREATE TABLE IF NOT EXISTS provider_keys (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider VARCHAR(32) NOT NULL CHECK (provider IN ('gemini', 'fal_ai', 'pollinations', 'huggingface')),
    encrypted_key TEXT NOT NULL,
    key_hint VARCHAR(16) NOT NULL DEFAULT '',
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, provider)
);

CREATE INDEX IF NOT EXISTS idx_provider_keys_user_id ON provider_keys(user_id);
