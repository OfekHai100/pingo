-- Migration 041: per-hour incident-start counts, for the outage heatmap.
--
-- target_daily_rollup.incident_start_count (migration 040) gives one count
-- per target per day, which is enough for network-wide daily trends but not
-- for an hour-of-day x weekday heatmap. This table adds the hour-of-day
-- breakdown: one row per (target, day, hour) with at least one incident
-- that began with a genuine UP -> DOWN/FLICKERING transition that hour.
-- hour_of_day is the local hour (0-23) in the rollup job's configured
-- timezone, matching how "day" is already a civil date in that timezone.

CREATE TABLE IF NOT EXISTS target_daily_incident_start_hours (
    target_id   BIGINT      NOT NULL REFERENCES targets(id) ON DELETE CASCADE,
    day         DATE        NOT NULL,
    hour_of_day SMALLINT    NOT NULL CHECK (hour_of_day >= 0 AND hour_of_day <= 23),
    start_count INTEGER     NOT NULL,
    PRIMARY KEY (target_id, day, hour_of_day)
);

CREATE INDEX IF NOT EXISTS idx_incident_start_hours_day
    ON target_daily_incident_start_hours (day);
