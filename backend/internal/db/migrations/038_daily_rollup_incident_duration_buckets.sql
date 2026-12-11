-- Migration 038: add closed-incident duration histogram buckets to
-- target_daily_rollup, so a network-wide "how long do outages last"
-- distribution can be built with a simple SUM(...) instead of re-scanning
-- raw ping_history. Populated alongside closed_incident_count/duration
-- (migration 026) from the same already-computed incident list, at zero
-- extra scan cost.
--
-- Bucket boundaries (closed incidents only, DOWN+FLICKERING combined):
--   incident_bucket_under_1m   duration <  60s
--   incident_bucket_1_5m       60s  <= duration < 300s
--   incident_bucket_5_15m      300s <= duration < 900s
--   incident_bucket_15_60m     900s <= duration < 3600s
--   incident_bucket_over_60m   duration >= 3600s

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS incident_bucket_under_1m INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_1_5m     INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_5_15m    INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_15_60m   INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_over_60m INTEGER;
