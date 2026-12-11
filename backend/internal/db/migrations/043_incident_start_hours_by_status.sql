-- Migration 043: split target_daily_incident_start_hours.start_count
-- (migration 041) by status, so a day-shift vs night-shift comparison can
-- distinguish DOWN from FLICKERING without re-scanning raw ping_history.
-- start_count is left as-is (the combined total, still used by the outage
-- heatmap's row-existence check) — these two columns just add the breakdown.

ALTER TABLE target_daily_incident_start_hours
    ADD COLUMN IF NOT EXISTS start_count_down       INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS start_count_flickering  INTEGER NOT NULL DEFAULT 0;
