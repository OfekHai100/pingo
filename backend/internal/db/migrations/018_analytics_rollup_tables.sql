-- target_hourly_rollup: versioned sub-day analytics computed by the analytics
-- engine.  target_id is intentionally not a foreign key so that deleting a
-- device alias or target does not cascade-delete authoritative analytics.

CREATE TABLE IF NOT EXISTS target_hourly_rollup (
    target_id            BIGINT       NOT NULL,
    hour                 TIMESTAMPTZ  NOT NULL,
    aggregation_version  INTEGER      NOT NULL DEFAULT 1,

    -- Time accounting (seconds); NULL means not yet computed.
    status_up_seconds         REAL,
    status_flickering_seconds REAL,
    status_down_seconds       REAL,
    status_unknown_seconds    REAL,
    quality_good_seconds      REAL,
    quality_degraded_seconds  REAL,
    quality_bad_seconds       REAL,
    observed_seconds          REAL,
    no_data_seconds           REAL,
    coverage_ratio            REAL,

    -- Sample boundaries
    sample_count     INTEGER,
    first_sample_at  TIMESTAMPTZ,
    last_sample_at   TIMESTAMPTZ,

    -- Latency percentiles / maxima (ms); NULL when no valid latency samples.
    avg_latency_ms  REAL,
    p50_latency_ms  INTEGER,
    p95_latency_ms  INTEGER,
    max_latency_ms  INTEGER,

    -- Loss / jitter stats; NULL when all samples had no metric.
    avg_loss_pct   REAL,
    max_loss_pct   REAL,
    avg_jitter_ms  REAL,
    max_jitter_ms  REAL,

    -- Threshold-breach counts / seconds; NULL when all samples had unknown thresholds.
    breach_count    INTEGER,
    breach_seconds  REAL,

    PRIMARY KEY (target_id, hour)
);

CREATE INDEX IF NOT EXISTS idx_hourly_rollup_target_hour
    ON target_hourly_rollup (target_id, hour DESC);

-- Add versioned analytics columns to target_daily_rollup.
-- Legacy columns (uptime_pct, avg_latency_ms, flicker_minutes, down_minutes,
-- up_minutes) are preserved unchanged and remain the sole authoritative values
-- for existing consumers until Prompt 21.

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS aggregation_version       INTEGER,
    ADD COLUMN IF NOT EXISTS status_up_seconds         REAL,
    ADD COLUMN IF NOT EXISTS status_flickering_seconds REAL,
    ADD COLUMN IF NOT EXISTS status_down_seconds       REAL,
    ADD COLUMN IF NOT EXISTS status_unknown_seconds    REAL,
    ADD COLUMN IF NOT EXISTS quality_good_seconds      REAL,
    ADD COLUMN IF NOT EXISTS quality_degraded_seconds  REAL,
    ADD COLUMN IF NOT EXISTS quality_bad_seconds       REAL,
    ADD COLUMN IF NOT EXISTS observed_seconds          REAL,
    ADD COLUMN IF NOT EXISTS no_data_seconds           REAL,
    ADD COLUMN IF NOT EXISTS coverage_ratio            REAL,
    ADD COLUMN IF NOT EXISTS sample_count              INTEGER,
    ADD COLUMN IF NOT EXISTS first_sample_at           TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_sample_at            TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS p50_latency_ms            INTEGER,
    ADD COLUMN IF NOT EXISTS p95_latency_ms            INTEGER,
    ADD COLUMN IF NOT EXISTS max_latency_ms            INTEGER,
    ADD COLUMN IF NOT EXISTS avg_loss_pct              REAL,
    ADD COLUMN IF NOT EXISTS max_loss_pct              REAL,
    ADD COLUMN IF NOT EXISTS avg_jitter_ms             REAL,
    ADD COLUMN IF NOT EXISTS max_jitter_ms             REAL,
    ADD COLUMN IF NOT EXISTS breach_count              INTEGER,
    ADD COLUMN IF NOT EXISTS breach_seconds            REAL,
    ADD COLUMN IF NOT EXISTS incident_count            INTEGER,
    ADD COLUMN IF NOT EXISTS longest_incident_seconds  REAL;
