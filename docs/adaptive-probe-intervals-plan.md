# Plan: Fleet-size-adaptive probe intervals & retention

This makes the four `ping` intervals (and optionally `ping_history_retention_days`)
**derived from the live target count `N`** instead of static, using the capacity
math below. It is additive and **off by default** — existing deployments are
unchanged until they opt in.

---

## 1. Goal & non-goals

**Goal:** when enabled, the scheduler keeps average concurrent probes ≈ a target
fraction of the worker pool *even in a full outage*, by computing
`interval_up / interval_flickering / interval_down_min / interval_down_max` from
`N`, `workers`, and `timeout_ms`. Surfaces what it chose via metrics.

**Non-goals:** changing the probe engine, the state machine, or per-probe
`ping_history` writes. No auto-scaling of `workers` (that is an operator/host
decision; we only *signal* when the fleet exceeds single-instance capacity).

---

## 2. Design summary

Introduce a single source of truth for the *effective* intervals:

```go
type EffectiveIntervals struct{ UpSec, FlickSec, DownMinSec, DownMaxSec int }
```

- Stored on the scheduler behind an `atomic.Pointer[EffectiveIntervals]`.
- A **pure function** `ComputeAdaptiveIntervals(n int, p PingConfig) EffectiveIntervals`
  holds all the math (unit-testable, no I/O).
- `intervalForStatus`, `initProbeSchedule`, `staleAfter`, the startup log, and
  `ThresholdWarnings` all read the pointer instead of `cfg.Ping.*` directly.
- **Non-adaptive mode:** the pointer is populated once at boot from today's static
  config values → behaviour is byte-for-byte identical to now.
- **Adaptive mode:** the pointer is recomputed from live `N` (with hysteresis).
  Interval changes take effect naturally on each target's *next* reschedule — no
  forced re-scheduling, no thundering herd.

---

## 3. Config schema

New `ping.adaptive` block. When `enabled: false` (default) everything else is
ignored and the existing scalar intervals are used.

```yaml
ping:
  timeout_ms: 1200
  burst: 3
  burst_down: 1
  workers: 256
  # Used only when adaptive.enabled = false (today's behaviour):
  interval_up_seconds: 30
  interval_flickering_seconds: 10
  interval_down_min_seconds: 10
  interval_down_max_seconds: 60
  adaptive:
    enabled: false
    target_busy_fraction: 0.40   # α  — share of the worker pool to use at full outage
    spawn_overhead_ms: 25        # per ping.exe spawn (Windows); 0 for the TCP path
    up_rtt_estimate_ms: 20       # assumed reply time for UP probes
    flick_timeout_fraction: 0.5  # γ  — share of burst packets that time out while flickering
    flick_fleet_fraction: 0.15   # φ  — worst-case fraction flickering simultaneously
    max_spawn_rate: 400          # processes/sec ceiling for a healthy fleet
    # bounds / pins (set lo == hi to pin a value):
    up_min_seconds: 20
    up_max_seconds: 120
    flick_min_seconds: 10
    down_min_floor_seconds: 10
    down_max_floor_seconds: 60
    down_max_ceiling_seconds: 600
```

**Pinning:** because adaptive mode ignores the scalar `interval_*` fields, an
operator pins a value by setting its `*_min == *_max` (e.g. `up_min_seconds: 30`,
`up_max_seconds: 30`). This avoids needing to convert the scalar fields to
pointers to distinguish "unset" from "zero."

---

## 4. The math

### Symbols & derived constants

| Symbol | Meaning | Source |
|---|---|---|
| `N` | live active target count | `len(s.states)` |
| `W` | worker pool | `cfg.Ping.Workers` (256) |
| `α` | target busy fraction | `adaptive.target_busy_fraction` (0.40) |
| `B = αW` | worker-second budget / sec (avg allowed concurrent probes) | derived (≈102 at defaults) |
| `t₀` | `timeout_ms / 1000` | 1.2 s |
| `s₀` | `spawn_overhead_ms / 1000` | 0.025 s |
| `b`, `b_d` | `burst`, `burst_down` | 3, 1 |

**Per-probe cost (worker-seconds), the heart of it:**

```
C_down  = b_d · (t₀ + s₀)                 = 1·(1.2+0.025)    = 1.225 s   ← dominant
C_up    = b   · (rtt_est + s₀)            = 3·(0.02+0.025)   = 0.135 s
C_flick = b   · (γ·t₀ + s₀)               = 3·(0.5·1.2+0.025) = 1.875 s
```

### Interval equations

**DOWN — sized against the worst case (every target DOWN, each probe burns `C_down`):**

```
require   N · C_down / M_down ≤ B        (M_down = mean down interval)
⇒ M_down = max( down_min_floor / 0.4 ,  N · C_down / B )
  down_min = clamp( round(0.4 · M_down), down_min_floor, … )
  down_max = clamp( round(1.6 · M_down), down_max_floor, down_max_ceiling )
```

(0.4 / 1.6 keeps mean = `M_down` with a 4× min→max spread, preserving the
randomised cadence that de-clusters dead hosts.)

**UP — max of three constraints (concurrency, spawn-rate, detection-latency SLA):**

```
T_up = clamp( max( N·C_up/B ,  N·b / max_spawn_rate ,  up_min ), up_min, up_max )
```

**FLICKERING — bounded share of budget for a flap storm, never slower than UP:**

```
T_flick = clamp( max( φ·N·C_flick / (0.5·B), flick_min ), flick_min, T_up )
```

**Fallback alias:** `interval_seconds := T_up`.

### Worked examples (these are the test oracle)

With defaults (`α=0.4 ⇒ B=102.4`, `C_down=1.225`):

| N | `M_down` = max(25, N·1.225/102.4) | → down_min/max | T_up = max(N·3/400, 20) | T_flick |
|---|---|---|---|---|
| 500 | 25 | 10 / 60 | 20 | 10 |
| 1,000 | 25 | 10 / 60 | 20–30 | 10 |
| 2,500 | 30 | 12 / 60 | 30 | 14 |
| 5,000 | 60 | 24 / 96 | 38 | 28 |
| 10,000 | 120 | 48 / 192 | 75 | 55 |

Sanity invariant (must hold for every row): `N·C_down / mean(down) ≤ B`. By
construction it sits at exactly `α·W`, i.e. ~40 % busy workers at full outage —
the rest is headroom. Lower `α` for more headroom; raise it to pack more targets
per instance. This reproduces the shape of the original recommendation table
(the hand-table was ≈ `α=0.35`).

### Retention (Phase 3, optional & guarded)

```
rows_per_target_day ≈ 86400 / T_up           (healthy-fleet upper bound: every probe writes 1 row)
daily_bytes         = N · (86400 / T_up) · R  (R ≈ 200 B/row, measured/configurable)
days                = floor( disk_budget_bytes / daily_bytes )
retention_days      = clamp( 7·floor(days/7), 7, 90 )     ← week-granular (partitions drop by ISO week)
```

Framed strictly as a **cap, never an expander**, with a hard floor of 7 and loud
logging on any change — see §7.

### Implemented storage-budget guard

The deployed configuration enables Phase 3 with:

```yaml
rollup:
  ping_history_retention_days: 30
  app_data_budget_gb: 36
  non_history_reserve_gb: 8
  ping_history_estimated_row_bytes: 200
  ping_history_min_retention_days: 7
```

plus two hard-guard fields added to close every way the budget could be exceeded:

```yaml
rollup:
  ping_history_hard_floor_days: 1
  ping_history_pause_threshold_pct: 95
```

This leaves 28 GiB for raw `ping_history`. The controller evaluates every
15 minutes and uses the larger of:

- projected writes from the live UP / FLICKERING / DOWN status mix and effective
  probe intervals; and
- observed bytes/day derived from current history size and oldest retained
  sample.

It reserves eight additional days for weekly-partition boundary/check timing,
rounds shortened retention down to complete weeks, never expands beyond the
configured 30 days, and drops fully expired partitions immediately. Prometheus
is independently capped at 5 GB in Docker Compose.

**Hardening — the budget is now strictly enforced (three layers):**

1. **Dynamic reserve.** The non-history reserve is the *larger* of
   `non_history_reserve_gb` and the *measured* non-history footprint
   (`pg_database_size − ping_history`). Growth in other tables shrinks the raw
   budget instead of silently pushing total DB usage past `app_data_budget_gb`.
2. **Budget is authoritative below the soft minimum.** When even
   `ping_history_min_retention_days` cannot fit the budget, retention drops below
   it down to `ping_history_hard_floor_days` (most aggressive weekly-partition
   drop) — the previous code kept the soft minimum and let usage exceed budget.
3. **Write-pause valve.** Weekly partitions can't be reclaimed below the current
   week, so when raw history still reaches `ping_history_pause_threshold_pct` of
   its budget the scheduler **pauses `ping_history` inserts** (Prometheus and live
   device status keep updating); writes resume automatically once usage falls a
   5-point margin below the threshold or a partition expires. This is the
   guarantee weekly granularity, write spikes, and row-size estimation error
   cannot otherwise provide.

Observability: `pinger_ping_history_write_paused`, `pinger_non_history_bytes`,
`pinger_ping_history_samples_dropped_total`, plus the existing
`pinger_retention_at_floor` / `_budget_ratio` gauges. The controller logs loudly
on every pause/resume transition.

---

## 5. Code changes by file

| File | Change |
|---|---|
| `internal/config/config.go` | Add `AdaptiveConfig` struct + `Adaptive` field on `PingConfig`; defaults in `applyDefaults`; `validate` tags (`α∈(0,1]`, fractions `0–1`, bounds `gte=1`). Add the pure **`ComputeAdaptiveIntervals(n, PingConfig) EffectiveIntervals`** here. |
| `internal/sched/sched.go` | Add `effective atomic.Pointer[EffectiveIntervals]`. At boot: store static values (non-adaptive) or `ComputeAdaptiveIntervals(N₀, …)`. Rewire `intervalForStatus` (270), `initProbeSchedule` (256), `staleAfter` (701), the startup log (118), and `ThresholdWarnings` (126) to read the pointer. In the `Run` loop after `buildCycleStates` (≈145): if adaptive, recompute on hysteresis trigger and `Store`. |
| `internal/metrics/metrics.go` | New gauges (see §8). |
| `internal/rollup/rollup.go` | Phase 3 only: optional disk-budget retention cap before `DropPartitionsOlderThan`. |
| `config.example.yaml` / docs | Document the block, the formula, and the scale-out ceiling. |

---

## 6. Dynamics & hysteresis

- Recompute **only when `N` crosses a band**, not every cycle: trigger if
  `|N − N_last| / N_last ≥ 10 %` **or** `N` crosses a power-of-two-ish tier
  boundary, and rate-limit to **≤ once per 2 min**. This stops intervals
  oscillating when `N` jitters by a few targets.
- On change: `Store` the new pointer,
  `log.Printf("sched: adaptive intervals N=%d up=%ds flick=%ds down=%d-%ds", …)`,
  update gauges. Existing `NextProbeAt` values are honoured; each target picks up
  the new interval at its next reschedule — inherently smooth.

---

## 7. Edge cases, safety, scale-out ceiling

- **N = 0** → all floors.
- **Ceiling hit:** if even at `up_max` / `down_max_ceiling` the budget is
  exceeded, clamp and raise `pinger_adaptive_at_ceiling{param} = 1` + a WARNING
  log: *"fleet N exceeds single-instance capacity at workers=W; raise workers,
  lower timeout_ms, or shard."* This is the explicit "you must scale out" signal.
- **Same-IP targets:** the per-IP / per-/24 limiters serialise probes to a shared
  IP, so real concurrency is ≤ the formula's estimate (safe/conservative
  direction). Note it; do not model it.
- **Retention guard (Phase 3):** never deletes below 7 days or below the
  configured static value; only *shortens* further when projected growth would
  blow the disk budget; every adjustment logged loudly. (Auto-deletion driven by
  disk is the riskiest piece — hence opt-in, capped, and last.)
- **Backward compat:** `enabled:false` default ⇒ zero behavioural change; the
  scalar interval fields keep working exactly as today.

---

## 8. Observability

New gauges so the auto-tuner is never a black box:
`pinger_effective_interval_up_seconds`, `…_flickering_…`, `…_down_min_…`,
`…_down_max_…`, `pinger_estimated_busy_workers` (current `Σ C_status/T_status`),
`pinger_adaptive_headroom_ratio` (`busy/W`), `pinger_adaptive_at_ceiling{param}`,
and (Phase 3) `pinger_effective_retention_days`. Add a small Grafana row:
effective intervals + headroom + `OverdueTargets`.

---

## 9. Testing

- **Table-driven** on `ComputeAdaptiveIntervals` reproducing §4's table within
  ±1 tier (the oracle).
- **Invariant/property:** for random `N∈[1,50000]`, assert
  `N·C_down/mean(down) ≤ B`, monotonic non-decreasing intervals in `N`, and all
  bounds/pins respected.
- **Hysteresis:** a ±5 % `N` wiggle yields no change; crossing the band does;
  rate-limit honoured.
- **Wiring:** non-adaptive boot reproduces current `intervalForStatus` outputs
  exactly (regression guard).

---

## 10. Phased rollout (de-risked)

- **Phase 0 — Advisory:** ship the pure function + gauges, `enabled:false`. Emit
  *what it would choose* vs the static values, changing nothing. Lets you validate
  against the real ~1,100-target fleet first.
- **Phase 1 — Static-adaptive:** compute once at boot from `N`; opt-in. Simplest
  live version.
- **Phase 2 — Dynamic:** continuous recompute with §6 hysteresis.
- **Phase 3 — (optional)** disk-budget retention cap, and/or replace the `C_*`
  *estimates* with **measured** probe durations (new histogram) to self-calibrate
  to real host/network behaviour.

---

## 11. Risks & open questions

- The `C_*` constants are estimates; Phase 3 measurement removes that
  uncertainty. Until then, `α=0.4` carries the headroom.
- For the **current fleet (~1,100)** the formula returns essentially today's
  values, so the near-term value is Phase 0's *advisory* signal + headroom
  visibility, not a behaviour change — the payoff is when the fleet grows past
  ~2,500.
- Decide: should pins live as `min==max` (no struct change, recommended) or as
  explicit `*int` override fields (cleaner config, but a typed-config change)?

---

## Appendix — grounding in the current code

- Probe path (Windows): `internal/ping/icmpprobe_windows.go` shells out to
  `ping -n 1 -w <timeout_ms>` **once per burst packet, sequentially**; a DOWN
  packet blocks the full timeout. Hence `C_down` dominates.
- Concurrency cap: `internal/sched/sched.go` `Run` dispatches all due targets to a
  `workers`-slot pool; average busy workers = average concurrent `ping.exe`.
- Per-probe persistence: `recordPingHistorySample` writes **one row per probe**
  (no sampling) → drives the retention math.
- Current interval logic: `intervalForStatus` (sched.go) reads `cfg.Ping.*`
  directly today; this plan routes it through `EffectiveIntervals`.
- Defaults confirmed in `config.go applyDefaults`: `Workers=256`, `Burst=3`,
  `BurstDown=1`, `TimeoutMs=1200`; retention default 90, week-granular drop via
  `retentionWeeksFromDays = ceil(days/7)` in `internal/rollup/rollup.go`.
