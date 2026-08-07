-- 0001_create_users.down.sql
-- Reverts 0001_create_users.up.sql.

DROP INDEX IF EXISTS idx_password_resets_token_hash;
DROP TABLE IF EXISTS password_resets;
DROP INDEX IF EXISTS idx_users_google_id;
DROP INDEX IF EXISTS idx_users_email;
DROP TABLE IF EXISTS users;