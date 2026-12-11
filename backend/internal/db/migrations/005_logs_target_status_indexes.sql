CREATE INDEX IF NOT EXISTS idx_logs_target_status_change_entity_ts_desc
  ON logs (entity_id, timestamp DESC)
  WHERE entity_type = 'target' AND action_type = 'status_change';

CREATE INDEX IF NOT EXISTS idx_logs_target_status_up_entity_ts_desc
  ON logs (entity_id, timestamp DESC)
  WHERE entity_type = 'target'
    AND action_type = 'status_change'
    AND (new_value->>'status') = 'UP';

CREATE INDEX IF NOT EXISTS idx_logs_target_status_down_entity_ts_desc
  ON logs (entity_id, timestamp DESC)
  WHERE entity_type = 'target'
    AND action_type = 'status_change'
    AND (new_value->>'status') = 'DOWN';
