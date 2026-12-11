BEGIN;

WITH dashboard_scope AS (
  SELECT id AS dashboard_id
  FROM dashboards
  WHERE name = 'Main Network'
  ORDER BY id
  LIMIT 1
),
panel_specs(panel_name) AS (
  VALUES
    ('WAN Edge Fabric'),
    ('Campus Core'),
    ('Distribution Layer'),
    ('Access Layer North'),
    ('Access Layer South'),
    ('Wireless Mesh'),
    ('Security Perimeter'),
    ('Internal DNS Services'),
    ('DHCP Services'),
    ('Server Farm East'),
    ('Server Farm West'),
    ('Storage Backbone'),
    ('Monitoring and Telemetry'),
    ('Backup and Archive'),
    ('Voice Infrastructure'),
    ('IoT Gateway Zone')
),
panel_anchor AS (
  SELECT
    ds.dashboard_id,
    COALESCE(MAX(p.sort_order), -1) AS max_sort_order
  FROM dashboard_scope ds
  LEFT JOIN panels p ON p.dashboard_id = ds.dashboard_id
  GROUP BY ds.dashboard_id
),
missing_panels AS (
  SELECT
    ds.dashboard_id,
    ps.panel_name,
    ROW_NUMBER() OVER (ORDER BY ps.panel_name) AS panel_rank
  FROM dashboard_scope ds
  CROSS JOIN panel_specs ps
  WHERE NOT EXISTS (
    SELECT 1
    FROM panels p
    WHERE p.dashboard_id = ds.dashboard_id
      AND p.name = ps.panel_name
  )
)
INSERT INTO panels (dashboard_id, name, sort_order)
SELECT
  mp.dashboard_id,
  mp.panel_name,
  pa.max_sort_order + mp.panel_rank
FROM missing_panels mp
JOIN panel_anchor pa ON pa.dashboard_id = mp.dashboard_id;

WITH dashboard_scope AS (
  SELECT id AS dashboard_id, user_id
  FROM dashboards
  WHERE name = 'Main Network'
  ORDER BY id
  LIMIT 1
),
panel_scope AS (
  SELECT
    p.id AS panel_id,
    p.name AS panel_name,
    ds.user_id,
    COUNT(d.id) AS existing_count,
    COALESCE(MAX(d.sort_order), -1) AS max_sort_order
  FROM dashboard_scope ds
  JOIN panels p ON p.dashboard_id = ds.dashboard_id
  LEFT JOIN devices d ON d.panel_id = p.id
  GROUP BY p.id, p.name, ds.user_id
),
candidate_devices AS (
  SELECT
    ps.panel_id,
    ps.panel_name,
    ps.user_id,
    ps.existing_count,
    ps.max_sort_order,
    gs.device_index,
    format('%s Node %s', ps.panel_name, lpad(gs.device_index::text, 2, '0')) AS device_name,
    format(
      '10.%s.%s.%s',
      180 + (((ps.panel_id - 1) / 200) % 60),
      ((ps.panel_id - 1) % 200) + 1,
      gs.device_index
    ) AS ip,
    CASE
      WHEN ps.panel_name ILIKE '%Firewall%' OR ps.panel_name ILIKE '%Security%' THEN 'Firewall'
      WHEN ps.panel_name ILIKE '%Switch%' OR ps.panel_name ILIKE '%Access%' OR ps.panel_name ILIKE '%Distribution%' OR ps.panel_name ILIKE '%Core%' THEN 'Switch'
      WHEN ps.panel_name ILIKE '%WAN%' OR ps.panel_name ILIKE '%Router%' OR ps.panel_name ILIKE '%Gateway%' OR ps.panel_name ILIKE '%Voice%' THEN 'Router'
      WHEN ps.panel_name ILIKE '%Server%' OR ps.panel_name ILIKE '%Storage%' OR ps.panel_name ILIKE '%DNS%' OR ps.panel_name ILIKE '%DHCP%' OR ps.panel_name ILIKE '%Monitoring%' OR ps.panel_name ILIKE '%Backup%' THEN 'Server'
      ELSE 'End Device'
    END AS device_type,
    gs.device_index <= 2 AS is_critical
  FROM panel_scope ps
  CROSS JOIN generate_series(1, 34) AS gs(device_index)
),
pending_devices AS (
  SELECT
    cd.*,
    ROW_NUMBER() OVER (
      PARTITION BY cd.panel_id
      ORDER BY cd.device_index
    ) AS insert_rank
  FROM candidate_devices cd
  WHERE NOT EXISTS (
    SELECT 1
    FROM devices d
    WHERE d.panel_id = cd.panel_id
      AND d.name = cd.device_name
  )
)
INSERT INTO targets (ip)
SELECT DISTINCT pd.ip::inet
FROM pending_devices pd
WHERE pd.insert_rank <= GREATEST(0, 34 - pd.existing_count)
ON CONFLICT (ip) DO UPDATE SET ip = EXCLUDED.ip;

WITH dashboard_scope AS (
  SELECT id AS dashboard_id, user_id
  FROM dashboards
  WHERE name = 'Main Network'
  ORDER BY id
  LIMIT 1
),
panel_scope AS (
  SELECT
    p.id AS panel_id,
    p.name AS panel_name,
    ds.user_id,
    COUNT(d.id) AS existing_count,
    COALESCE(MAX(d.sort_order), -1) AS max_sort_order
  FROM dashboard_scope ds
  JOIN panels p ON p.dashboard_id = ds.dashboard_id
  LEFT JOIN devices d ON d.panel_id = p.id
  GROUP BY p.id, p.name, ds.user_id
),
candidate_devices AS (
  SELECT
    ps.panel_id,
    ps.panel_name,
    ps.user_id,
    ps.existing_count,
    ps.max_sort_order,
    gs.device_index,
    format('%s Node %s', ps.panel_name, lpad(gs.device_index::text, 2, '0')) AS device_name,
    format(
      '10.%s.%s.%s',
      180 + (((ps.panel_id - 1) / 200) % 60),
      ((ps.panel_id - 1) % 200) + 1,
      gs.device_index
    ) AS ip,
    CASE
      WHEN ps.panel_name ILIKE '%Firewall%' OR ps.panel_name ILIKE '%Security%' THEN 'Firewall'
      WHEN ps.panel_name ILIKE '%Switch%' OR ps.panel_name ILIKE '%Access%' OR ps.panel_name ILIKE '%Distribution%' OR ps.panel_name ILIKE '%Core%' THEN 'Switch'
      WHEN ps.panel_name ILIKE '%WAN%' OR ps.panel_name ILIKE '%Router%' OR ps.panel_name ILIKE '%Gateway%' OR ps.panel_name ILIKE '%Voice%' THEN 'Router'
      WHEN ps.panel_name ILIKE '%Server%' OR ps.panel_name ILIKE '%Storage%' OR ps.panel_name ILIKE '%DNS%' OR ps.panel_name ILIKE '%DHCP%' OR ps.panel_name ILIKE '%Monitoring%' OR ps.panel_name ILIKE '%Backup%' THEN 'Server'
      ELSE 'End Device'
    END AS device_type,
    gs.device_index <= 2 AS is_critical
  FROM panel_scope ps
  CROSS JOIN generate_series(1, 34) AS gs(device_index)
),
pending_devices AS (
  SELECT
    cd.*,
    ROW_NUMBER() OVER (
      PARTITION BY cd.panel_id
      ORDER BY cd.device_index
    ) AS insert_rank
  FROM candidate_devices cd
  WHERE NOT EXISTS (
    SELECT 1
    FROM devices d
    WHERE d.panel_id = cd.panel_id
      AND d.name = cd.device_name
  )
)
INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical, sort_order)
SELECT
  pd.panel_id,
  pd.user_id,
  pd.device_name,
  t.id,
  pd.device_type,
  pd.is_critical,
  pd.max_sort_order + pd.insert_rank
FROM pending_devices pd
JOIN targets t ON t.ip = pd.ip::inet
WHERE pd.insert_rank <= GREATEST(0, 34 - pd.existing_count);

COMMIT;
