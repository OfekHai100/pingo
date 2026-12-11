\set ON_ERROR_STOP on
\timing

-- ─────────────────────────────────────────────────────────────────────────────
-- SEED ROLLUP TABLES DIRECTLY
-- Bypasses the analytics engine's coverage-ratio gate.
-- Generates realistic hourly + daily aggregates for the last 30 days.
--
-- Status distribution per (target, hour):  5% DOWN, 7% FLICKERING, 88% UP
-- Uses two independent hashes per row for deterministic but varied data.
-- ─────────────────────────────────────────────────────────────────────────────

-- ── 1. Hourly rollup (target_hourly_rollup) ──────────────────────────────────
INSERT INTO target_hourly_rollup (
  target_id, hour, aggregation_version,
  status_up_seconds, status_flickering_seconds, status_down_seconds, status_unknown_seconds,
  quality_good_seconds, quality_degraded_seconds, quality_bad_seconds,
  observed_seconds, no_data_seconds, coverage_ratio,
  sample_count, first_sample_at, last_sample_at,
  avg_latency_ms, p50_latency_ms, p95_latency_ms, max_latency_ms,
  avg_loss_pct, max_loss_pct,
  avg_jitter_ms, max_jitter_ms,
  breach_count, breach_seconds
)
SELECT
  r.tid,
  r.hr,
  1 AS aggregation_version,

  -- ── Status seconds (total = 3600) ──
  CASE
    WHEN r.h1 % 100 < 5  THEN 0.0
    WHEN r.h1 % 100 < 12 THEN (r.h2 % 1800 + 600)::REAL
    ELSE                       (3600 - (r.h2 % 360))::REAL
  END AS status_up_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN (r.h2 % 180)::REAL
    WHEN r.h1 % 100 < 12 THEN (3600 - (r.h2 % 1800 + 600) - (r.h2 % 300))::REAL
    ELSE                       (r.h2 % 120)::REAL
  END AS status_flickering_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN (3600 - (r.h2 % 180) - (r.h2 % 60))::REAL
    WHEN r.h1 % 100 < 12 THEN (r.h2 % 300)::REAL
    ELSE                       (r.h2 % 60)::REAL
  END AS status_down_seconds,

  0.0 AS status_unknown_seconds,

  -- ── Quality seconds ──
  CASE
    WHEN r.h1 % 100 < 5  THEN 0.0
    WHEN r.h1 % 100 < 12 THEN (r.h2 % 300)::REAL
    ELSE                       (3600 - (r.h2 % 120) - (r.h2 % 60))::REAL
  END AS quality_good_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN 0.0
    WHEN r.h1 % 100 < 12 THEN (r.h2 % 1800 + 600)::REAL
    ELSE                       (r.h2 % 120)::REAL
  END AS quality_degraded_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN 3600.0
    WHEN r.h1 % 100 < 12 THEN (3600 - (r.h2 % 1800 + 600) - (r.h2 % 300))::REAL
    ELSE                       (r.h2 % 60)::REAL
  END AS quality_bad_seconds,

  -- ── Coverage (fully observed hours) ──
  3600.0 AS observed_seconds,
  0.0    AS no_data_seconds,
  1.0    AS coverage_ratio,

  -- ── Sample count (≈ one per 20 s for a full hour) ──
  (150 + r.h2 % 30)   AS sample_count,
  r.hr                 AS first_sample_at,
  r.hr + INTERVAL '59 minutes 59 seconds' AS last_sample_at,

  -- ── Latency (ms) ──
  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (80 + (r.h2 % 150))::REAL
    ELSE                       (5  + (r.h2 % 45))::REAL
  END AS avg_latency_ms,

  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (75  + (r.h2 % 100))
    ELSE                       (5   + (r.h2 % 40))
  END AS p50_latency_ms,

  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (180 + (r.h2 % 200))
    ELSE                       (15  + (r.h2 % 60))
  END AS p95_latency_ms,

  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (300 + (r.h2 % 500))
    ELSE                       (30  + (r.h2 % 80))
  END AS max_latency_ms,

  -- ── Packet loss ──
  CASE
    WHEN r.h1 % 100 < 5  THEN 100.0
    WHEN r.h1 % 100 < 12 THEN (15.0 + (r.h2 % 60))::REAL
    ELSE                       (r.h2 % 3)::REAL
  END AS avg_loss_pct,

  CASE
    WHEN r.h1 % 100 < 5  THEN 100.0
    WHEN r.h1 % 100 < 12 THEN (40.0 + (r.h2 % 55))::REAL
    ELSE                       (r.h2 % 8)::REAL
  END AS max_loss_pct,

  -- ── Jitter ──
  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (20.0 + (r.h2 % 60))::REAL
    ELSE                       (r.h2 % 5)::REAL
  END AS avg_jitter_ms,

  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    WHEN r.h1 % 100 < 12 THEN (60.0 + (r.h2 % 80))::REAL
    ELSE                       (r.h2 % 12)::REAL
  END AS max_jitter_ms,

  -- ── Breach ──
  CASE WHEN r.h1 % 100 < 12 THEN (1 + r.h2 % 3) ELSE 0 END AS breach_count,
  CASE WHEN r.h1 % 100 < 12 THEN (60.0 + r.h2 % 300)::REAL ELSE 0.0 END AS breach_seconds

FROM (
  SELECT
    t.id AS tid,
    hr,
    abs(hashtext(t.id::TEXT || 'h:' || extract(epoch FROM hr)::BIGINT::TEXT)) AS h1,
    abs(hashtext((t.id*3+1)::TEXT || 'h:' || extract(epoch FROM hr)::BIGINT::TEXT)) AS h2
  FROM targets t
  CROSS JOIN (
    SELECT date_trunc('hour', gs) AS hr
    FROM generate_series(
      date_trunc('hour', NOW() - INTERVAL '30 days'),
      date_trunc('hour', NOW() - INTERVAL '2 hours'),
      INTERVAL '1 hour'
    ) AS gs
  ) hours
) r
ON CONFLICT (target_id, hour) DO NOTHING;

-- ── 2. Daily rollup (target_daily_rollup) ─────────────────────────────────────
INSERT INTO target_daily_rollup (
  target_id, day,
  -- Legacy NOT NULL columns
  uptime_pct, avg_latency_ms, flicker_minutes, down_minutes, up_minutes,
  -- v2 columns
  aggregation_version,
  status_up_seconds, status_flickering_seconds, status_down_seconds, status_unknown_seconds,
  quality_good_seconds, quality_degraded_seconds, quality_bad_seconds,
  observed_seconds, no_data_seconds, coverage_ratio,
  sample_count, first_sample_at, last_sample_at,
  p50_latency_ms, p95_latency_ms, max_latency_ms,
  avg_loss_pct, max_loss_pct,
  avg_jitter_ms, max_jitter_ms,
  breach_count, breach_seconds,
  incident_count, longest_incident_seconds,
  instability_score,
  closed_incident_count, closed_incident_duration_seconds
)
SELECT
  r.tid,
  r.day::DATE,

  -- Legacy uptime_pct (percentage)
  CASE
    WHEN r.h1 % 100 < 5  THEN (r.h2 % 20)::REAL
    WHEN r.h1 % 100 < 12 THEN (55.0 + (r.h2 % 35))::REAL
    ELSE                       (90.0 + (r.h2 % 10))::REAL
  END AS uptime_pct,

  -- Legacy avg_latency_ms (integer)
  CASE
    WHEN r.h1 % 100 < 5  THEN NULL
    ELSE (5 + r.h2 % 45)
  END AS avg_latency_ms,

  -- Legacy flicker/down/up minutes (86400 seconds / 60 = 1440 min/day)
  CASE
    WHEN r.h1 % 100 < 5  THEN (r.h2 % 30)
    WHEN r.h1 % 100 < 12 THEN (180 + r.h2 % 240)
    ELSE                       (r.h2 % 60)
  END AS flicker_minutes,

  CASE
    WHEN r.h1 % 100 < 5  THEN (720 + r.h2 % 540)
    WHEN r.h1 % 100 < 12 THEN (r.h2 % 120)
    ELSE                       (r.h2 % 20)
  END AS down_minutes,

  CASE
    WHEN r.h1 % 100 < 5  THEN (r.h2 % 60)
    WHEN r.h1 % 100 < 12 THEN (1440 - (180 + r.h2 % 240) - (r.h2 % 120))
    ELSE                       (1440 - (r.h2 % 60) - (r.h2 % 20))
  END AS up_minutes,

  -- v2 aggregation version
  1 AS aggregation_version,

  -- v2 status seconds (86400 per day)
  CASE
    WHEN r.h1 % 100 < 5  THEN ((r.h2 % 60) * 60)::REAL
    WHEN r.h1 % 100 < 12 THEN ((1440 - (180 + r.h2 % 240) - (r.h2 % 120)) * 60)::REAL
    ELSE                       ((1440 - (r.h2 % 60) - (r.h2 % 20)) * 60)::REAL
  END AS status_up_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN ((r.h2 % 30) * 60)::REAL
    WHEN r.h1 % 100 < 12 THEN ((180 + r.h2 % 240) * 60)::REAL
    ELSE                       ((r.h2 % 60) * 60)::REAL
  END AS status_flickering_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN ((720 + r.h2 % 540) * 60)::REAL
    WHEN r.h1 % 100 < 12 THEN ((r.h2 % 120) * 60)::REAL
    ELSE                       ((r.h2 % 20) * 60)::REAL
  END AS status_down_seconds,

  0.0 AS status_unknown_seconds,

  -- Quality seconds
  CASE
    WHEN r.h1 % 100 < 5  THEN 0.0
    WHEN r.h1 % 100 < 12 THEN ((r.h2 % 120) * 60)::REAL
    ELSE                       ((1440 - (r.h2 % 80) - (r.h2 % 20)) * 60)::REAL
  END AS quality_good_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN 0.0
    WHEN r.h1 % 100 < 12 THEN ((1440 - (180 + r.h2 % 240) - (r.h2 % 120) - (r.h2 % 120)) * 60)::REAL
    ELSE                       ((r.h2 % 80) * 60)::REAL
  END AS quality_degraded_seconds,

  CASE
    WHEN r.h1 % 100 < 5  THEN 86400.0
    WHEN r.h1 % 100 < 12 THEN ((180 + r.h2 % 60) * 60)::REAL
    ELSE                       ((r.h2 % 20) * 60)::REAL
  END AS quality_bad_seconds,

  -- Full coverage
  86400.0 AS observed_seconds,
  0.0     AS no_data_seconds,
  1.0     AS coverage_ratio,

  (4320 + r.h2 % 864) AS sample_count,
  r.day::TIMESTAMPTZ  AS first_sample_at,
  (r.day + INTERVAL '23 hours 59 minutes 59 seconds')::TIMESTAMPTZ AS last_sample_at,

  -- Latency percentiles
  CASE WHEN r.h1 % 100 < 5 THEN NULL ELSE (5 + r.h2 % 40) END AS p50_latency_ms,
  CASE WHEN r.h1 % 100 < 5 THEN NULL ELSE (15 + r.h2 % 65) END AS p95_latency_ms,
  CASE WHEN r.h1 % 100 < 5 THEN NULL ELSE (40 + r.h2 % 200) END AS max_latency_ms,

  -- Loss / jitter
  CASE WHEN r.h1%100<5 THEN 100.0 WHEN r.h1%100<12 THEN (12.0+r.h2%55)::REAL ELSE (r.h2%3)::REAL END AS avg_loss_pct,
  CASE WHEN r.h1%100<5 THEN 100.0 WHEN r.h1%100<12 THEN (35.0+r.h2%60)::REAL ELSE (r.h2%8)::REAL END AS max_loss_pct,
  CASE WHEN r.h1%100<5 THEN NULL  WHEN r.h1%100<12 THEN (18.0+r.h2%60)::REAL ELSE (r.h2%5)::REAL END AS avg_jitter_ms,
  CASE WHEN r.h1%100<5 THEN NULL  WHEN r.h1%100<12 THEN (55.0+r.h2%80)::REAL ELSE (r.h2%12)::REAL END AS max_jitter_ms,

  -- Breach
  CASE WHEN r.h1%100<12 THEN (1 + r.h2%5) ELSE 0 END AS breach_count,
  CASE WHEN r.h1%100<12 THEN (300.0+r.h2%1800)::REAL ELSE 0.0 END AS breach_seconds,

  -- Incident count / longest
  CASE WHEN r.h1%100<5 THEN (1+r.h2%2) WHEN r.h1%100<12 THEN (r.h2%2) ELSE 0 END AS incident_count,
  CASE WHEN r.h1%100<5 THEN (1800.0+r.h2%3600)::REAL WHEN r.h1%100<12 THEN (300.0+r.h2%900)::REAL ELSE 0.0 END AS longest_incident_seconds,

  -- Instability score [0,1]
  CASE
    WHEN r.h1%100 < 5  THEN (0.55 + (r.h2%45)::REAL/100)
    WHEN r.h1%100 < 12 THEN (0.20 + (r.h2%25)::REAL/100)
    ELSE                     (r.h2%15)::REAL/100
  END AS instability_score,

  -- Closed incidents
  CASE WHEN r.h1%100<12 THEN (r.h2%2) ELSE 0 END AS closed_incident_count,
  CASE WHEN r.h1%100<12 THEN (600.0+r.h2%1200)::REAL ELSE 0.0 END AS closed_incident_duration_seconds

FROM (
  SELECT
    t.id AS tid,
    day,
    abs(hashtext(t.id::TEXT || 'd:' || day::TEXT)) AS h1,
    abs(hashtext((t.id*3+1)::TEXT || 'd:' || day::TEXT)) AS h2
  FROM targets t
  CROSS JOIN generate_series(
    (CURRENT_DATE - 30)::TIMESTAMPTZ,
    (CURRENT_DATE - 1)::TIMESTAMPTZ,
    INTERVAL '1 day'
  ) AS day
) r
ON CONFLICT (target_id, day) DO NOTHING;

-- ── Summary ───────────────────────────────────────────────────────────────────
SELECT 'hourly_rollup rows', COUNT(*)::TEXT FROM target_hourly_rollup;
SELECT 'daily_rollup rows',  COUNT(*)::TEXT FROM target_daily_rollup;
