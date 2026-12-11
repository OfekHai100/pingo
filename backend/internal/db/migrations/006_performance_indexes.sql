CREATE INDEX IF NOT EXISTS idx_ping_history_target_checked_at_desc
  ON ping_history (target_id, checked_at DESC);

CREATE INDEX IF NOT EXISTS idx_target_daily_rollup_day_target
  ON target_daily_rollup (day, target_id);

CREATE INDEX IF NOT EXISTS idx_logs_action_type_timestamp_desc
  ON logs (action_type, timestamp DESC);

CREATE INDEX IF NOT EXISTS idx_logs_entity_action_entity_timestamp_desc
  ON logs (entity_type, action_type, entity_id, timestamp DESC);
