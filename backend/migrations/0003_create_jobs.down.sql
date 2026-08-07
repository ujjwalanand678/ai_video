-- 0003_create_jobs.down.sql
-- Reverts 0003_create_jobs.up.sql.

DROP INDEX IF EXISTS idx_videos_created_at;
DROP INDEX IF EXISTS idx_videos_user_id;
DROP TABLE IF EXISTS videos;
DROP INDEX IF EXISTS idx_jobs_status;
DROP INDEX IF EXISTS idx_jobs_user_id;
DROP TABLE IF EXISTS jobs;
DROP TYPE IF EXISTS job_status_enum;
DROP TYPE IF EXISTS job_type_enum;
