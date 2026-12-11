-- Migration 042: split incident_start_count (migration 040) by status, so a
-- daily "השבתות vs ריצודים" trend can be built without re-scanning raw
-- ping_history. Same genuine UP -> DOWN/FLICKERING transition definition as
-- incident_start_count; these two columns just partition it by whether the
-- incident's dominant status was DOWN or FLICKERING.

ALTER TABLE target_daily_rollup
    ADD COLUMN IF NOT EXISTS incident_start_count_down       INTEGER,
    ADD COLUMN IF NOT EXISTS incident_start_count_flickering INTEGER;
