CREATE UNIQUE INDEX IF NOT EXISTS password_reset_requests_one_pending_per_user
  ON password_reset_requests (user_id)
  WHERE status = 'pending';
