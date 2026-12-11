-- report_jobs: persistent async report job queue.
-- requester_id / owner_id are BIGINT without FK constraints so that deleting a
-- user account does not cascade-delete historical report records.

CREATE TABLE IF NOT EXISTS report_jobs (
    id                UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    title             TEXT         NOT NULL,
    type              TEXT         NOT NULL,
    scope             JSONB        NOT NULL DEFAULT '{}',
    period_start      TIMESTAMPTZ  NOT NULL,
    period_end        TIMESTAMPTZ  NOT NULL,
    timezone          TEXT         NOT NULL DEFAULT 'UTC',
    partial           BOOLEAN      NOT NULL DEFAULT FALSE,
    status            TEXT         NOT NULL DEFAULT 'queued'
                          CONSTRAINT report_jobs_status_check
                          CHECK (status IN ('queued','running','complete','partial','failed','cancelled')),
    progress          JSONB        NOT NULL DEFAULT '{}',
    cancel_requested  BOOLEAN      NOT NULL DEFAULT FALSE,
    analysis          JSONB,
    coverage          JSONB,
    generator_version INT          NOT NULL DEFAULT 1,
    error_code        TEXT,
    error_message     TEXT,
    requester_id      BIGINT       NOT NULL,
    owner_id          BIGINT       NOT NULL,
    claimed_by        TEXT,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    claimed_at        TIMESTAMPTZ,
    started_at        TIMESTAMPTZ,
    completed_at      TIMESTAMPTZ
);

-- Partial index for worker claiming: only queued jobs are candidates and they
-- are claimed oldest-first, so we order by created_at ascending.
CREATE INDEX IF NOT EXISTS idx_report_jobs_queued
    ON report_jobs (created_at ASC)
    WHERE status = 'queued';

-- Per-owner listing: users list their own jobs newest-first.
CREATE INDEX IF NOT EXISTS idx_report_jobs_owner_created
    ON report_jobs (owner_id, created_at DESC);

-- Stale-job recovery scan: find running jobs not updated recently.
CREATE INDEX IF NOT EXISTS idx_report_jobs_running_updated
    ON report_jobs (updated_at)
    WHERE status = 'running';

-- report_artifacts: output files produced by a completed report job.
-- Deleted automatically when the parent job is deleted (ON DELETE CASCADE).

CREATE TABLE IF NOT EXISTS report_artifacts (
    id           UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id       UUID        NOT NULL REFERENCES report_jobs(id) ON DELETE CASCADE,
    format       TEXT        NOT NULL,
    storage_key  TEXT        NOT NULL UNIQUE,
    size_bytes   BIGINT,
    checksum     TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_report_artifacts_job
    ON report_artifacts (job_id);

-- report_dimension_snapshots: point-in-time device metadata captured at job
-- creation so reports can label rows with the names that were active during the
-- reporting period even after they later change.
-- target_id / device_id are not FK-constrained for the same reason as incidents.

CREATE TABLE IF NOT EXISTS report_dimension_snapshots (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id         UUID        NOT NULL REFERENCES report_jobs(id) ON DELETE CASCADE,
    target_id      BIGINT      NOT NULL,
    device_id      BIGINT      NOT NULL,
    device_name    TEXT        NOT NULL,
    panel_name     TEXT,
    dashboard_name TEXT,
    user_id        BIGINT,
    snapshot_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_report_dim_snapshots_job
    ON report_dimension_snapshots (job_id);

CREATE INDEX IF NOT EXISTS idx_report_dim_snapshots_target
    ON report_dimension_snapshots (target_id);
