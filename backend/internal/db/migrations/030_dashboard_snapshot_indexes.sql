CREATE INDEX IF NOT EXISTS idx_dim_history_dashboard_user_range
    ON device_dimension_history (user_id, dashboard_name, valid_from, valid_until);
