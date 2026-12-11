ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS notifications_muted_until TIMESTAMPTZ;
