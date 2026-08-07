-- 0003_create_jobs.up.sql
-- Creates jobs and videos tables per implementation_plan.md §2.

-- 5. Jobs Table (Async Processing Lifecycle Tracker)
CREATE TYPE job_type_enum AS ENUM ('text_to_video', 'image_to_video', 'video_to_video', 'video_edit');
CREATE TYPE job_status_enum AS ENUM ('QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED');
CREATE TABLE jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type job_type_enum NOT NULL,
    status job_status_enum NOT NULL DEFAULT 'QUEUED',
    progress INT NOT NULL DEFAULT 0 CHECK (progress >= 0 AND progress <= 100),
    credits_cost INT NOT NULL,
    prompt TEXT,
    settings JSONB NOT NULL DEFAULT '{}'::jsonb, -- aspect_ratio, quality_tier, duration, provider, element_lock_id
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