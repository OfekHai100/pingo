-- Migration 040: add incident_start_count to target_daily_rollup.
--
-- incident_count (existing) includes incidents still open at day's end AND
-- outages carried over from a previous day via the pre-range sample — so a
-- target that's continuously or permanently down gets re-counted once per
-- day it's still down, even though nothing new happened that day.
--
-- closed_incident_count (migration 026) fixes the re-counting problem but
-- only counts incidents that have recovered, so a device that went down and
-- simply hasn't recovered yet contributes zero.
--
-- incident_start_count is the real "תקלה" metric: it counts an incident only
-- on the day it began with a genuine UP -> DOWN/FLICKERING transition,
-- whether or not it has since recovered, and excludes outages that were
-- already underway when the day started (or that began with no prior
-- sample to confirm the device was ever UP).

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS incident_start_count INTEGER;
