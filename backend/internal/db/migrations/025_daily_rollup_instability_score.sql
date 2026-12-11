ALTER TABLE target_daily_rollup
  ADD COLUMN IF NOT EXISTS instability_score REAL;
