ALTER TABLE targets ALTER COLUMN last_quality SET DEFAULT 'UNKNOWN';

ALTER TABLE targets DROP CONSTRAINT IF EXISTS targets_last_quality_check;

DO $$
BEGIN
  ALTER TABLE targets
    ADD CONSTRAINT targets_last_quality_check
    CHECK (last_quality IN ('UNKNOWN', 'GOOD', 'DEGRADED', 'BAD'));
EXCEPTION
  WHEN duplicate_object THEN NULL;
END $$;

-- Targets that have never been probed were defaulted to GOOD by mistake;
-- correct them to UNKNOWN to match their never-checked status.
UPDATE targets SET last_quality = 'UNKNOWN'
WHERE last_checked_at IS NULL AND last_status = 'UNKNOWN' AND last_quality = 'GOOD';
