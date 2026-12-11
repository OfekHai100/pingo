BEGIN;

WITH panel_specs(panel_name, subnet_octet, device_type, critical_every) AS (
  VALUES
    ('Core Routers', 21, 'Router', 5),
    ('Access Switches', 22, 'Switch', 8),
    ('Monitoring Stack', 23, 'Server', 6),
    ('Firewall Cluster', 24, 'Firewall', 4)
),
generated_devices AS (
  SELECT
    ps.panel_name,
    format('%s Node %s', ps.panel_name, lpad(series_idx::text, 2, '0')) AS device_name,
    format('10.61.%s.%s', ps.subnet_octet, series_idx)::inet AS ip,
    ps.device_type,
    (series_idx % ps.critical_every = 0) AS is_critical
  FROM panel_specs ps
  CROSS JOIN generate_series(7, 34) AS series_idx
)
INSERT INTO targets (ip)
SELECT gd.ip
FROM generated_devices gd
ON CONFLICT (ip) DO UPDATE SET ip = EXCLUDED.ip;

WITH panel_specs(panel_name, subnet_octet, device_type, critical_every) AS (
  VALUES
    ('Core Routers', 21, 'Router', 5),
    ('Access Switches', 22, 'Switch', 8),
    ('Monitoring Stack', 23, 'Server', 6),
    ('Firewall Cluster', 24, 'Firewall', 4)
),
generated_devices AS (
  SELECT
    ps.panel_name,
    format('%s Node %s', ps.panel_name, lpad(series_idx::text, 2, '0')) AS device_name,
    format('10.61.%s.%s', ps.subnet_octet, series_idx)::inet AS ip,
    ps.device_type,
    (series_idx % ps.critical_every = 0) AS is_critical
  FROM panel_specs ps
  CROSS JOIN generate_series(7, 34) AS series_idx
)
INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical)
SELECT p.id, 1, gd.device_name, t.id, gd.device_type, gd.is_critical
FROM generated_devices gd
JOIN panels p
  ON p.dashboard_id = 1
 AND p.name = gd.panel_name
JOIN targets t
  ON t.ip = gd.ip
WHERE NOT EXISTS (
  SELECT 1
  FROM devices d
  WHERE d.panel_id = p.id
    AND d.name = gd.device_name
);

COMMIT;
