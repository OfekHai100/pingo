-- Migration 023: report_schedules table
-- Recurring report schedules. Each schedule owns a recurrence rule
-- and creates ordinary user-owned report_jobs at each due time.
-- Scope is revalidated at execution time; historical snapshots never grant current access.

CREATE TABLE IF NOT EXISTS report_schedules (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    title               TEXT        NOT NULL,
    type                TEXT        NOT NULL,
    scope               JSONB       NOT NULL DEFAULT '{"kind":"all"}'::jsonb,
    timezone            TEXT        NOT NULL DEFAULT 'UTC',
    recur_period        TEXT        NOT NULL, -- shift_12h | daily | weekly_sunday | monthly
    partial             BOOLEAN     NOT NULL DEFAULT FALSE,
    include_comparison  BOOLEAN     NOT NULL DEFAULT FALSE,
    include_baseline    BOOLEAN     NOT NULL DEFAULT FALSE,
    include_raw_samples BOOLEAN     NOT NULL DEFAULT FALSE,
    critical_only       BOOLEAN     NOT NULL DEFAULT FALSE,
    exclude_muted       BOOLEAN     NOT NULL DEFAULT FALSE,
    recipients          JSONB,               -- [{type,address},...] delivery targets
    paused              BOOLEAN     NOT NULL DEFAULT FALSE,
    next_run_at         TIMESTAMPTZ,         -- NULL while a run is being claimed
    last_run_at         TIMESTAMPTZ,
    last_job_id         UUID        REFERENCES report_jobs(id) ON DELETE SET NULL,
    last_error_code     TEXT,
    last_error_msg      TEXT,
    owner_id            BIGINT      NOT NULL, -- no FK so user deletion does not cascade
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Efficient lookup for due schedules in the scheduler loop.
CREATE INDEX IF NOT EXISTS report_schedules_due_idx
    ON report_schedules(next_run_at)
    WHERE NOT paused AND next_run_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS report_schedules_owner_idx
    ON report_schedules(owner_id);
