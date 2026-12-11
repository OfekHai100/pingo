# Network Graphs, Statistics, Prometheus, and Grafana Rework Plan

Date reviewed: 2026-06-10

Code references use the current workspace line numbers as of the review date.

## Executive Assessment

The application collects enough raw data to build strong network analytics, but
the current experience is split:

- The app shows current state, status-change tables, and a detailed textual
  Network Summary.
- Prometheus stores short-retention target metrics and backend health metrics.
- Device Details embeds six independent Grafana panels for a fixed one-hour
  window.

This does not yet answer the technician's main questions:

- What is unhealthy now?
- When did it start?
- Is it one device or a shared upstream problem?
- Is it recovering?
- Is latency or loss degrading before a failure?
- How abnormal is this compared with the device's baseline?
- Can the data be trusted, or was monitoring itself unavailable?

The main product graphs should become native, permission-aware app features
backed by PostgreSQL. Prometheus and Grafana should remain the operational
observability stack and an advanced diagnostic tool.

## Current Architecture

### Collection

- The scheduler records status, latency, packet loss, jitter, and timestamp in
  partitioned `ping_history` through
  [`backend/internal/sched/sched.go:482`](../backend/internal/sched/sched.go#L482)
  and the batch writer at
  [`backend/internal/db/ping_history.go:19`](../backend/internal/db/ping_history.go#L19).
- Probe cadence is adaptive by status.
- Status transitions are written to `logs`.
- A traceroute-derived `one_before` hop is attached asynchronously to degraded
  transitions.

### Application statistics

- Device Details refreshes the snapshot at
  [`frontend/src/views/DeviceDetails.vue:326`](../frontend/src/views/DeviceDetails.vue#L326)
  and schedules it every 15 seconds at
  [`frontend/src/views/DeviceDetails.vue:750`](../frontend/src/views/DeviceDetails.vue#L750).
- Status History uses the paginated database query beginning at
  [`backend/internal/db/status_history.go:69`](../backend/internal/db/status_history.go#L69).
- Network Summary groups transitions by dashboard, panel, and device and
  generates a detailed Excel export from the visibility-aware query at
  [`backend/internal/db/network_summary.go:81`](../backend/internal/db/network_summary.go#L81)
  and export handler at
  [`backend/internal/api/network_summary_export.go:19`](../backend/internal/api/network_summary_export.go#L19).
- Daily rollups can be read by
  [`backend/internal/db/rollup.go:31`](../backend/internal/db/rollup.go#L31)
  but are not exposed through a user-facing API.
- `/api/metrics/top-unstable` is not used by the frontend and returns recent
  global alert rows through
  [`backend/internal/api/alert_handlers.go:106`](../backend/internal/api/alert_handlers.go#L106)
  and
  [`backend/internal/db/logs.go:41`](../backend/internal/db/logs.go#L41),
  rather than an instability ranking.

### Prometheus

Per-target series:

- RTT summary
- Current packet loss
- Current jitter
- Current status
- Current quality
- Last-check timestamp

These collectors are defined in
[`backend/internal/metrics/metrics.go:6`](../backend/internal/metrics/metrics.go#L6)
through
[`backend/internal/metrics/metrics.go:26`](../backend/internal/metrics/metrics.go#L26).

Backend series:

- Rollup outcomes and failures
- WebSocket dropped messages
- Scheduler sweep duration
- Probe interval
- Overdue targets
- Transition broadcast latency

Representative backend-health collectors are defined at
[`backend/internal/metrics/metrics.go:63`](../backend/internal/metrics/metrics.go#L63)
through
[`backend/internal/metrics/metrics.go:80`](../backend/internal/metrics/metrics.go#L80).

### Grafana

One provisioned dashboard contains six panels for RTT, loss, jitter, numeric
status, last-check age, and current availability. The panel definitions begin
at
[`deploy/grafana-provisioning/dashboards/device-metrics.json:13`](../deploy/grafana-provisioning/dashboards/device-metrics.json#L13).

Device Details constructs the Grafana origin at
[`frontend/src/views/DeviceDetails.vue:371`](../frontend/src/views/DeviceDetails.vue#L371)
and embeds panel URLs with an IP variable and fixed range at
[`frontend/src/views/DeviceDetails.vue:544`](../frontend/src/views/DeviceDetails.vue#L544).

## Findings

### P0: Current rollups do not measure elapsed state time correctly

The same adaptive-probe issue described in the reports plan affects every
future availability graph and statistic.

The current rollup:

- Calculates uptime from the percentage of samples marked `UP`.
- Multiplies every sample by one configured base interval.
- Calculates coverage from an expected fixed sample count.

Code evidence:

- The fixed-interval aggregation begins at
  [`backend/internal/db/rollup.go:55`](../backend/internal/db/rollup.go#L55).
- One expected interval is selected at
  [`backend/internal/rollup/rollup.go:140`](../backend/internal/rollup/rollup.go#L140),
  while the scheduler varies cadence by state at
  [`backend/internal/sched/sched.go:260`](../backend/internal/sched/sched.go#L260).

Because probe intervals vary by state, these values are biased. No new chart
should use the current rollups as authoritative availability data.

### P0: Monitoring gaps are not a first-class state

The product has `last_checked_at`, but historical analytics do not explicitly
represent collector downtime, database-write gaps, scheduler overload, or
missing partitions.

Code evidence:

- Raw history only permits `UP`, `DOWN`, and `FLICKERING` at
  [`backend/internal/db/migrations/001_initial_schema.sql:46`](../backend/internal/db/migrations/001_initial_schema.sql#L46)
  through
  [`backend/internal/db/migrations/001_initial_schema.sql:53`](../backend/internal/db/migrations/001_initial_schema.sql#L53).
- The current daily rollup stores only up, down, and flicker minutes at
  [`backend/internal/db/migrations/001_initial_schema.sql:58`](../backend/internal/db/migrations/001_initial_schema.sql#L58)
  through
  [`backend/internal/db/migrations/001_initial_schema.sql:66`](../backend/internal/db/migrations/001_initial_schema.sql#L66).

Without a `NO_DATA` state:

- A graph can visually bridge a monitoring outage.
- Availability can look better than the evidence supports.
- A technician cannot distinguish device failure from monitoring failure.

### P0: Existing device diagnostic reads are not visibility-scoped

The authenticated handlers for:

- `GET /api/devices/:id`
- `GET /api/targets/:id/snapshot`
- `GET /api/targets/:id/route`

load the requested record without checking whether the caller owns or has a
share to a dashboard containing that device or target. The Grafana deployment
also uses anonymous viewer access and exposes globally labeled target series.

Code evidence:

- The device handler loads the record directly at
  [`backend/internal/api/device_handlers.go:175`](../backend/internal/api/device_handlers.go#L175).
- The snapshot and route routes are registered for every authenticated user at
  [`backend/internal/api/api.go:77`](../backend/internal/api/api.go#L77).
- A reusable ownership lookup exists at
  [`backend/internal/db/devices.go:247`](../backend/internal/db/devices.go#L247),
  while dashboard share resolution exists at
  [`backend/internal/db/shares.go:93`](../backend/internal/db/shares.go#L93);
  neither is applied consistently to these diagnostic reads.
- Docker enables embedding and exposes Grafana on port 3001 at
  [`deploy/docker-compose.dev.yml:28`](../deploy/docker-compose.dev.yml#L28)
  through
  [`deploy/docker-compose.dev.yml:35`](../deploy/docker-compose.dev.yml#L35).

Before adding richer analytics, create one reusable device/target visibility
check and apply it to current detail, snapshot, route, export, and analytics
endpoints. A panel share must not reveal another panel that references the same
global target.

### P1: The native app has no metric time-series graph

There is no charting dependency in the frontend. The app depends on Grafana
iframes for historical latency, loss, jitter, and status.

Code evidence:

- The current dependency list at
  [`frontend/package.json:11`](../frontend/package.json#L11) through
  [`frontend/package.json:17`](../frontend/package.json#L17) contains no chart
  library.
- Device Details creates six independent panel URLs around
  [`frontend/src/views/DeviceDetails.vue:538`](../frontend/src/views/DeviceDetails.vue#L538).

Consequences:

- No unified cursor across metrics.
- No status bands or incident annotations over the metric graph.
- No threshold lines or explanation of why quality changed.
- No baseline comparison.
- No app-level permission filtering.
- No reliable print/export behavior.
- Six iframe loads per device detail page.

### P1: The Grafana integration is deployment-specific and brittle

- The frontend hard-codes Grafana as the current hostname on port `3001` at
  [`frontend/src/views/DeviceDetails.vue:371`](../frontend/src/views/DeviceDetails.vue#L371).
- Kubernetes exposes NodePort `30030`, so the generated URL is wrong there.
- Reverse proxies, TLS, subpaths, and ingress deployments are not supported.
- Each iframe uses a fixed `now-1h` range at
  [`frontend/src/views/DeviceDetails.vue:544`](../frontend/src/views/DeviceDetails.vue#L544).
- The dashboard has no automatic refresh configured at
  [`deploy/grafana-provisioning/dashboards/device-metrics.json:88`](../deploy/grafana-provisioning/dashboards/device-metrics.json#L88).
- The UI provides no useful degraded state when Grafana is unavailable.

Use a configured `VITE_GRAFANA_BASE_URL` only for an advanced Grafana link.
The primary charts should not depend on Grafana reachability.

### P1: Grafana visual semantics are weak for technicians

- Status is drawn as a numeric line with `0/1/2`.
- Quality exists as a Prometheus metric but has no panel.
- There are no state-timeline panels, threshold annotations, event markers, or
  combined latency/loss/jitter context.
- Queries filter by IP rather than stable target ID. Reusing an IP after target
  deletion can join unrelated historical series visually.
- The dashboard uses English technical labels while the application is mainly
  Hebrew.

Code evidence:

- The status panel title and raw numeric series are defined at
  [`deploy/grafana-provisioning/dashboards/device-metrics.json:48`](../deploy/grafana-provisioning/dashboards/device-metrics.json#L48)
  and
  [`deploy/grafana-provisioning/dashboards/device-metrics.json:53`](../deploy/grafana-provisioning/dashboards/device-metrics.json#L53).
- Queries use the mutable `ip` label, for example at
  [`deploy/grafana-provisioning/dashboards/device-metrics.json:18`](../deploy/grafana-provisioning/dashboards/device-metrics.json#L18).

### P1: Useful network health statistics are missing

The product does not expose:

- Time-weighted availability and no-data percentage.
- Current incident age.
- MTTR, longest outage, and incident frequency.
- Flapping index or transitions per hour.
- P50/P95/max latency, jitter, and loss.
- Time above configured thresholds.
- Change versus previous period or baseline.
- Health by dashboard, panel, device type, or criticality.
- Top degraded devices based on a real score.
- Simultaneous-failure clusters and likely upstream causes.

Network Summary already contains useful hierarchy and some cascade-oriented
analysis, but it is event-centric and not connected to metric trends.

The reusable hierarchy and visibility columns are selected at
[`backend/internal/db/network_summary.go:108`](../backend/internal/db/network_summary.go#L108)
through
[`backend/internal/db/network_summary.go:136`](../backend/internal/db/network_summary.go#L136).

### P1: Product analytics and service observability are mixed

Per-target Prometheus metrics are being used as the user graph store, while
Prometheus retention is only 15 days and PostgreSQL retains ping history for
approximately 90 days.

The 15-day Prometheus retention is configured at
[`deploy/docker-compose.dev.yml:20`](../deploy/docker-compose.dev.yml#L20) and
[`k8s/prometheus.yaml:41`](../k8s/prometheus.yaml#L41).

Prometheus is better suited to:

- Is the monitoring service healthy?
- Is the scheduler keeping up?
- Are probes or writes failing?
- Is a fleet-level threshold breached?

PostgreSQL is better suited to permission-aware device history, reports, and
long-term analytics.

### P1: Backend operational coverage is incomplete

Existing scheduler and rollup metrics are useful, but there are no metrics for:

- Probe attempts and outcomes by reason/protocol.
- Timeout, permission, DNS, and network errors.
- Active targets and workers in use.
- Ping-history batch write failures and dropped samples.
- Diagnostic queue depth and dropped traceroutes.
- Database pool saturation and query duration.
- HTTP request rate, latency, and errors.
- WebSocket clients and reconnect/subscription outcomes.
- Report job duration and failures.

There is also no provisioned backend-health Grafana dashboard.

The current collector registry ends with the limited set registered around
[`backend/internal/metrics/metrics.go:131`](../backend/internal/metrics/metrics.go#L131),
and the scheduler's history write error is only logged after
[`backend/internal/sched/sched.go:520`](../backend/internal/sched/sched.go#L520).

### P1: Prometheus alerting and recording rules are effectively absent

- Normal Docker and Kubernetes Prometheus configs do not load rule files.
- The air-gap build writes a recording-rule file but does not add `rule_files`
  to its Prometheus configuration.
- Its RTT rule references `pinger_rtt_ms` directly, while the Summary exposes
  `_sum` and `_count` series unless quantiles are configured.
- There is no Alertmanager integration.

Code evidence:

- Docker scrape configuration starts at
  [`deploy/prometheus.yml:5`](../deploy/prometheus.yml#L5) with no `rule_files`.
- Kubernetes embeds the same rule-free configuration at
  [`k8s/configmap.yaml:57`](../k8s/configmap.yaml#L57).
- The air-gap script writes the invalid RTT expression at
  [`scripts/build.ps1:90`](../scripts/build.ps1#L90) and
  [`scripts/build.ps1:91`](../scripts/build.ps1#L91).
- The application defines RTT as a client Summary at
  [`backend/internal/metrics/metrics.go:6`](../backend/internal/metrics/metrics.go#L6).

### P2: Deployment artifacts can drift or disappear

- Dashboard JSON is duplicated between Docker provisioning and the Kubernetes
  ConfigMap, including the duplicate dashboard refresh block at
  [`k8s/configmap.yaml:181`](../k8s/configmap.yaml#L181).
- Prometheus and Grafana images use `latest` at
  [`deploy/docker-compose.dev.yml:17`](../deploy/docker-compose.dev.yml#L17),
  [`deploy/docker-compose.dev.yml:27`](../deploy/docker-compose.dev.yml#L27),
  [`k8s/prometheus.yaml:38`](../k8s/prometheus.yaml#L38), and
  [`k8s/grafana.yaml:24`](../k8s/grafana.yaml#L24).
- Docker Grafana has no data volume in its volume block at
  [`deploy/docker-compose.dev.yml:35`](../deploy/docker-compose.dev.yml#L35).
- Kubernetes Grafana also has no persistent data volume in its pod volume block
  at [`k8s/grafana.yaml:76`](../k8s/grafana.yaml#L76).
- The configured `rollup.prom_url` is declared at
  [`backend/internal/config/config.go:111`](../backend/internal/config/config.go#L111)
  and populated at
  [`backend/internal/config/config.go:269`](../backend/internal/config/config.go#L269),
  but has no consumer.

## Target Technician Experience

### 1. Network Health Overview

Add a first-class `/network-health` page with:

- Current health verdict in plain language.
- Counts for down, flickering, degraded, stale/no-data, and critical impact.
- Active incidents with start time, age, scope, and recovery trend.
- Availability and quality trend for selectable periods.
- Dashboard/panel heatmap.
- Top unstable, highest-loss, highest-latency, and fastest-degrading devices.
- Simultaneous-change clusters with a likely shared dashboard, panel, subnet,
  or `one_before` hop.
- Comparison with the previous equivalent period.

Every card must drill into the exact devices and time range behind the number.

### 2. Device Insights

Replace six Grafana iframes with one synchronized native analysis surface:

- Status and quality bands.
- RTT line with P50/P95 and configured thresholds.
- Packet-loss and jitter series.
- `NO_DATA` gaps.
- Incident and recovery annotations.
- Configuration-change annotations.
- Optional route/`one_before` annotations.
- Time presets: 1h, 6h, 24h, 7d, 30d, custom.
- Baseline comparison such as same hour over the prior seven days.

Below the graph, show:

- Current incident age or time since recovery.
- Availability and no-data percentage.
- Incident count, longest outage, and MTTR.
- P95 latency, peak loss, and peak jitter.
- A plain-language explanation, for example:
  "Quality became degraded because jitter exceeded 100 ms for three
  evaluations; packet loss remained below the loss threshold."

Apache ECharts is a practical fit for synchronized axes, mark areas, threshold
lines, state bands, heatmaps, and RTL tooltips. Lazy-load it on analytics pages
to contain bundle cost.

### 3. Incident and Correlation View

Create an incident timeline that groups related transitions within a bounded
time window.

Correlation signals:

- Shared `one_before` hop.
- Shared subnet.
- Same panel or dashboard.
- Similar start and recovery times.
- Parent/child route relationship.
- A configuration change immediately before degradation.

The UI should label the result as a likely cause, not a certainty, and expose
the evidence used.

## Data Model and Analytics

### Time-weighted aggregation

For each sample:

1. Use the next sample timestamp as the end of the state interval.
2. Cap the interval using a state-aware expected maximum.
3. Put any remaining gap into `NO_DATA`.
4. Split intervals at hour/day boundaries.

Add hourly and daily aggregates containing:

- Up, flickering, down, degraded, bad, and no-data duration.
- Observed and expected duration.
- Sample count and coverage percentage.
- Average, P50, P95, and max latency.
- Average and max packet loss and jitter.
- Incident count and longest incident.

Keep raw data for detailed recent views and use hourly/day aggregates for long
ranges.

### Explainability

Persist or derive the reason for quality/status decisions:

- Loss threshold exceeded.
- Jitter threshold exceeded.
- Latency drift exceeded.
- Consecutive failures.
- No successful probe timeout.
- Recovery streak in progress.

Store threshold versions or effective thresholds with the sample/transition so
old events remain explainable after configuration changes.

### Historical dimensions

Preserve device, panel, dashboard, criticality, and ownership context over time.
Otherwise renames, moves, sharing changes, and deletions rewrite the meaning of
historical graphs and reports.

## Product Analytics API

Proposed endpoints:

- `GET /api/analytics/overview`
- `GET /api/analytics/timeseries`
- `GET /api/analytics/device/:id/summary`
- `GET /api/analytics/incidents`
- `GET /api/analytics/incidents/:id`
- `GET /api/analytics/top`
- `GET /api/analytics/correlations`

Common parameters:

- `from`, `to`, `timezone`, and `resolution`
- dashboard, panel, device, type, and critical filters
- include/exclude muted devices
- comparison period

Responses should include units, coverage, thresholds, and a server-selected
resolution. All endpoints must use the same ownership/share rules as dashboard
REST access.

Replace or remove `/api/metrics/top-unstable`; its current implementation
returns recent global alerts and does not calculate instability.

## Prometheus Rework

### Keep Prometheus focused on service and fleet health

Add:

- `pinger_probes_total{outcome,protocol}`
- `pinger_probe_errors_total{reason}`
- `pinger_active_targets`
- `pinger_probe_workers_in_use`
- `pinger_history_samples_written_total`
- `pinger_history_write_failures_total`
- `pinger_diag_queue_depth`
- `pinger_diag_jobs_dropped_total`
- `pinger_websocket_clients`
- `pinger_websocket_subscriptions_total{outcome}`
- HTTP request duration/count metrics
- DB pool and operation metrics
- Report job metrics

Keep current per-target state gauges if needed for immediate fleet views, but
do not add dashboard, panel, device-name, or user labels. Those dimensions
change and create high cardinality.

Add a latest RTT gauge if current RTT is needed. For aggregate probe latency,
use a histogram. A client Summary is not suitable for aggregation across
instances and is awkward for long-range target graphs.

### Recording and alert rules

Load version-controlled rules in every deployment:

- Backend scrape missing.
- Scheduler overdue targets above threshold.
- Sweep duration approaching the probe interval.
- Stale last check across many targets.
- Ping-history write failure.
- WebSocket dropped-message growth.
- Rollup failure or stale successful run.
- High probe error rate.
- Database pool saturation.

Add Alertmanager only after routing, severity, and ownership are defined.

## Grafana Rework

Provision two dashboards from one source:

1. `Pingo Service Health`
   - Backend, database, scheduler, writer, WebSocket, rollup, and report jobs.
2. `Network Fleet Diagnostics`
   - Fleet status counts, stale targets, probe errors, and selected target
     diagnostics for administrators.

Use state-timeline visualization for status and quality, value mappings,
threshold colors, annotations, and a configured refresh interval.

Operational changes:

- Configure Grafana base URL instead of hard-coding port `3001`.
- Link by stable target ID.
- Pin Prometheus and Grafana image versions.
- Add persistent Grafana storage where UI state is expected.
- Generate Docker and Kubernetes dashboard artifacts from one JSON source.
- Align or explicitly document Prometheus and PostgreSQL retention.
- Remove the unused `prom_url` config or implement its intended purpose.

## Implementation Guide

### 1. Close diagnostic authorization gaps first

Files to add or change:

- Add `backend/internal/db/visibility.go`.
- Add `backend/internal/api/visibility.go`.
- Apply the helper throughout `backend/internal/api/device_handlers.go`.
- Add `backend/internal/db/visibility_test.go` and handler authorization tests.

Implementation sequence:

1. Implement `ResolveVisibleDevice(ctx, userID, isAdmin, deviceID)` with the
   same owner, dashboard-share, and panel-share predicates used at
   [`backend/internal/db/network_summary.go:87`](../backend/internal/db/network_summary.go#L87).
2. Implement `ResolveVisibleTargetContexts(...)` for target-level endpoints.
   Require at least one visible device context and return only those contexts.
   A panel share must not reveal another panel merely because both devices use
   the same target.
3. Add one API helper that extracts the authenticated principal, calls the
   resolver, and maps denied visibility to `404` to avoid identifier probing.
4. Apply it before the direct device read at
   [`backend/internal/api/device_handlers.go:175`](../backend/internal/api/device_handlers.go#L175),
   and before snapshot, route, export, and every new analytics query.
5. Test owner, admin, dashboard share, panel share, public share, revoked share,
   same-target/different-panel, and unknown device/target cases.

Do not expose richer graphs until these tests pass. Native analytics will make
the existing information leak broader if the access model is not centralized.

### 2. Build correct hourly and daily analytics

Files to add or change:

- Add `backend/internal/analytics/time_weighted.go`.
- Add `backend/internal/analytics/incidents.go`.
- Add `backend/internal/db/analytics_rollups.go`.
- Replace or version the current rollup path beginning at
  [`backend/internal/db/rollup.go:55`](../backend/internal/db/rollup.go#L55).

Use the same time-weighted interval algorithm specified in
`reports-rework-plan.md`:

1. Use each next sample timestamp as the candidate interval end.
2. Cap observed duration with a state-aware maximum expected gap.
3. Attribute excess time to `NO_DATA`.
4. Split intervals at hour/day boundaries.
5. Aggregate status, quality, latency, loss, jitter, coverage, and incidents.

Add next-numbered migrations for:

- `target_hourly_rollup`
- Versioned extensions or replacement for `target_daily_rollup`
- `incidents`
- Optional `device_dimension_history` for historical names and placement

Every aggregate row should contain `aggregation_version`, `observed_seconds`,
`no_data_seconds`, first/last sample timestamps, sample count, and threshold
version. Keep raw `ping_history` for recent detail and choose hourly/daily data
server-side according to requested range and point budget.

### 3. Create a permission-aware analytics service

Suggested backend structure:

- `backend/internal/domain/analytics.go`
- `backend/internal/db/analytics.go`
- `backend/internal/analytics/service.go`
- `backend/internal/api/analytics_handlers.go`
- `backend/internal/api/analytics_handlers_test.go`

Implementation sequence:

1. Define a common range request with `from`, `to`, `timezone`, filters,
   comparison range, and a maximum point count.
2. Resolve visible device contexts before querying metrics.
3. Select raw, hourly, or daily resolution based on range and point budget.
4. Return aligned series for status, quality, RTT, loss, jitter, coverage, and
   incidents. Include units, thresholds, resolution, and gap semantics in the
   response.
5. Return both target ID and visible device context. Never make IP the primary
   historical identifier.
6. Calculate top lists from explicit scores. For example, define instability
   from transition rate, down duration, flicker duration, degradation duration,
   and low coverage with documented weights.
7. Replace the route at
   [`backend/internal/api/api.go:99`](../backend/internal/api/api.go#L99) only
   after the new `/analytics/top` result is implemented and tested.

For large queries, enforce maximum range and point count, use statement
timeouts, and return the selected resolution so the UI can explain the level of
detail.

### 4. Implement native Device Insights

Files to add or change:

- Add Apache ECharts to the dependency list at
  [`frontend/package.json:11`](../frontend/package.json#L11).
- Add `frontend/src/services/analytics.js`.
- Add `frontend/src/components/analytics/DeviceMetricChart.vue`.
- Add `frontend/src/components/analytics/IncidentTimeline.vue`.
- Add `frontend/src/components/analytics/MetricSummaryCards.vue`.
- Refactor `frontend/src/views/DeviceDetails.vue`.

Implementation sequence:

1. Lazy-load ECharts only on analytics routes.
2. Fetch one aligned analytics response instead of loading six iframes.
3. Render one synchronized time axis with status/quality mark areas, RTT, loss,
   jitter, thresholds, incidents, and explicit transparent `NO_DATA` gaps.
4. Add range presets and a custom range; cancel stale requests when the range
   changes.
5. Show summary cards and a plain-language explanation generated from the same
   threshold and incident data.
6. Preserve the current 15-second snapshot refresh at
   [`frontend/src/views/DeviceDetails.vue:750`](../frontend/src/views/DeviceDetails.vue#L750)
   for current values, but do not refetch the full historical range every 15
   seconds. Append a small incremental window or refresh only on demand.
7. Replace the iframe grid with one optional "Open advanced Grafana" action.

Frontend tests should cover RTL labels/tooltips, range changes, empty data,
partial coverage, API failure, permission denial, and graph rendering with
discontinuous series.

### 5. Add Network Health and correlation views

Files to add:

- `frontend/src/views/NetworkHealth.vue`
- `frontend/src/components/analytics/HealthHeatmap.vue`
- `frontend/src/components/analytics/ActiveIncidents.vue`
- `frontend/src/components/analytics/TopDevices.vue`
- `backend/internal/analytics/correlation.go`

Register the page next to the existing routes in
[`frontend/src/router/index.js:63`](../frontend/src/router/index.js#L63) and add
an authenticated navigation entry.

Implementation sequence:

1. Start with current verdict, counts, active incidents, heatmap, and real top
   lists. Every aggregate must return the exact filter needed for drill-down.
2. Reuse the hierarchy selected by
   [`backend/internal/db/network_summary.go:118`](../backend/internal/db/network_summary.go#L118)
   through
   [`backend/internal/db/network_summary.go:128`](../backend/internal/db/network_summary.go#L128).
3. Materialize incidents from state intervals so age, duration, recovery, and
   MTTR have one shared definition.
4. Correlate incidents in bounded windows using shared `one_before`, subnet,
   panel, dashboard, and overlapping start/recovery time.
5. Return evidence and a confidence score. Label results as likely shared cause,
   never as a confirmed root cause without technician confirmation.

### 6. Expand backend service metrics

Files to change:

- `backend/internal/metrics/metrics.go`
- `backend/internal/sched/sched.go`
- API middleware registration
- Database initialization and report worker instrumentation

Implementation sequence:

1. Add counters for probe attempts/outcomes and errors with bounded labels such
   as protocol, outcome, and reason.
2. Instrument the batch write at
   [`backend/internal/sched/sched.go:520`](../backend/internal/sched/sched.go#L520)
   with samples written, failures, and duration.
3. Add gauges for active targets, workers in use, diagnostic queue depth,
   WebSocket clients, and DB pool usage.
4. Add HTTP request count and duration by normalized route, method, and status
   class. Never label by raw URL, IP, username, dashboard, or device name.
5. Add report job counters and duration after the report worker exists.
6. Replace RTT Summary usage for fleet aggregation with a histogram and/or a
   current RTT gauge. Preserve metric compatibility for one release or provide
   explicit migration notes for dashboard queries.
7. Add registry tests that gather every collector and reject duplicate
   registration or unbounded labels.

### 7. Make Prometheus rules real and testable

Add:

- `deploy/prometheus-rules/pingo-recording.yml`
- `deploy/prometheus-rules/pingo-alerts.yml`
- Kubernetes ConfigMap entries generated from those same files

Implementation sequence:

1. Add `rule_files` to
   [`deploy/prometheus.yml:1`](../deploy/prometheus.yml#L1), the Kubernetes
   Prometheus configuration, and the air-gap configuration generated near
   [`scripts/build.ps1:74`](../scripts/build.ps1#L74).
2. Rewrite the invalid rule at
   [`scripts/build.ps1:91`](../scripts/build.ps1#L91) against actual histogram,
   gauge, or `_sum/_count` series.
3. Add service-down, overdue-target, write-failure, stale-rollup, probe-error,
   dropped-WebSocket, and DB-pool alerts with `for` durations and severity.
4. Run `promtool check rules` and `promtool check config` in CI and during the
   air-gap build.
5. Add Alertmanager only after recipient routing, inhibition, ownership, and
   acknowledgment behavior are specified.

### 8. Consolidate and harden Grafana deployment

Files to add or change:

- Keep dashboard source JSON under `deploy/grafana-provisioning/dashboards`.
- Generate the Kubernetes dashboard ConfigMap instead of maintaining the copy
  around [`k8s/configmap.yaml:181`](../k8s/configmap.yaml#L181).
- Add a `Pingo Service Health` dashboard.
- Rework `Device Metrics` into an administrator-focused fleet diagnostic
  dashboard using stable target IDs and state timelines.

Operational sequence:

1. Pin tested Prometheus and Grafana versions in Docker and Kubernetes.
2. Add a Grafana data volume or PVC when dashboards, users, or preferences may
   be modified at runtime.
3. Configure datasource and dashboard provisioning from version-controlled
   files and make provisioning idempotent.
4. Set a useful refresh interval and add value mappings for status and quality.
5. Disable anonymous access outside explicitly trusted development
   environments. If embedded Grafana remains available, place it behind the
   application's reverse proxy and access policy.
6. Add `VITE_GRAFANA_BASE_URL` only for the advanced link; validate missing or
   unreachable Grafana without breaking Device Insights.
7. Remove `rollup.prom_url` from
   [`backend/internal/config/config.go:111`](../backend/internal/config/config.go#L111)
   unless a defined service actually queries Prometheus.

### 9. Verification and rollout

Required automated checks:

- Analytics unit tests for adaptive cadence, `NO_DATA`, incidents, MTTR,
  flapping, percentiles, baselines, and correlation confidence.
- Database tests for raw/hourly/daily resolution equivalence and visibility.
- API tests for every ownership/share role and same-target cross-panel leakage.
- Frontend tests for synchronized graph behavior, RTL, gaps, drill-down filters,
  and Grafana-unavailable behavior.
- Prometheus config/rule validation and Grafana dashboard JSON validation.
- Load tests for 1h, 24h, 7d, and 30d queries at realistic target counts.

Rollout order:

1. Ship access-control fixes.
2. Compute new aggregates beside old rollups and compare them.
3. Release native Device Insights behind a feature flag.
4. Release Network Health after drill-down and visibility tests pass.
5. Enable rules and service dashboards in a non-production environment.
6. Pin and promote tested deployment versions.
7. Retire the iframe grid and misleading `top-unstable` endpoint.

## Delivery Plan

### Phase 0: Correctness and definitions

- Implement time-weighted states and `NO_DATA`.
- Add coverage and adaptive-interval tests.
- Define availability, incident, flapping, MTTR, and degradation formulas.

### Phase 1: Native device graph

- Add analytics timeseries and device-summary APIs.
- Add ECharts and the synchronized Device Insights view.
- Add thresholds, status bands, gaps, and event annotations.
- Keep one "Open advanced Grafana" link as fallback.

### Phase 2: Network Health Overview

- Add group aggregates, heatmap, real top lists, and trend comparisons.
- Connect current incidents to drill-down graphs.
- Reuse Network Summary hierarchy and export logic.

### Phase 3: Correlation and root-cause assistance

- Materialize incidents.
- Group simultaneous failures.
- Incorporate `one_before`, subnet, panel, and route evidence.
- Add technician notes, acknowledgement, and resolution fields.

### Phase 4: Operational observability

- Add missing backend metrics, service dashboards, loaded rules, and alerts.
- Pin images, persist Grafana, and remove duplicated provisioning sources.

## Acceptance Criteria

- Availability remains correct when probe intervals differ by state.
- Monitoring outages appear as `NO_DATA`, never as implied uptime.
- A device graph works without Grafana and respects user/share permissions.
- Direct device, target snapshot, route, export, and analytics requests enforce
  the same visibility rules.
- Status, quality, RTT, loss, jitter, incidents, and thresholds share one time
  axis.
- A technician can explain every degradation from visible evidence.
- Overview counts drill into the exact affected devices.
- Top unstable is a defined score, not a recent-alert list.
- Grafana URLs work in local, reverse-proxy, TLS, and Kubernetes deployments.
- Service-health dashboards expose scheduler, database, writer, WebSocket,
  rollup, and report failures.
- Prometheus rules are loaded and validated in every deployment target.
