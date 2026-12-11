ALTER TABLE targets
  ADD COLUMN IF NOT EXISTS last_quality VARCHAR(16) NOT NULL DEFAULT 'GOOD';

DO $$
BEGIN
  ALTER TABLE targets
    ADD CONSTRAINT targets_last_quality_check
    CHECK (last_quality IN ('GOOD', 'DEGRADED', 'BAD'));
EXCEPTION
  WHEN duplicate_object THEN NULL;
END $$;
