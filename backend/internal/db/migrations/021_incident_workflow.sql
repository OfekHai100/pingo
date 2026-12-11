-- Adds technician-owned workflow fields to incidents.
-- Only these columns may be updated via PATCH /api/analytics/incidents/:id.
-- Computed columns (status, started_at, ended_at, duration_seconds, sample_count)
-- remain read-only; they are set by the analytics engine.

ALTER TABLE incidents
    ADD COLUMN IF NOT EXISTS acknowledged_at  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS acknowledged_by  BIGINT,
    ADD COLUMN IF NOT EXISTS notes            TEXT,
    ADD COLUMN IF NOT EXISTS resolution       TEXT,
    ADD COLUMN IF NOT EXISTS confirmed_cause  TEXT,
    ADD COLUMN IF NOT EXISTS updated_at       TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS updated_by       BIGINT;
