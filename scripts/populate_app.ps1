param(
    [string]$DbContainer = "deploy-postgres-1",
    [string]$DbUser = "pinger",
    [string]$DbName = "pinger",
    [int]$DashboardsPerUser = 6,
    [int]$PanelsPerDashboard = 4,
    [int]$DevicesPerPanel = 10,
    [int]$SyntheticAlerts = 250
)

$ErrorActionPreference = "Stop"

if ($DashboardsPerUser -lt 1 -or $PanelsPerDashboard -lt 1 -or $DevicesPerPanel -lt 1) {
    throw "DashboardsPerUser, PanelsPerDashboard, and DevicesPerPanel must be >= 1."
}

$sqlPath = Join-Path $env:TEMP "pingo_seed.sql"

$sql = @'
\set ON_ERROR_STOP on

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM users) THEN
    RAISE EXCEPTION 'No users found. Create at least one user first.';
  END IF;
END $$;

DROP TABLE IF EXISTS _seed_dashboards;
CREATE TEMP TABLE _seed_dashboards AS
SELECT
  u.id AS user_id,
  d_idx,
  format('Seed Dashboard %s', d_idx) AS dashboard_name
FROM users u
CROSS JOIN generate_series(1, :dashboards_per_user) AS d_idx;

INSERT INTO dashboards (user_id, name)
SELECT s.user_id, s.dashboard_name
FROM _seed_dashboards s
LEFT JOIN dashboards d
  ON d.user_id = s.user_id AND d.name = s.dashboard_name
WHERE d.id IS NULL;

DROP TABLE IF EXISTS _seed_panels;
CREATE TEMP TABLE _seed_panels AS
SELECT
  d.user_id,
  d.id AS dashboard_id,
  p_idx,
  format('Panel %s', p_idx) AS panel_name
FROM dashboards d
JOIN _seed_dashboards sd
  ON sd.user_id = d.user_id AND sd.dashboard_name = d.name
CROSS JOIN generate_series(1, :panels_per_dashboard) AS p_idx;

INSERT INTO panels (dashboard_id, name)
SELECT s.dashboard_id, s.panel_name
FROM _seed_panels s
LEFT JOIN panels p
  ON p.dashboard_id = s.dashboard_id AND p.name = s.panel_name
WHERE p.id IS NULL;

DROP TABLE IF EXISTS _seed_panel_scope;
CREATE TEMP TABLE _seed_panel_scope AS
SELECT
  d.user_id,
  p.id AS panel_id,
  row_number() OVER (PARTITION BY d.user_id ORDER BY d.id, p.id) AS panel_seq
FROM dashboards d
JOIN _seed_dashboards sd
  ON sd.user_id = d.user_id AND sd.dashboard_name = d.name
JOIN panels p
  ON p.dashboard_id = d.id
JOIN _seed_panels sp
  ON sp.dashboard_id = d.id AND sp.panel_name = p.name;

DROP TABLE IF EXISTS _seed_devices;
CREATE TEMP TABLE _seed_devices AS
SELECT
  ps.user_id,
  ps.panel_id,
  dev_idx,
  format('Device %s', lpad(dev_idx::text, 2, '0')) AS device_name,
  CASE (dev_idx % 6)
    WHEN 0 THEN '8.8.8.8'
    WHEN 1 THEN '1.1.1.1'
    WHEN 2 THEN '9.9.9.9'
    WHEN 3 THEN format('10.%s.%s.%s', ((ps.user_id % 200) + 1), ((ps.panel_seq % 200) + 1), ((dev_idx % 200) + 10))
    WHEN 4 THEN format('172.20.%s.%s', ((ps.panel_seq % 200) + 1), ((dev_idx % 200) + 20))
    ELSE format('198.18.%s.%s', ((ps.panel_seq % 200) + 1), ((dev_idx % 200) + 30))
  END AS ip,
  CASE (dev_idx % 5)
    WHEN 0 THEN 'Router'
    WHEN 1 THEN 'Switch'
    WHEN 2 THEN 'Firewall'
    WHEN 3 THEN 'Server'
    ELSE 'End Device'
  END AS type,
  (dev_idx % 4 = 0) AS is_critical
FROM _seed_panel_scope ps
CROSS JOIN generate_series(1, :devices_per_panel) AS dev_idx;

INSERT INTO targets (ip)
SELECT DISTINCT sd.ip::inet
FROM _seed_devices sd
LEFT JOIN targets t
  ON t.ip = sd.ip::inet
WHERE t.id IS NULL;

INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical)
SELECT sd.panel_id, sd.user_id, sd.device_name, t.id, sd.type, sd.is_critical
FROM _seed_devices sd
JOIN targets t
  ON t.ip = sd.ip::inet
LEFT JOIN devices dv
  ON dv.panel_id = sd.panel_id AND dv.name = sd.device_name
WHERE dv.id IS NULL;

INSERT INTO logs (user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by)
SELECT
  NULL,
  'target',
  t.id,
  'status_change',
  '{"status":"UP"}'::jsonb,
  CASE
    WHEN (g.i % 3) = 0 THEN '{"status":"DOWN"}'::jsonb
    WHEN (g.i % 3) = 1 THEN '{"status":"FLICKERING"}'::jsonb
    ELSE '{"status":"UP"}'::jsonb
  END,
  'seed-script'
FROM (
  SELECT id FROM targets ORDER BY id DESC LIMIT GREATEST(10, LEAST(:synthetic_alerts, 500))
) t
CROSS JOIN LATERAL (
  SELECT generate_series(1, GREATEST(1, :synthetic_alerts / GREATEST(1, (SELECT COUNT(*) FROM targets)))) AS i
) g;

SELECT 'users', COUNT(*) FROM users;
SELECT 'dashboards', COUNT(*) FROM dashboards;
SELECT 'panels', COUNT(*) FROM panels;
SELECT 'devices', COUNT(*) FROM devices;
SELECT 'targets', COUNT(*) FROM targets;
SELECT 'logs', COUNT(*) FROM logs;
'@

Set-Content -Path $sqlPath -Value $sql -Encoding ASCII

Write-Host "Seeding data into $DbContainer/$DbName ..." -ForegroundColor Yellow
docker cp $sqlPath "${DbContainer}:/tmp/pingo_seed.sql" | Out-Null
docker exec $DbContainer psql -U $DbUser -d $DbName `
  -v dashboards_per_user=$DashboardsPerUser `
  -v panels_per_dashboard=$PanelsPerDashboard `
  -v devices_per_panel=$DevicesPerPanel `
  -v synthetic_alerts=$SyntheticAlerts `
  -f /tmp/pingo_seed.sql

Write-Host "`nDone. Data has been populated." -ForegroundColor Green
