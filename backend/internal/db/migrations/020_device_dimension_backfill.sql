-- Backfill one initial dimension row per existing device.
-- This row represents the device's known configuration at migration time; it
-- does not claim accuracy for earlier periods.  valid_from is set to
-- '-infinity' so the row covers all history before the analytics system was
-- introduced.  Devices without an open row are the only ones inserted (the
-- WHERE NOT EXISTS guard makes the migration idempotent).

INSERT INTO device_dimension_history
    (device_id, target_id, valid_from, device_name, panel_name, dashboard_name,
     user_id, device_type, is_critical, is_muted)
SELECT
    d.id,
    d.target_id,
    '-infinity'::timestamptz,
    d.name,
    p.name,
    db.name,
    d.user_id,
    d.type,
    d.is_critical,
    (d.notifications_muted OR
     (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now()))
FROM devices d
JOIN panels     p  ON p.id  = d.panel_id
JOIN dashboards db ON db.id = p.dashboard_id
WHERE NOT EXISTS (
    SELECT 1
    FROM device_dimension_history dh
    WHERE dh.device_id = d.id
);
