-- Persists gateway/domain-controller status transitions detected by
-- internal/hostnet (see its Monitor.probeSynthetic) — previously in-memory
-- only, feeding just the live banner/WS broadcast. This is intentionally a
-- separate table rather than routing through the logs/status_history
-- pipeline: that pipeline's queries INNER JOIN targets on entity_id, so a
-- synthetic (non-device) event would need either a fake targets row or
-- loosened joins across every existing status-history query. A dedicated
-- table keeps this system-wide (not per-user) event fully isolated from the
-- per-device history path.
CREATE TABLE host_network_history (
  id          BIGSERIAL PRIMARY KEY,
  kind        TEXT NOT NULL CHECK (kind IN ('gateway', 'domain')),
  ip          TEXT NOT NULL,
  domain_name TEXT,
  old_status  TEXT NOT NULL,
  new_status  TEXT NOT NULL,
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_host_network_history_occurred_at ON host_network_history (occurred_at DESC);
