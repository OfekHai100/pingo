-- Speeds up the EXISTS subqueries in /api/status-history that look up
-- which targets are visible to a user via the device→panel→dashboard chain.
CREATE INDEX IF NOT EXISTS idx_devices_target_id
  ON devices (target_id);

CREATE INDEX IF NOT EXISTS idx_dashboards_user_id
  ON dashboards (user_id);
