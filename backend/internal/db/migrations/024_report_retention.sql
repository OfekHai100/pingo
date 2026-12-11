-- Migration 024: report retention
-- Adds retain_until to report_jobs so the retention worker can find and
-- purge old completed jobs without touching running or queued ones.
-- NULL means keep forever (no automated retention).

ALTER TABLE report_jobs
    ADD COLUMN IF NOT EXISTS retain_until TIMESTAMPTZ;

-- Partial index used by the retention worker to find expired terminal jobs.
CREATE INDEX IF NOT EXISTS report_jobs_retention_idx
    ON report_jobs(retain_until)
    WHERE retain_until IS NOT NULL
      AND status NOT IN ('queued', 'running');
