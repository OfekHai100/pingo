-- Migration 026: add closed-incident MTTR fields to target_daily_rollup.
--
-- closed_incident_count             = number of incidents that resolved within the day
-- closed_incident_duration_seconds  = sum of (EndedAt - StartedAt) for those incidents;
--                                     includes both DOWN and FLICKERING time.
--
-- True MTTR = closed_incident_duration_seconds / closed_incident_count.
-- Using two raw fields lets Grafana aggregate correctly across multi-day ranges
-- (sum both numerator and denominator, then divide) rather than averaging averages.

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS closed_incident_count            INTEGER,
    ADD COLUMN IF NOT EXISTS closed_incident_duration_seconds REAL;
