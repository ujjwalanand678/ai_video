-- 0009_hybrid_orchestration.up.sql
-- Additive schema for multi-provider orchestration, projects, generation
-- attempts, model switching history, provider usage, and video segments.

CREATE TABLE IF NOT EXISTS projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name VARCHAR(150) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    default_aspect_ratio VARCHAR(20) NOT NULL DEFAULT '16:9',
    default_resolution VARCHAR(20) NOT NULL DEFAULT '720p',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_projects_user_id ON projects(user_id);

-- Backwards-compatible linking columns on jobs
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS generation_id UUID;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS project_id UUID REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS parent_video_id UUID REFERENCES videos(id) ON DELETE SET NULL;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS provider_id VARCHAR(50);
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS model_id VARCHAR(120);
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS actual_cost_usd NUMERIC(10, 4) NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS retry_count INT NOT NULL DEFAULT 0;
UPDATE jobs SET generation_id = id WHERE generation_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_jobs_generation_id ON jobs(generation_id);
CREATE INDEX IF NOT EXISTS idx_jobs_project_id ON jobs(project_id);

-- Ordered timeline segments + cross-model continuation lineage
CREATE TABLE IF NOT EXISTS video_segments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
    video_id UUID NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
    parent_video_id UUID REFERENCES videos(id) ON DELETE SET NULL,
    sequence_order INT NOT NULL DEFAULT 0,
    start_frame_url TEXT NOT NULL DEFAULT '',
    end_frame_url TEXT NOT NULL DEFAULT '',
    trim_start_ms INT NOT NULL DEFAULT 0,
    trim_end_ms INT NOT NULL DEFAULT 0,
    prompt TEXT NOT NULL DEFAULT '',
    model_id VARCHAR(120) NOT NULL DEFAULT '',
    continuity_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_video_segments_project_id ON video_segments(project_id, sequence_order);

-- Individual provider execution attempts tied together by generation_id
CREATE TABLE IF NOT EXISTS generation_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    generation_id UUID NOT NULL,
    job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider_id VARCHAR(50) NOT NULL,
    model_id VARCHAR(120) NOT NULL,
    attempt_number INT NOT NULL,
    status VARCHAR(32) NOT NULL,
    error_class VARCHAR(40) NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    actual_cost_usd NUMERIC(10, 4) NOT NULL DEFAULT 0,
    started_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at TIMESTAMP WITH TIME ZONE
);
CREATE INDEX IF NOT EXISTS idx_generation_attempts_gen_id ON generation_attempts(generation_id);
CREATE INDEX IF NOT EXISTS idx_generation_attempts_job_id ON generation_attempts(job_id);

-- Audit log for automatic and manual model switches
CREATE TABLE IF NOT EXISTS model_switches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    generation_id UUID NOT NULL,
    job_id UUID NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    from_provider VARCHAR(50) NOT NULL,
    from_model VARCHAR(120) NOT NULL,
    to_provider VARCHAR(50) NOT NULL,
    to_model VARCHAR(120) NOT NULL,
    reason TEXT NOT NULL,
    error_class VARCHAR(40) NOT NULL DEFAULT '',
    automatic BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_model_switches_gen_id ON model_switches(generation_id);

-- Daily per-user/provider usage tracking
CREATE TABLE IF NOT EXISTS provider_usage (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider_id VARCHAR(50) NOT NULL,
    model_id VARCHAR(120) NOT NULL,
    usage_date DATE NOT NULL DEFAULT CURRENT_DATE,
    requests_count INT NOT NULL DEFAULT 0,
    success_count INT NOT NULL DEFAULT 0,
    failure_count INT NOT NULL DEFAULT 0,
    estimated_cost_usd NUMERIC(10, 4) NOT NULL DEFAULT 0,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (user_id, provider_id, model_id, usage_date)
);
CREATE INDEX IF NOT EXISTS idx_provider_usage_user_date ON provider_usage(user_id, usage_date DESC);

-- User orchestration preferences (e.g., auto-fallback toggle)
CREATE TABLE IF NOT EXISTS user_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    auto_switch_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    preferred_model_id VARCHAR(120) NOT NULL DEFAULT 'local-ffmpeg/zoompan-v1',
    default_resolution VARCHAR(20) NOT NULL DEFAULT '720p',
    default_aspect_ratio VARCHAR(20) NOT NULL DEFAULT '16:9',
    default_duration_sec INT NOT NULL DEFAULT 5,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
