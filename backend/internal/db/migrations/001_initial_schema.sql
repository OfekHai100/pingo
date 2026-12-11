-- Ownership/tenancy: scope everything by user_id unless you choose true multi-tenant.
-- Users
CREATE TABLE IF NOT EXISTS users (
  id BIGSERIAL PRIMARY KEY,
  username TEXT UNIQUE NOT NULL,
  password_hash BYTEA NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('admin','user')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Dashboards / Panels (nested groups optional later)
CREATE TABLE IF NOT EXISTS dashboards (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS panels (
  id BIGSERIAL PRIMARY KEY,
  dashboard_id BIGINT REFERENCES dashboards(id) ON DELETE CASCADE,
  name TEXT NOT NULL
);

-- Targets = unique IP/host pinged once globally
CREATE TABLE IF NOT EXISTS targets (
  id BIGSERIAL PRIMARY KEY,
  ip INET UNIQUE NOT NULL,
  last_status TEXT NOT NULL DEFAULT 'UNKNOWN',  -- UP/DOWN/FLICKERING/UNKNOWN
  last_latency_ms INTEGER,
  last_packet_loss_pct REAL,
  last_jitter_ms INTEGER,
  last_checked_at TIMESTAMPTZ
);

-- Devices (per-user UI objects) -> reference a target
CREATE TABLE IF NOT EXISTS devices (
  id BIGSERIAL PRIMARY KEY,
  panel_id BIGINT REFERENCES panels(id) ON DELETE CASCADE,
  user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  target_id BIGINT REFERENCES targets(id) ON DELETE RESTRICT,
  type TEXT NOT NULL CHECK (type IN ('Router','Switch','Firewall','Server','End Device')),
  is_critical BOOLEAN NOT NULL DEFAULT FALSE
);

-- Status samples (PARTITIONED)
CREATE TABLE IF NOT EXISTS ping_history (
  id BIGSERIAL,
  target_id BIGINT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('UP','DOWN','FLICKERING')),
  latency_ms INTEGER,
  packet_loss_pct REAL,
  jitter_ms INTEGER,
  checked_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (id, checked_at)
) PARTITION BY RANGE (checked_at);

-- Daily rollups (keep small, power charts/reports)
CREATE TABLE IF NOT EXISTS target_daily_rollup (
  target_id BIGINT NOT NULL REFERENCES targets(id) ON DELETE CASCADE,
  day DATE NOT NULL,
  uptime_pct REAL NOT NULL,
  avg_latency_ms INTEGER,
  flicker_minutes INTEGER NOT NULL,
  down_minutes INTEGER NOT NULL,
  up_minutes INTEGER NOT NULL,
  PRIMARY KEY (target_id, day)
);

-- Audit/config/logs (append-only)
CREATE TABLE IF NOT EXISTS logs (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT,
  entity_type TEXT NOT NULL,    -- 'device','panel','dashboard','system','alert','target'
  entity_id BIGINT,
  action_type TEXT NOT NULL,    -- 'create','update','delete','status_change','login','alert_ack'
  previous_value JSONB,
  new_value JSONB,
  performed_by TEXT,            -- username
  timestamp TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_devices_panel_id ON devices (panel_id);
CREATE INDEX IF NOT EXISTS idx_devices_user_target ON devices (user_id, target_id);
CREATE INDEX IF NOT EXISTS idx_targets_last_checked ON targets (last_checked_at DESC);
