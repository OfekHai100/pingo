ALTER TABLE device_dimension_history
    ADD COLUMN IF NOT EXISTS panel_id BIGINT,
    ADD COLUMN IF NOT EXISTS dashboard_id BIGINT,
    ADD COLUMN IF NOT EXISTS target_ip TEXT,
    ADD COLUMN IF NOT EXISTS panel_sort_order INTEGER;

UPDATE device_dimension_history dh
SET panel_id = d.panel_id,
    dashboard_id = p.dashboard_id,
    target_ip = host(t.ip),
    panel_sort_order = p.sort_order
FROM devices d
JOIN panels p ON p.id = d.panel_id
JOIN targets t ON t.id = d.target_id
WHERE dh.device_id = d.id
  AND (dh.panel_id IS NULL
       OR dh.dashboard_id IS NULL
       OR dh.target_ip IS NULL
       OR dh.panel_sort_order IS NULL);

CREATE TABLE IF NOT EXISTS panel_dimension_history (
    id             BIGSERIAL    PRIMARY KEY,
    panel_id       BIGINT       NOT NULL,
    dashboard_id   BIGINT       NOT NULL,
    user_id        BIGINT,
    valid_from     TIMESTAMPTZ  NOT NULL,
    valid_until    TIMESTAMPTZ,
    panel_name     TEXT         NOT NULL,
    dashboard_name TEXT,
    sort_order     INTEGER
);

CREATE INDEX IF NOT EXISTS idx_panel_dim_history_panel_range
    ON panel_dimension_history (panel_id, valid_from, valid_until);

CREATE INDEX IF NOT EXISTS idx_panel_dim_history_dashboard_range
    ON panel_dimension_history (dashboard_id, valid_from, valid_until);

INSERT INTO panel_dimension_history
    (panel_id, dashboard_id, user_id, valid_from, panel_name, dashboard_name, sort_order)
SELECT
    p.id,
    p.dashboard_id,
    db.user_id,
    '-infinity'::timestamptz,
    p.name,
    db.name,
    p.sort_order
FROM panels p
JOIN dashboards db ON db.id = p.dashboard_id
WHERE NOT EXISTS (
    SELECT 1
    FROM panel_dimension_history ph
    WHERE ph.panel_id = p.id
);
