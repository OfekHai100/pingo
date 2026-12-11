-- Migration 039: split the "over 60 minutes" incident duration bucket
-- (migration 038) into finer 1h-wide buckets. incident_bucket_over_60m was
-- only ever populated by this session's first pass and has no other
-- consumers, so it's dropped in favor of the finer buckets rather than kept
-- alongside them.
--
-- Bucket boundaries (closed incidents only, DOWN+FLICKERING combined):
--   incident_bucket_60_120m    3600s  <= duration < 7200s   (1-2h)
--   incident_bucket_120_180m   7200s  <= duration < 10800s  (2-3h)
--   incident_bucket_over_180m  duration >= 10800s           (3h+)

ALTER TABLE target_daily_rollup
    DROP COLUMN IF EXISTS incident_bucket_over_60m,
    ADD COLUMN IF NOT EXISTS incident_bucket_60_120m   INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_120_180m  INTEGER,
    ADD COLUMN IF NOT EXISTS incident_bucket_over_180m INTEGER;
