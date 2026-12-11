-- Migration 044: add longest_closed_incident_seconds to target_daily_rollup.
--
-- longest_incident_seconds (existing) is the longest incident touching that
-- day regardless of whether it has recovered yet, so a still-open outage's
-- partial-so-far duration can outrank a shorter incident that actually
-- finished. For "slowest device to recover" rankings we want the longest
-- single DOWN/FLICKERING period that actually went back to UP.
--
-- longest_closed_incident_seconds is the longest CLOSED incident's duration
-- that day (nil/0 when no incident closed that day).

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS longest_closed_incident_seconds REAL;
