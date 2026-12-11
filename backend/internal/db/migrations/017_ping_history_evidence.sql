-- Add nullable sample-evidence columns to ping_history.
-- NULL in any of these columns means "evidence unavailable" and is valid for
-- all rows that existed before this migration.  The analytics engine writes
-- these columns when it stores new samples; historical rows are never backfilled.

ALTER TABLE ping_history
    ADD COLUMN IF NOT EXISTS quality            VARCHAR(16),
    ADD COLUMN IF NOT EXISTS reason_code        TEXT,
    ADD COLUMN IF NOT EXISTS threshold_version  INTEGER,
    ADD COLUMN IF NOT EXISTS eff_loss_pct       REAL,
    ADD COLUMN IF NOT EXISTS eff_bad_loss_pct   REAL,
    ADD COLUMN IF NOT EXISTS eff_jitter_ms      REAL,
    ADD COLUMN IF NOT EXISTS eff_bad_jitter_ms  REAL,
    ADD COLUMN IF NOT EXISTS eff_success_pct    REAL;

DO $$
BEGIN
    ALTER TABLE ping_history
        ADD CONSTRAINT ping_history_quality_check
        CHECK (quality IN ('GOOD', 'DEGRADED', 'BAD'));
EXCEPTION
    WHEN duplicate_object THEN NULL;
END $$;
