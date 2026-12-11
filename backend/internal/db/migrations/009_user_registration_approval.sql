ALTER TABLE users
  ADD COLUMN IF NOT EXISTS approved_at TIMESTAMPTZ;

UPDATE users
SET approved_at = created_at
WHERE approved_at IS NULL;
