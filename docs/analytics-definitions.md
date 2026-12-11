# Analytics Definitions

Authoritative formulas and semantics for all analytics computed or displayed by
Pingo Pinger. Future implementation prompts must match these definitions exactly.
Where the current code diverges, the divergence is noted in §12.

---

## 1. Test commands

```
# Backend (from backend/)
gofmt -l cmd internal          # formatting check
go test ./...                  # all tests; -mod=vendor implicit when vendor/ exists

# Frontend (from frontend/)
npm test                       # vitest run (all .test.js files)
npm run build                  # vite production build (type-check included)
```

---

## 2. Time periods

### 2.1 Requested period
The calendar interval the caller or scheduler asked about, expressed as
`[period_start, period_end)`.  For a reporting week this is Sunday 00:00 (local)
to the following Sunday 00:00 (local), computed with `AddDate(0, 0, 7)` so DST
transitions do not shift the boundary by an hour.

```
requested_period_seconds = (period_end - period_start).Seconds()
```

For a standard 7-day week: `requested_period_seconds = 604 800` (non-DST) or
`604 796` / `604 804` across a spring-forward / fall-back boundary.

### 2.2 Observed time
The total wall-clock seconds for which the system recorded at least one probe
result for a target inside the requested period.

```
observed_seconds = sample_count × sample_interval_seconds
```

`sample_interval_seconds` is the nominal probe interval stored alongside each
ping_history batch.  Because the scheduler uses jittered intervals (±10 % for UP
and FLICKERING; random in [min, max] for DOWN), `observed_seconds` is an
approximation, not an exact measurement.

### 2.3 NO_DATA
A target/period combination has `NO_DATA` when `sample_count = 0` (no rows in
`ping_history` for that target and time range).  `NO_DATA` is distinct from DOWN:
it means monitoring was absent, not that the device was unreachable.

Rule: **NO_DATA time must never be counted as uptime, downtime, or any other
status duration.**  It contributes 0 to `observed_seconds`.

---

## 3. Availability

```
availability = up_seconds / observed_seconds         (requires observed_seconds > 0)
availability = NO_DATA                               (when observed_seconds = 0)
```

Where:
```
up_seconds       = COUNT(samples WHERE status = 'UP') × sample_interval_seconds
observed_seconds = COUNT(all samples)                × sample_interval_seconds
```

Because both terms share the same `sample_interval_seconds` factor it cancels:

```
availability = up_sample_count / total_sample_count
```

This is the same ratio as `uptime_pct / 100` stored in `DailyRollup.UptimePct`.

**Missing time is not uptime.**  If a device had no samples for 6 hours of a day,
those 6 hours do not appear in the numerator *or* the denominator.

---

## 4. Coverage

Coverage quantifies how much of the requested period was actually observed.

```
coverage = observed_seconds / requested_period_seconds
```

Ranges from 0 (no samples at all) to 1 (full observation).  A coverage of 0 is
equivalent to NO_DATA.

Coverage is computed per-device per-period.  When aggregating across multiple
devices or days, coverage is re-derived from the merged sample counts; it is not
averaged from per-device values.

---

## 5. Status and quality duration

Status durations are approximated from sample counts × the nominal sample interval:

| Field             | Formula                                                   |
|-------------------|-----------------------------------------------------------|
| `up_seconds`      | `COUNT(status='UP') × sample_interval_seconds`           |
| `down_seconds`    | `COUNT(status='DOWN') × sample_interval_seconds`         |
| `flicker_seconds` | `COUNT(status='FLICKERING') × sample_interval_seconds`   |
| `unknown_seconds` | `COUNT(status='UNKNOWN') × sample_interval_seconds`      |

Invariant: `up_seconds + down_seconds + flicker_seconds + unknown_seconds = observed_seconds`

Quality durations use the same structure for GOOD / DEGRADED / BAD.  Quality is
stored per ping_history row after the state machine classifies the window.

Historical samples that predate quality tracking (i.e. rows where quality is
NULL or empty) are treated as having quality GOOD for duration computation and
must never be promoted to BAD or DEGRADED retroactively.

---

## 6. Incident semantics

An **incident** is a maximal contiguous sequence of ping_history rows for one
target where `status IN ('DOWN', 'FLICKERING')`, with no gap larger than
`2 × sample_interval_seconds` (to tolerate a single missed probe without
splitting the incident).

```
incident_start    = timestamp of the first DOWN/FLICKERING sample in the sequence
incident_end      = timestamp of the last  DOWN/FLICKERING sample in the sequence
incident_duration = (incident_end - incident_start) + sample_interval_seconds
```

The `+ sample_interval_seconds` accounts for the fact that the last sample
represents a full interval of degraded state.

An incident that is still ongoing at the end of the requested period has an
open `incident_end` (NULL or the period boundary, depending on context).  Open
incidents are excluded from MTTR and longest-incident calculations.

---

## 7. MTTR (Mean Time to Recover)

MTTR is the average duration of closed incidents within the requested period.
Only incidents fully enclosed in the period (start ≥ period_start,
end < period_end) are included.

```
MTTR = SUM(incident_duration for closed incidents) / COUNT(closed incidents)
MTTR = NO_DATA                                       (when COUNT = 0)
```

MTTR includes both DOWN and FLICKERING time.  An incident that oscillates
between DOWN and FLICKERING without a clean UP window is treated as a single
incident.

---

## 8. Longest incident

```
longest_incident = MAX(incident_duration)   over closed incidents in the period
longest_incident = NO_DATA                  (when COUNT = 0)
```

---

## 9. Flapping rate

Flapping rate measures how often a device transitions between stable and unstable
states within the requested period.

```
flapping_rate = transition_count / observed_hours
```

Where `transition_count` = number of state transitions into FLICKERING or DOWN
(each UP→FLICKERING, UP→DOWN, FLICKERING→DOWN counts once).  Transitions out of
DOWN/FLICKERING back to UP do not count.  `observed_hours = observed_seconds / 3600`.

```
flapping_rate = NO_DATA    (when observed_hours = 0)
```

---

## 10. Instability score

The instability score is a single number [0, 1] summarising overall degradation
for a device over the requested period.

```
instability_score = w_a × (1 - availability)
                  + w_d × (down_seconds   / observed_seconds)
                  + w_f × (flicker_seconds / observed_seconds)
                  + w_r × clamp(flapping_rate / flapping_rate_reference, 0, 1)
```

Default weights (subject to tuning in config):
```
w_a = 0.4   (availability penalty)
w_d = 0.3   (down-time fraction)
w_f = 0.15  (flicker-time fraction)
w_r = 0.15  (relative flapping rate)
```

`flapping_rate_reference` is the rate at which the flapping component saturates
(default: 2.0 transitions/hour).

```
instability_score = NO_DATA    (when observed_seconds = 0 or coverage < MIN_COVERAGE)
```

---

## 11. Percentiles

Latency percentiles (p50, p90, p95, p99) are computed from the distribution of
`AvgLatency` values across the probe cycles that had `SuccessRate > 0` within
the requested period.

Each probe cycle contributes one sample to the distribution.  The sample value
is the trimmed-mean latency across the burst (as computed by `computeWindowStats`
in `internal/sched/state.go`).

```
pN = Nth percentile of {AvgLatency : SuccessRate > 0, timestamp ∈ period}
pN = NO_DATA    (when COUNT({AvgLatency}) = 0)
```

Latency values of 0 ms are excluded (they represent a probe that returned no
valid RTT, not a zero-latency response).

---

## 12. Comparison periods

### 12.1 Previous-equivalent period
For a reporting week `W = [Sun_0, Sun_7)`, the previous-equivalent period is
the immediately preceding week `W-1 = [Sun_{-7}, Sun_0)`.  Both windows are
aligned to calendar Sundays in Asia/Jerusalem time using `AddDate(0, 0, -7)`.

### 12.2 Baseline window
The rolling baseline uses the **N most recent completed weeks** ending before
`W`.  Default N = 4 (one month of history).

```
baseline_weeks = {W-1, W-2, W-3, W-4}    (N=4)
```

A week is **completed** when `isWeekFinalized(weekStart, now, loc)` returns true
(i.e. the following Sunday 00:00 in Jerusalem has passed).

### 12.3 Baseline availability
```
baseline_availability = SUM(up_seconds over all baseline weeks)
                       / SUM(observed_seconds over all baseline weeks)
baseline_availability = INSUFFICIENT_BASELINE    (see §14)
```

---

## 13. Partial periods and historical coverage

A **partial period** is a requested period for which `now` falls inside the
interval (i.e. `isWeekFinalized` returns false).

- Availability and coverage for a partial period are computed over the samples
  that exist so far, using `observed_seconds` as the denominator.
- A partial period is flagged in API responses (`"partial": true`) and must
  never be compared against full-period baselines.
- Partial periods are excluded from MTTR and longest-incident aggregations when
  the ongoing incident has not yet ended.

Historical samples lacking quality evidence (NULL `quality` column) are treated
as GOOD for quality-duration purposes.  They are never back-filled retroactively.

Historical samples lacking threshold evidence (rollup rows written before the
threshold config was introduced) use the current config's thresholds when
re-computing derived metrics; if the config has changed materially the affected
periods must be marked with `coverage_note: "threshold_unknown"`.

---

## 14. INSUFFICIENT_BASELINE

`INSUFFICIENT_BASELINE` is returned instead of a numeric value when the data
quality is too low for a meaningful statistical comparison.  Triggers:

| Condition                                                  | Applies to        |
|------------------------------------------------------------|-------------------|
| `coverage < MIN_COVERAGE_PCT / 100` for any baseline week | Baseline metrics  |
| `total_baseline_sample_count < MIN_BASELINE_SAMPLES`      | All derived stats |
| Fewer than `MIN_BASELINE_WEEKS` completed weeks available  | Baseline metrics  |

Default thresholds:
```
MIN_COVERAGE_PCT      = 50   (at least 50 % of the week must be observed)
MIN_BASELINE_SAMPLES  = 100  (across the entire baseline window)
MIN_BASELINE_WEEKS    = 2    (need at least 2 completed reference weeks)
```

`INSUFFICIENT_BASELINE` is distinct from NO_DATA: NO_DATA means no samples exist
at all; INSUFFICIENT_BASELINE means samples exist but are too sparse for reliable
comparison.

Comparison values (delta vs. prior week, delta vs. baseline) that reference an
`INSUFFICIENT_BASELINE` period must be omitted or explicitly flagged rather than
computed with substitute zeros.

**Never compare against a future or materially incomplete bucket.**  A week that
has not yet been flagged as finalized must not appear in any baseline window.

---

## 15. Timezone alignment

All period boundaries, daily rollup keys, week-start dates, and display values
use the **Asia/Jerusalem** timezone loaded from the system TZ database.

The authoritative timezone is taken from `cfg.Rollup.Location` in the loaded
config; `time.UTC` is the fallback only for unit tests with no config.

Week boundaries use `AddDate(0, 0, 7)` (calendar arithmetic), not fixed-hour
offsets, so DST spring-forward and fall-back transitions do not shift the
boundary.  A Sunday midnight in Jerusalem standard time (UTC+2) and a Sunday
midnight in Jerusalem summer time (UTC+3) are both correct boundaries for their
respective weeks.

---

## 16. Current implementation notes (divergences from §3–§15)

These divergences are intentional legacy behaviours that future prompts will
address.  They must not be changed before the relevant prompt.

### 16.1 Weekly report averages daily percentages rather than recomputing
`rollup/report.go` computes `avgUptime = TotalUptime / DaysWithData`, where
`TotalUptime` is the sum of `DailyRollup.UptimePct` values.  This is the
arithmetic mean of daily availability percentages and diverges from the
authoritative formula when days have different coverage.

The authoritative formula (§3) requires:
```
week_availability = SUM(up_seconds across all days) / SUM(observed_seconds across all days)
```

### 16.2 AggregatePingHistoryRollups uses a fixed sample_interval_seconds
`db/rollup.go:AggregatePingHistoryRollups` uses a caller-supplied
`sampleIntervalSeconds` (default 10) to approximate durations.  Because the
scheduler uses jittered, status-dependent intervals, this over- or under-counts
observed_seconds when the device was not in the UP state.

### 16.3 Incident, flapping, instability, percentile metrics not yet implemented
§6–§11 define metrics that have no current implementation.  They are defined
here so that the implementation in future prompts produces consistent results.

### 16.4 Partial-period flag is informational only
The `partial` field in the report API response (`report_handlers.go`) is set
when `isWeekFinalized` returns false, but the generated report is identical to a
final report.  Future prompts will gate baseline comparisons on this flag.
