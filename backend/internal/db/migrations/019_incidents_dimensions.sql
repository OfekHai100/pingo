-- incidents: authoritative per-target connectivity incident records.
-- target_id is intentionally not a foreign key so that removing a device
-- alias or target does not cascade-delete historical incident analytics.

CREATE TABLE IF NOT EXISTS incidents (
    id               BIGSERIAL    PRIMARY KEY,
    target_id        BIGINT       NOT NULL,
    status           TEXT         NOT NULL CHECK (status IN ('DOWN', 'FLICKERING')),
    started_at       TIMESTAMPTZ  NOT NULL,
    ended_at         TIMESTAMPTZ,
    duration_seconds REAL,
    sample_count     INTEGER
);

CREATE INDEX IF NOT EXISTS idx_incidents_target_range
    ON incidents (target_id, started_at DESC, ended_at);

-- device_dimension_history: stable point-in-time snapshots of device
-- attributes.  Valid-time boundaries (valid_from / valid_until) allow
-- reconstructing what a device looked like during any historical incident.
-- device_id and target_id are intentionally not foreign keys for the same
-- reason as incidents above.

CREATE TABLE IF NOT EXISTS device_dimension_history (
    id             BIGSERIAL    PRIMARY KEY,
    device_id      BIGINT       NOT NULL,
    target_id      BIGINT       NOT NULL,
    valid_from     TIMESTAMPTZ  NOT NULL,
    valid_until    TIMESTAMPTZ,
    device_name    TEXT         NOT NULL,
    panel_name     TEXT,
    dashboard_name TEXT,
    user_id        BIGINT,
    device_type    TEXT,
    is_critical    BOOLEAN,
    is_muted       BOOLEAN
);

CREATE INDEX IF NOT EXISTS idx_dim_history_target_range
    ON device_dimension_history (target_id, valid_from, valid_until);

CREATE INDEX IF NOT EXISTS idx_dim_history_device_range
    ON device_dimension_history (device_id, valid_from, valid_until);
