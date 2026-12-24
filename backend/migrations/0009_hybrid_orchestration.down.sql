-- 0009_hybrid_orchestration.down.sql
DROP TABLE IF EXISTS user_preferences;
DROP TABLE IF EXISTS provider_usage;
DROP TABLE IF EXISTS model_switches;
DROP TABLE IF EXISTS generation_attempts;
DROP TABLE IF EXISTS video_segments;
ALTER TABLE jobs DROP COLUMN IF EXISTS retry_count;
ALTER TABLE jobs DROP COLUMN IF EXISTS actual_cost_usd;
ALTER TABLE jobs DROP COLUMN IF EXISTS model_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS provider_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS parent_video_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS project_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS generation_id;
DROP TABLE IF EXISTS projects;
