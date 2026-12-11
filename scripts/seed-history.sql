\set ON_ERROR_STOP on
\timing

-- ─────────────────────────────────────────────────────────────────────────────
-- PINGO HISTORY SEED  –  30 days of synthetic probe data
-- ─────────────────────────────────────────────────────────────────────────────

-- 1. Ensure partitions for every ISO week in the 30-day window.
--    Partition name format: ping_history_YYYYwWW  (matches backend Go code)
DO $$
DECLARE
  w       DATE;
  yr      INT;
  wk      INT;
  wk_mon  DATE;
  pname   TEXT;
BEGIN
  FOR w IN
    SELECT gs::DATE
    FROM generate_series(
      CURRENT_DATE - 35,
      CURRENT_DATE - 1,
      '7 days'::INTERVAL
    ) AS gs
  LOOP
    yr    := to_char(w, 'IYYY')::INT;
    wk    := to_char(w, 'IW')::INT;
    -- ISO Monday of this week
    wk_mon := w - ((EXTRACT(ISODOW FROM w)::INT - 1) || ' days')::INTERVAL;
    pname  := 'ping_history_' || yr || 'w' || lpad(wk::TEXT, 2, '0');
    EXECUTE format(
      'CREATE TABLE IF NOT EXISTS %I PARTITION OF ping_history '
      'FOR VALUES FROM (%L) TO (%L)',
      pname,
      wk_mon::TEXT,
      (wk_mon + '7 days'::INTERVAL)::DATE::TEXT
    );
    RAISE NOTICE 'ensured partition %', pname;
  END LOOP;
END $$;

-- 1b. Snapshot each target's real, pre-seed status. Steps 5 & 6 below use this
--     to skip fabricating "recovered to UP" incidents/logs for a target that
--     live monitoring has already confirmed is persistently unreachable —
--     otherwise every target gets the same fixed recovery schedule regardless
--     of reality, and a genuinely always-down device ends up with a fake
--     "last up" timestamp baked into the audit log (surfaced as an incorrect
--     "פעיל לאחרונה" on that device's page, since nothing ever overwrites a
--     stale synthetic log entry once the real device never actually recovers).
DROP TABLE IF EXISTS _seed_prior_status;
CREATE TEMP TABLE _seed_prior_status AS
SELECT id AS target_id, last_status AS prior_status
FROM targets;

-- 2. Bulk-insert ping_history: 10-minute intervals over the last 30 days.
--
--    Status distribution (deterministic, per target × time-slot):
--      h1 % 100   0– 4 → DOWN        (5 %)
--                 5–11 → FLICKERING   (7 %)
--                12–99 → UP          (88 %)
--
--    h1 and h2 are independent hashtext values that drive all columns.
INSERT INTO ping_history
  (target_id, status, latency_ms, packet_loss_pct, jitter_ms, quality, checked_at)
SELECT
  r.tid,
  CASE
    WHEN r.h1 % 100 < 5  THEN 'DOWN'
    WHEN r.h1 % 100 < 12 THEN 'FLICKERING'
    ELSE                       'UP'
  END::TEXT,
  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN ((r.h2 % 200) + 80)::INT
    ELSE                       ((r.h2 % 45)  + 5)::INT
  END,
  CASE
    WHEN r.h1 % 100 < 5  THEN 100.0
    WHEN r.h1 % 100 < 12 THEN ((r.h2 % 70) + 10.0)::REAL
    ELSE                       (r.h2 % 3)::REAL
  END,
  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN ((r.h1 / 100 % 80) + 20)::INT
    ELSE                       (r.h1 / 100 % 5)::INT
  END,
  CASE
    WHEN r.h1 % 100 < 5  THEN 'BAD'
    WHEN r.h1 % 100 < 12 THEN 'DEGRADED'
    WHEN r.h2 % 20 = 0   THEN 'DEGRADED'
    ELSE                       'GOOD'
  END,
  r.ts
FROM (
  SELECT
    t.id AS tid,
    ts,
    abs(hashtext(t.id::TEXT || ':' || (extract(epoch FROM ts)::BIGINT / 600)::TEXT)) AS h1,
    abs(hashtext((t.id * 2 + 7)::TEXT || ':' || (extract(epoch FROM ts)::BIGINT / 600)::TEXT)) AS h2
  FROM targets t
  CROSS JOIN generate_series(
    NOW() - INTERVAL '30 days',
    NOW() - INTERVAL '11 minutes',
    INTERVAL '10 minutes'
  ) AS ts
) r;

-- 3. Bring each target's live columns up to date.
UPDATE targets t
SET
  last_status          = ph.status,
  last_latency_ms      = ph.latency_ms,
  last_packet_loss_pct = ph.packet_loss_pct,
  last_jitter_ms       = ph.jitter_ms,
  last_checked_at      = ph.checked_at,
  last_quality         = ph.quality
FROM (
  SELECT DISTINCT ON (target_id)
    target_id, status, latency_ms, packet_loss_pct, jitter_ms, checked_at,
    COALESCE(quality, 'GOOD') AS quality
  FROM ping_history
  WHERE checked_at >= NOW() - INTERVAL '3 hours'
  ORDER BY target_id, checked_at DESC
) ph
WHERE t.id = ph.target_id;

-- 4. Device dimension snapshots (required for incident UI to resolve names).
INSERT INTO device_dimension_history
  (device_id, target_id, valid_from, device_name, panel_name, dashboard_name,
   user_id, device_type, is_critical, is_muted)
SELECT
  dv.id,
  dv.target_id,
  NOW() - INTERVAL '31 days',
  dv.name,
  p.name,
  d.name,
  dv.user_id,
  dv.type,
  dv.is_critical,
  COALESCE(dv.notifications_muted, FALSE)
FROM devices dv
JOIN panels     p ON p.id = dv.panel_id
JOIN dashboards d ON d.id = p.dashboard_id
WHERE NOT EXISTS (
  SELECT 1 FROM device_dimension_history ddh WHERE ddh.device_id = dv.id
);

-- 5. Synthetic incidents: 4 per target spread across the 30-day window.
--    Offsets are staggered per target so they don't all coincide. Skipped for
--    targets already known (pre-seed) to be DOWN — see step 1b — since a
--    target confirmed unreachable by live monitoring has no real "resolved"
--    incident history to fabricate.
INSERT INTO incidents
  (target_id, status, started_at, ended_at, duration_seconds, sample_count)
SELECT
  t.id,
  s.status,
  s.started_at,
  s.started_at + (s.dur_min || ' minutes')::INTERVAL,
  (s.dur_min * 60)::REAL,
  GREATEST(1, (s.dur_min / 10))
FROM targets t
JOIN _seed_prior_status ps ON ps.target_id = t.id AND ps.prior_status <> 'DOWN'
CROSS JOIN LATERAL (
  VALUES
    ('DOWN'::TEXT,       NOW() - INTERVAL '28 days'
       - (abs(hashtext(t.id::TEXT || 'i1')) % 1440 || ' minutes')::INTERVAL, 12),
    ('FLICKERING'::TEXT, NOW() - INTERVAL '21 days'
       - (abs(hashtext(t.id::TEXT || 'i2')) % 1440 || ' minutes')::INTERVAL, 25),
    ('DOWN'::TEXT,       NOW() - INTERVAL '14 days'
       - (abs(hashtext(t.id::TEXT || 'i3')) % 1440 || ' minutes')::INTERVAL, 8),
    ('FLICKERING'::TEXT, NOW() - INTERVAL '7 days'
       - (abs(hashtext(t.id::TEXT || 'i4')) % 1440 || ' minutes')::INTERVAL, 40)
) AS s(status, started_at, dur_min);

-- 6. Status-change log entries so audit/history views have events. Same
--    always-DOWN skip as step 5 — this is the table that "פעיל לאחרונה"
--    (last_up_at) is actually computed from, so this is the fix for a
--    permanently-down device showing a bogus last-active timestamp.
INSERT INTO logs
  (user_id, entity_type, entity_id, action_type, previous_value, new_value,
   performed_by, timestamp)
SELECT
  NULL,
  'target',
  t.id,
  'status_change',
  jsonb_build_object('status', s.from_st),
  jsonb_build_object('status', s.to_st),
  'seed-history',
  s.ts
FROM targets t
JOIN _seed_prior_status ps ON ps.target_id = t.id AND ps.prior_status <> 'DOWN'
CROSS JOIN LATERAL (
  VALUES
    ('UP'::TEXT,         'DOWN'::TEXT,       NOW() - INTERVAL '28 days' - (abs(hashtext(t.id::TEXT||'l1'))%600||' seconds')::INTERVAL),
    ('DOWN',             'UP',               NOW() - INTERVAL '28 days' - (abs(hashtext(t.id::TEXT||'l1'))%600||' seconds')::INTERVAL + INTERVAL '12 min'),
    ('UP',               'FLICKERING',       NOW() - INTERVAL '21 days' - (abs(hashtext(t.id::TEXT||'l2'))%600||' seconds')::INTERVAL),
    ('FLICKERING',       'UP',               NOW() - INTERVAL '21 days' - (abs(hashtext(t.id::TEXT||'l2'))%600||' seconds')::INTERVAL + INTERVAL '25 min'),
    ('UP',               'DOWN',             NOW() - INTERVAL '14 days' - (abs(hashtext(t.id::TEXT||'l3'))%600||' seconds')::INTERVAL),
    ('DOWN',             'UP',               NOW() - INTERVAL '14 days' - (abs(hashtext(t.id::TEXT||'l3'))%600||' seconds')::INTERVAL + INTERVAL '8 min'),
    ('UP',               'FLICKERING',       NOW() - INTERVAL '7 days'  - (abs(hashtext(t.id::TEXT||'l4'))%600||' seconds')::INTERVAL),
    ('FLICKERING',       'UP',               NOW() - INTERVAL '7 days'  - (abs(hashtext(t.id::TEXT||'l4'))%600||' seconds')::INTERVAL + INTERVAL '40 min')
) AS s(from_st, to_st, ts);

-- ── Summary ──────────────────────────────────────────────────────────────────
SELECT 'targets',             COUNT(*)::TEXT FROM targets;
SELECT 'ping_history rows',   COUNT(*)::TEXT FROM ping_history WHERE checked_at < NOW() - INTERVAL '1 hour';
SELECT 'incidents',           COUNT(*)::TEXT FROM incidents;
SELECT 'dim snapshots',       COUNT(*)::TEXT FROM device_dimension_history;
SELECT 'log entries (total)', COUNT(*)::TEXT FROM logs;
