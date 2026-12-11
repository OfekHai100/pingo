# Plan: Self-tuning to host resources (disk & RAM)

The app should measure the machine it runs on and cap its own footprint to a
*share* of it — shrinking when the box gets full, growing when there is room — so
it never starves the host. This is **additive and off by default**, and it reuses
the enforcement machinery already built (the storage-budget guard + write-pause,
and the fleet-size-adaptive probe intervals).

---

## 1. Goal & non-goals

**Goal:** a **ResourceGovernor** that periodically senses free/total **disk**,
**RAM**, and **CPU**, derives per-resource budgets as a configurable share of the
machine, and drives the existing knobs so total app usage stays within those
budgets as the host's free resources change.

**Non-goals:** tuning Postgres/Prometheus *internals* live (their memory and
on-disk caps are container-boot settings — covered as install-time derivation, not
runtime). No new heavyweight dependency. **No requirement for Windows admin /
elevation** (see §9).

---

## 2. Design summary — and what already exists

A single `ResourceGovernor` goroutine: **sense → compute budgets → apply →
publish → repeat (with hysteresis)**.

Reuse, don't rebuild:

| Already in place | Reused as |
|---|---|
| Storage-budget guard (`rollup/retention.go`: dynamic reserve, hard floor, **write-pause valve**) | The **disk enforcer**. Governor feeds it a *dynamic* `app_data_budget` instead of the static 36 GiB. |
| Adaptive intervals (`config.ComputeAdaptiveIntervals`, `EffectiveIntervals`, `sched.AdaptiveStatus`) | Probe load already self-sizes to keep busy workers ≤ α·**W**. Governor now sets **W** from RAM/CPU, so load scales to the machine. |
| `storagewatch` (polls `GetStorageStats` → metrics) | Sibling/extension pattern for the governor's sensor loop. |
| `db.MaxConns = clamp(workers/4, 32, 128)` (`config.go`) | DB pool already follows `workers`; just feed it the adapted `workers`. |

Genuinely new pieces: a **host sensor** (disk/RAM/CPU), the **budget math**, a
**GOMEMLIMIT/GOMAXPROCS setter**, and (Phase 2) a **dynamic worker semaphore** +
**RAM load-shed valve**.

---

## 3. Sensing the host

Cross-platform, no new dependency — use build-tagged files exactly like the
existing `icmpprobe_windows.go` / `icmpprobe_other.go`:

- **Windows** (the air-gapped prod target): `GlobalMemoryStatusEx` (total/avail
  RAM), `GetDiskFreeSpaceExW` (free/total on the data volume),
  `GetProcessMemoryInfo` on `GetCurrentProcess()` (own RSS) — all via
  `golang.org/x/sys/windows`. **Use these direct Win32 calls, not WMI or
  Performance Counters**, which can require group membership / elevation (see §9).
- **Linux/dev:** `/proc/meminfo`, `syscall.Statfs`, `/proc/self/statm`.
- **CPU:** `runtime.NumCPU()`.

**Which disk?** A new `resource.data_path` config (default: the drive of the
working dir, or an explicit path). On the all-in-one Windows Server, Postgres data
lives on the same box → measurable directly. *Dev caveat:* under Docker Desktop
the DB is inside the VM's vhdx, so host free-disk ≠ DB free-disk — documented as a
known dev-only inaccuracy (prod is single-box).

---

## 4. The budget math

One uniform formula per resource R (total `T`, available `A`, our current usage `U`):

```
usable  = min(  T × shareOfTotal ,            // good-citizen cap vs the whole machine
                (A + U) × shareOfAvailable )   // vs what is actually free now (+U avoids ratcheting to zero)
budget  = clamp( usable − margin ,  floor ,  min(ceil, staticConfigCap) )
```

- `shareOfTotal` keeps us modest even when the box is idle; `shareOfAvailable`
  yields to other apps when the box is busy; `min` of the two is conservative.
- `+U` (add back our own usage) makes the target **stable** — without it, once we
  filled the free space the budget would collapse toward zero.
- `floor` = always-functional minimum; explicit static config (`workers`,
  `app_data_budget_gb`, …) is the **ceiling** when the governor is on.

### Instantiated per resource (defaults)

**Disk → `app_data_budget`** (fed to the storage guard):

```
appDataUsage  = DatabaseBytes + reportArtifactsBytes        // GetStorageStats + artifacts dir
appDataBudget = clamp( min(totalDisk×0.60, (freeDisk+appDataUsage)×0.80) − 5 GiB,
                       floor = minRetentionDays×dailyBytes + nonHistoryReserve,
                       ceil  = app_data_budget_gb (static cap) )
```

As free disk falls, `appDataBudget` falls → retention shortens → the **write-pause
valve** fires if even that cannot keep up. The hard guarantee already exists.

**RAM → `GOMEMLIMIT` + worker count + DB pool**:

```
ramBudget   = clamp( min(totalRAM×0.50, (availRAM+appRSS)×0.80) − 512 MiB, 256 MiB, ram.cap_mb )
GOMEMLIMIT  = ramBudget × 0.85            // soft GC ceiling (debug.SetMemoryLimit), NOT a target; rest for stacks + ping.exe children
workersRAM  = (ramBudget × 0.30) / perWorkerBytes      // perWorkerBytes ≈ 8 MiB (ping.exe RSS + goroutine)
```

**CPU → worker count + `GOMAXPROCS`**:

```
workersCPU  = NumCPU × 32
GOMAXPROCS  = clamp(round(NumCPU × 1.0), 1, NumCPU)
workers     = max( min(workersRAM, workersCPU, ping.workers), 8 )   // ping.workers is the absolute ceiling
MaxConns    = clamp(workers/4, 8, 64)
```

`workers` is exactly the **W** the adaptive-interval formulas consume, so probe
cadence, DB pool, and process-spawn load all cascade from one machine-derived
number. Worked example — a 4-core / 8 GiB box, mostly free:
`ramBudget ≈ min(4, ~6.4) − 0.5 ≈ 3.5 GiB`;
`workersRAM ≈ (3.5 GiB × 0.3)/8 MiB ≈ 134`, `workersCPU = 128` → **W = 128**
(vs the static 256), `GOMEMLIMIT ≈ 3 GiB`, `MaxConns = 32`.

### Bounded on both sides — it will not "pig out" when resources are plentiful

The `clamp(usable, floor, min(ceil, staticCap))` form gives every resource an
**absolute ceiling independent of how much is free**, so a big, mostly-idle machine
does not make the app balloon. The share-of-machine math only ever scales the app
*down* toward the floor on a constrained host; on an unconstrained host it plateaus
at these fixed ceilings:

- **Disk** never exceeds `rollup.app_data_budget_gb`, and history never exceeds
  `ping_history_retention_days` regardless of budget — two hard caps.
- **Workers / CPU / DB connections** never exceed `min(NumCPU×32, ping.workers)`,
  so concurrent `ping.exe`, CPU, and the DB pool (`MaxConns ≤ 64`) are bounded no
  matter how much RAM or disk is free.
- **RAM** never exceeds `resource.ram.cap_mb` (default 4 GiB). And `GOMEMLIMIT` is a
  *soft GC ceiling*, not an allocation target: actual RSS tracks the real working
  set (target count × per-target state + the already-bounded worker count) plus GC
  slack — a larger limit only relaxes GC frequency, it never makes the process hold
  memory the workload has no use for.

In other words: **scarce host → scale down to the floor; infinite host → plateau at
the ceiling.** Never unbounded.

### Low-spec hosts — the whole performance envelope is lowered, together

A weaker host does not just snap to the floor: between ceiling and floor the budgets
scale **continuously** with available resources, and the governor deliberately lowers
*every* performance knob in lock-step, so the app does proportionally **less work**
on a smaller machine:

| Knob | On a weaker host | Driven by |
|---|---|---|
| **Workers** | fewer | RAM + CPU |
| **Probe intervals** (up / flickering / down) | **longer** | workers — the adaptive-interval formulas size every cadence from `W` (`T ∝ N/(α·W)`), so fewer workers ⇒ proportionally longer intervals |
| **History retention** | shorter (→ 1-day floor) | free disk |
| **Burst** (packets per probe) | smaller (3 → 2 → 1) | CPU/RAM headroom — cheaper probes (trades a little quality-classification precision) |
| **DB pool / `GOMEMLIMIT` / `GOMAXPROCS`** | smaller | RAM / CPU |

`W` is the hub: the governor lowers it from RAM/CPU, and because the adaptive-interval
math already derives all cadences from `W`, the entire probe envelope stretches
automatically — **fewer, cheaper, less-frequent probes** — while the storage guard
independently shortens retention from disk and the burst step-down cuts per-probe
cost. A low-spec box therefore runs the *same monitoring, slower and lighter*, not a
broken subset; the minimum-viable floors (§7) are just the bottom of that ramp.

*Running properly* and *not killing the host* only conflict when the **fleet is too
large for the machine**, and the plan resolves that in favour of the host:

- **Disk:** the write-pause valve keeps live monitoring alive with no history rather
  than filling the disk and crashing the DB/host.
- **RAM:** the load-shed valve backs off to the floor; below that the
  **minimum-viable-host gate** fails loud-and-safe instead of OOM-killing the box.
- **CPU:** sweeps just run slower (no crash), and the CPU-pressure valve actively
  lengthens intervals on a saturated weak core.

So: **scarce host → run small but correct; host genuinely too small for the fleet →
fail loud and safe, never take the machine down with it.** The remedy then is fewer
targets or more resources — surfaced explicitly, never hidden.

---

## 5. Mapping budgets → knobs

| Knob | Derived from | Applied via | When |
|---|---|---|---|
| `app_data_budget` | free disk | storage guard reads a dynamic value (atomic) instead of static cfg | **runtime** |
| `ping_history` write-pause | (storage guard) | scheduler gate | **runtime — done** |
| `GOMEMLIMIT` | RAM budget | `debug.SetMemoryLimit` | **runtime** (safe anytime) |
| `GOMAXPROCS` | CPU | `runtime.GOMAXPROCS` | runtime (rare) |
| worker concurrency **W** | RAM + CPU | boot: pool size · live: dynamic semaphore | **boot (P1) → runtime (P2)** |
| probe intervals (up/flick/down) | **W** (governor-owned) | adaptive-interval formulas — lengthen as `W` drops | runtime |
| `burst` / `burst_down` (packets/probe) | CPU/RAM headroom | scheduler probe call | runtime (P2) |
| `db.MaxConns` | W / RAM | pgx pool config | boot (pool sized at start) |
| Prometheus `--storage.tsdb.retention.{size,time}` | free disk | compose args/env at render | **install/boot** |
| reports `retention_days` | free disk | reports retention worker | runtime/nightly |

The split that matters: **runtime-adaptive** (GOMEMLIMIT, app_data_budget,
intervals, write-pause) vs **boot-derived** (workers in P1, DB pool,
Prometheus/Postgres) vs **external** (container limits).

---

## 6. Adaptation loop & hysteresis

Governor ticks every **60 s** (RAM/CPU change fast) and shares the 15-min
storage-guard cadence for disk. Each tick: sense → compute → apply **only changed**
knobs, where "changed" = crosses a band (±10 %) or a tier, rate-limited
(≤ once/2 min per knob), logged on transition. `GOMEMLIMIT` and `app_data_budget`
are cheap to nudge live; `GOMAXPROCS`/pool size change rarely. Mirrors the
adaptive-intervals hysteresis already in `sched`.

---

## 7. Hard valves & floors (guarantees, not just targets)

- **Disk:** the **write-pause valve** (already built) — strict cap regardless of
  weekly-partition granularity, spikes, or row-size estimate error.
- **RAM:** `GOMEMLIMIT` makes the GC defend the heap ceiling (prevents runaway →
  OOM). Plus a **load-shed valve**: when `availRAM < criticalMargin`, the governor
  lowers the worker concurrency cap (parks workers) and/or signals the scheduler to
  lengthen intervals until RAM recovers — the RAM analogue of the disk pause.
- **CPU:** the scheduler already degrades gracefully under load (sweeps run slower,
  `OverdueTargets` rises) rather than crashing; an optional **CPU-pressure valve**
  (observe `SweepDuration` / overdue ratio) actively lengthens intervals and lowers
  worker concurrency when a weak or shared core is saturated.
- **Floors are minimum-*viable*, not comfortable:** workers ≥ 1, `GOMEMLIMIT`
  ≥ 64 MiB, `GOMAXPROCS` ≥ 1, and a **workload-derived** disk floor (one day of
  history for the *current* fleet + minimal reserve — megabytes for a small fleet,
  not a flat GiB). A modest fleet runs normally at the floor on a 1-core / low-RAM /
  nearly-full box.
- **Minimum-viable-host gate (the tie-break):** when even the floors exceed what the
  host can safely give (free disk or available RAM below the floor plus an OS
  margin), the governor does **not** blindly run at the floor and risk the host. It
  logs a loud, specific error (`host has X free; Pingo needs ≥ Y for the current
  fleet — reduce targets or add resources`), holds at the smallest safe footprint
  (history paused, intervals maxed, minimal workers), and if the host still cannot
  host even that, halts cleanly rather than OOM-killing the box. **Protecting the
  host wins when the two goals conflict** — a crashed host loses the monitor too.

---

## 8. Config schema

```yaml
resource:
  enabled: false
  data_path: ""                 # drive/dir to measure; default = working-dir drive
  poll_interval_seconds: 60
  disk:  { share_of_total: 0.60, share_of_available: 0.80, margin_gb: 5 }
  ram:   { share_of_total: 0.50, share_of_available: 0.80, margin_mb: 512,
           cap_mb: 4096,              # ABSOLUTE ceiling — RAM budget never exceeds this, however much is free
           gomemlimit_fraction: 0.85, per_worker_mb: 8, worker_ram_share: 0.30,
           critical_margin_mb: 256 }
  cpu:   { workers_per_cpu: 32, gomaxprocs_fraction: 1.0 }
  # Floors are minimum-VIABLE (the app still runs); the disk floor is workload-derived
  # (~1 day of history for the current fleet + minimal reserve), not a flat GiB.
  floors:     { workers: 1, gomemlimit_mb: 64, burst: 1 }
  # Below these the governor refuses to over-commit the host and fails loud/safe (§7).
  min_viable: { available_ram_mb: 96, free_disk_mb: 256 }
```

When `enabled: true`, the existing static `ping.workers`,
`rollup.app_data_budget_gb`, etc. become **ceilings**; the governor only tunes
*within* them. `enabled: false` → today's behaviour, byte-for-byte.

---

## 9. Privileges — stays unprivileged on Windows

Nothing in the runtime governor requires Windows admin/elevation. Every sensing
call reads global or own-process info; every adjustment is in-process Go or a
Postgres operation the app's DB user already performs.

| Action | Mechanism | Needs admin? |
|---|---|---|
| Total/available RAM | `GlobalMemoryStatusEx` | No — basic Win32 call |
| Free/total disk on data path | `GetDiskFreeSpaceExW` | No — only read access to the path |
| Own process RSS | `GetProcessMemoryInfo(GetCurrentProcess())` | No — querying self |
| CPU count | `runtime.NumCPU()` | No |
| `GOMEMLIMIT`, `GOMAXPROCS`, worker/pool sizing | in-process runtime | No |
| Shorten retention / drop partitions / write-pause | Postgres `DROP TABLE` + in-process gate | No Windows privilege (existing DB grants) |

**Implementation rule:** sense memory via the direct Win32 APIs above, **not WMI
or Performance Counters** — `\Memory\Available Bytes` can require *Performance
Monitor Users* membership or admin on locked-down boxes; `GlobalMemoryStatusEx`
never does.

Privilege-sensitive items, all pre-existing or out-of-scope:

1. **Raw ICMP** needs admin (SOCK_RAW) — which is exactly why the probe engine
   already shells out to `ping.exe`. This plan changes nothing there.
2. **Installing the Windows service** (`install_services.ps1`, SCM) needs admin —
   install-time, already true; the running service can use a normal account.
3. **Prometheus retention / Postgres memory** are container/compose settings
   (Docker-management rights, not necessarily Windows admin), applied at boot. The
   live governor never touches them.

Deliberately designed around two edge cases:

- **Measuring *other* processes'/containers' memory** can need
  `PROCESS_QUERY_INFORMATION` on cross-user/system processes → possible elevation.
  Avoided by budgeting the **own** process (self RSS) and capping containers at boot.
- **Dev under Docker Desktop:** the DB volume lives in the Docker VM, so host
  free-disk is not visible from the backend (a visibility limit, not a privilege
  one). Production is a local single box and measures normally.

Optional: an OS-*enforced* hard memory cap via a Windows **Job Object**
(`CreateJobObject` + `SetInformationJobObject`, own process) is also doable without
admin in the normal case (caveat: nested-job/sandbox runtimes that disallow
breakaway). The plan uses `GOMEMLIMIT` instead, so this is not required.

---

## 10. Observability

Gauges (reuse the `storagewatch`/retention metric style):
`pinger_host_{total,free}_disk_bytes`, `pinger_host_{total,available}_ram_bytes`,
`pinger_host_cpu_count`, plus the derived
`pinger_resource_app_data_budget_bytes`, `pinger_resource_ram_budget_bytes`,
`pinger_resource_gomemlimit_bytes`, `pinger_resource_effective_workers`,
`pinger_resource_headroom_ratio{resource}`, and
`pinger_resource_shedding{resource}` (0/1). A small Grafana row: host free vs app
budget vs app usage, per resource.

---

## 11. Testing

- **Pure budget functions** (`computeDiskBudget`, `computeRamBudget`,
  `computeWorkers`) — table-driven with a mock `HostSensor`, exactly like
  `ComputeAdaptiveIntervals` and `decideHistoryWritePause`. Assert: floors/ceilings
  respected, static config caps honoured, `+U` anti-ratchet stability, monotonicity.
- **Hysteresis:** small sensor wiggle → no change; crossing a band → change;
  rate-limit honoured.
- **Integration:** a mock sensor reporting shrinking free disk lowers
  `app_data_budget` and eventually trips the (already-tested) write-pause; shrinking
  RAM lowers `GOMEMLIMIT`/W and trips shedding.

---

## 12. Phased rollout

- **Phase 0 — Advisory:** sense + compute + publish metrics + log "would set W=…,
  GOMEMLIMIT=…, budget=…", change nothing. Validate against the real box first.
- **Phase 1 — Boot-derived:** at startup, derive `workers`, `GOMEMLIMIT`,
  `GOMAXPROCS`, `app_data_budget`, `MaxConns` from the machine; static config =
  caps. No live worker resize (fixed for the run).
- **Phase 2 — Runtime-adaptive:** continuous governor adjusts `GOMEMLIMIT` +
  `app_data_budget` live, adds the **dynamic worker semaphore** + **RAM shed valve**
  with hysteresis.
- **Phase 3 — External + self-calibration:** install-time derivation of Prometheus
  retention & Postgres/container memory limits; replace the fuzzy `per_worker_mb`
  estimate with **measured** process RSS (like the adaptive plan's measured `C_*`).

---

## 13. Risks & open questions

- **DB-disk visibility** under Docker (dev) vs single-box (prod) — needs
  `data_path` + the documented dev caveat.
- **`per_worker_mb` is an estimate** (ping.exe child RSS varies) — start
  conservative, self-calibrate in P3.
- **Live worker resize** needs the scheduler's fixed `workerPool` channel replaced
  by a resizable semaphore (small refactor) — hence P1 boots it statically.
- **Container limits are outside the Go process:** on the all-in-one box,
  Postgres/Prometheus can still over-commit unless their limits are also derived at
  install — part of P3, or set the RAM `share_of_total` low enough to leave them room.
- **One source of truth for W:** the governor must own `workers`, and the
  adaptive-interval code must *consume* it (not re-derive) — wire `AdaptiveStatus`'s
  W from the governor.

---

## 14. Appendix — grounding in the current code

- Probe path (Windows): `internal/ping/icmpprobe_windows.go` shells out to
  `ping.exe` — already avoids the admin requirement of raw ICMP sockets and sets
  the per-worker RAM cost (a child process).
- Concurrency cap: `internal/sched/sched.go` `Run` dispatches due targets to a
  `workers`-slot pool (`workerPool chan struct{}`, sized in `NewScheduler`); live
  resize needs a resizable semaphore.
- Disk enforcement already exists: `internal/rollup/retention.go`
  (`computeRetentionStatus` dynamic reserve, hard floor, `decideHistoryWritePause`)
  + the scheduler `SetHistoryWriteGate`. The governor only needs to feed it a
  dynamic `app_data_budget`.
- Storage sensing: `internal/db/storage_stats.go` `GetStorageStats`
  (`DatabaseBytes`, `PingHistoryBytes`, `LargestPartitionBytes`); `storagewatch`
  publishes them — extend into the host sensor loop.
- Knob derivation precedent: `config.go applyDefaults` already derives
  `DB.MaxConns = clamp(Ping.Workers/4, 32, 128)` — extend so `Workers` itself is
  machine-derived.
- RAM/CPU levers are stdlib: `runtime/debug.SetMemoryLimit` (GOMEMLIMIT),
  `runtime.GOMAXPROCS`, `runtime.NumCPU` — no privileges, no new dependency.
