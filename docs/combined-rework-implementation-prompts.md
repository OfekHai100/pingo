# Combined Analytics, Observability, and Reports Implementation Prompts

Prepared from:

- `docs/network-observability-rework-plan.md`
- `docs/reports-rework-plan.md`

Repository snapshot reviewed: 2026-06-10. Line numbers below are navigation
anchors for that snapshot; inspect the current file before editing because
earlier prompts will move later lines.

Completeness review: 2026-06-10. These 21 prompts cover the union of the two
source plans and intentionally end with rollout and compatibility removal in
Prompt 21. PDF and Alertmanager remain explicitly gated future work; they do
not justify another prompt until their prerequisites and operating policy are
defined.

## How to Use These Prompts

Run the prompts in order. Each prompt is intentionally scoped so it can be
implemented and reviewed as one change. Do not start a prompt until the prior
prompt's acceptance checks pass.

Apply these rules to every prompt:

1. Read the named files and their surrounding code before changing anything.
2. Preserve unrelated behavior, public response shapes, RTL behavior, polling,
   WebSocket subscriptions, traceroute behavior, and deployment defaults unless
   the prompt explicitly changes them.
3. Use additive migrations and compatibility paths. Do not rename or delete
   existing tables, columns, routes, metrics, or artifacts before Prompt 21.
4. Centralize shared definitions instead of duplicating visibility predicates,
   metric formulas, incident logic, or report calculations.
5. Add focused tests for the change, then run `gofmt`, `go test ./...` from
   `backend`, `npm test` and `npm run build` from `frontend`. Run deployment
   validators when deployment files change. Do not hide pre-existing failures.
6. Keep queries bounded by time range, visible device IDs, statement timeout,
   and point limits. Never introduce labels containing raw URLs, users,
   dashboard names, device names, or other unbounded values.
7. End each implementation with changed files, tests run, compatibility impact,
   migration/backfill notes, and remaining risks.

## Prompt 1: Lock Definitions and the Regression Baseline

Implement a no-production-behavior-change foundation for the combined rework.
Create `docs/analytics-definitions.md` and define the authoritative formulas for
observed time, `NO_DATA`, availability, coverage, status/quality duration,
incident start/end, MTTR, longest incident, flapping rate, percentiles,
comparison periods, rolling baselines, and instability score. Define the
previous-equivalent-period and baseline windows, timezone alignment, minimum
coverage/sample requirements, and the explicit `INSUFFICIENT_BASELINE` result;
never compare against future or materially incomplete buckets. Availability
must be `up_seconds / observed_seconds`; coverage must be
`observed_seconds / requested_period_seconds`; missing time must never count as
uptime. Define how partial periods and historical samples without quality or
threshold evidence are represented.

Use the scheduler cadence at `backend/internal/sched/sched.go:260-277`, state
semantics at `backend/internal/sched/state.go:22-68`, the biased rollup at
`backend/internal/db/rollup.go:55-112`, and the current report aggregation at
`backend/internal/rollup/report.go:30-60` as source context. Record current
backend/frontend test commands and preserve the existing report-date tests in
`backend/internal/api/report_handlers_test.go:12-224` and
`frontend/src/tests/reports.test.js:30-164`.

Add characterization tests only where needed to lock current Device Details
polling, WebSocket, route loading, report date handling, and existing API
response behavior. Acceptance: formulas are unambiguous, legacy behavior is
captured, and no production code path changes.

## Prompt 2: Centralize Visibility and Close Existing Read Leaks

Create one reusable visibility layer before exposing analytics. Add
`backend/internal/db/visibility.go`, `backend/internal/api/visibility.go`, and
focused DB/handler tests. Implement resolvers for a visible device and for all
visible device contexts of a target using the owner/dashboard-share/panel-share
predicate currently duplicated at
`backend/internal/db/network_summary.go:87-100`. Admins may see all contexts;
denied and unknown identifiers must both map to `404`.

Replace the ad hoc check in
`backend/internal/api/device_details_handler.go:20-69` without changing its
response. Apply the resolver before the direct reads in
`backend/internal/api/device_handlers.go:164-186`,
`backend/internal/api/device_handlers.go:601-628`, and
`backend/internal/api/device_handlers.go:631+`. A panel share may see only the
device context in that panel, even when another hidden device references the
same target. Reuse the helper in Network Summary export and require all later
analytics/report handlers to call it.

The current legacy report routes at `backend/internal/api/api.go:101-104` expose
global files. Until owned report jobs exist, make that compatibility surface
admin-only and keep admin behavior working; reflect the restriction in
`frontend/src/views/Reports.vue` without exposing filesystem details.

Test owner, admin, dashboard share, panel share, public share, revoked share,
same-target/different-panel, unknown ID, and denied route/snapshot cases.

## Prompt 3: Build the Pure Time-Weighted Analytics Engine

Add `backend/internal/analytics/time_weighted.go` and
`backend/internal/analytics/time_weighted_test.go`. Keep this package independent
of SQL, Gin, and Excel. Model input samples, derived state intervals, boundary
splitting, and aggregate output. Use the next sample timestamp as the candidate
end, cap observed duration with a deterministic state-aware maximum derived
from the scheduler settings at `backend/internal/config/config.go:38-51` and
`backend/internal/sched/sched.go:260-277`, and classify the remainder as
`NO_DATA`. Never call the scheduler's random jitter function from analytics.

Split intervals at requested range, hour, day, and timezone/DST boundaries.
Handle duplicate/out-of-order timestamps, the first and last sample, empty
periods, long gaps, partial periods, and null metric values. Aggregate status
and quality seconds, observed/no-data seconds, sample count, first/last sample,
average/P50/P95/max latency, average/max loss and jitter, and threshold-breach
count/duration using the effective thresholds carried by each sample. Unknown
historical thresholds must produce unknown breach metrics, not invented
defaults.

Tests must use deterministic timelines covering adaptive UP/FLICKERING/DOWN
cadence, cross-midnight and Israel DST changes, a final sample with no successor,
and an entirely empty range. Acceptance: all formulas match
`docs/analytics-definitions.md`; no database or existing rollup code changes yet.

## Prompt 4: Add Versioned Analytics Storage Without Replacing Legacy Rollups

Add the next available migrations after the current
`backend/internal/db/migrations/016_users_username_not_blank.sql`; do not
renumber existing migrations. Use separate migrations for analytics rollups and
incidents/dimensions so failures are diagnosable.

Add nullable sample evidence columns to partitioned `ping_history` for quality,
reason codes/evidence, threshold version, and effective thresholds. Existing
rows must remain valid and explicitly mean "evidence unavailable." Add
`target_hourly_rollup` and versioned columns to `target_daily_rollup` for status
and quality seconds, observed/no-data seconds, coverage, sample boundaries,
sample count, percentiles/maxima, threshold-breach counts/seconds by metric,
incidents, longest incident, and `aggregation_version`. Preserve the legacy
columns read at
`backend/internal/db/rollup.go:17-53`.

Add `incidents` and `device_dimension_history` with stable IDs, valid-time
boundaries, visible hierarchy fields, critical/mute state, and indexes for
target/range and device/range queries. Do not cascade-delete authoritative
analytics merely because a current device alias or target is removed.

Extend domain types in `backend/internal/domain` rather than inflating
`models.go:210-218` indefinitely. Add migration-content tests following the
embedded migration pattern at `backend/internal/db/db.go:16-17` and
`backend/internal/db/db.go:125-156`.

## Prompt 5: Capture Explainability and Historical Dimensions at Write Time

Extend `backend/internal/db/ping_history.go:10-49` and the scheduler write path
at `backend/internal/sched/sched.go:328-435` to persist quality, bounded reason
codes, effective thresholds, and a deterministic threshold version with every
new sample. Extend `StateTransition` around
`backend/internal/sched/state.go:108-124` to expose decision evidence without
changing any transition or hysteresis outcome. Reason codes should cover loss,
jitter, latency drift, consecutive failures, no-success timeout, recovery
streak, and clean state; detailed numeric evidence belongs in JSON, not metric
labels.

Update `backend/internal/db/ping_history_test.go:17-43` and scheduler state tests
to prove the existing state machine remains behaviorally identical. Old rows
with null quality/evidence must remain queryable and must not be assigned
invented explanations.

Start maintaining `device_dimension_history` from every path that changes its
meaning: device create/update/move/delete, dashboard and panel rename/delete,
critical or mute state changes, and any ownership-changing operation. Close the
previous row and insert a new row transactionally only when a historical
dimension changes. Backfill one initial current row per existing device in the
migration, without rewriting past ownership or placement. Current visibility,
not historical share state, controls access to analytics; preserve share and
configuration changes as audit annotations without using old shares to grant
access.

## Prompt 6: Compute New Hourly/Daily Rollups Beside the Old Path

Add `backend/internal/db/analytics_rollups.go` and adapt
`backend/internal/rollup/rollup.go:129-224` to calculate versioned hourly and
daily aggregates with the pure engine. Replace fixed expected-sample gating at
`backend/internal/rollup/rollup.go:140-172` with observed/expected duration and
coverage. Keep `AggregatePingHistoryRollups` and legacy daily writes available
for shadow comparison; do not switch existing reports yet.

Fetch the sample immediately before the requested range so the first interval
can be clipped correctly, but never infer observation beyond the state-aware
cap. Upsert idempotently by target, bucket, and aggregation version. Add a
bounded backfill command or service method that can resume by date/target,
honors cancellation, and never holds one transaction for the whole retention
window.

Add equivalence tests proving raw, hourly, and daily results agree within
documented rounding, plus tests for reruns, partial buckets, late samples, low
coverage, and cancellation. Emit comparison logs/metrics for old versus new
availability during shadow mode, but do not expose the old value as
authoritative.

## Prompt 7: Materialize Incidents and Shared Analytics Calculations

Add `backend/internal/analytics/incidents.go`,
`backend/internal/analytics/scoring.go`, and
`backend/internal/analytics/correlation.go`. Materialize incidents from the
same time-weighted intervals used by rollups so Device Insights, Network
Health, and reports share identical incident count, age, duration, recovery,
longest outage, and MTTR definitions.

Define instability scoring with documented, normalized weights for transition
rate, DOWN duration, FLICKERING duration, degraded/bad duration, and low
coverage. Implement correlation in bounded windows using overlapping
start/recovery time, dashboard, panel, subnet, `one_before`, and route
parent/child evidence. Return evidence and a confidence score; never state a
confirmed root cause.

Persist incidents idempotently with an algorithm version. Preserve technician
fields separately so recomputation cannot erase acknowledgement, notes,
resolution, or confirmed-cause data. Test open incidents, recovered incidents,
adjacent intervals, monitoring gaps, flapping, recomputation, and confidence
weighting. Include visible configuration-change evidence immediately preceding
degradation as a bounded correlation signal, and never reveal audit evidence
from a hidden dashboard, panel, or device context.

## Prompt 8: Add Permission-Aware Device Analytics APIs

Add `backend/internal/domain/analytics.go`,
`backend/internal/db/analytics.go`,
`backend/internal/analytics/service.go`, and
`backend/internal/api/analytics_handlers.go`. Register only the first required
routes near `backend/internal/api/api.go:90-107`:

- `GET /api/analytics/timeseries`
- `GET /api/analytics/device/:id/summary`

Parse `from`, `to`, `timezone`, comparison range or baseline mode, and a bounded
point budget.
Resolve visible device context before querying. Select raw/hourly/daily
resolution server-side, return aligned status, quality, RTT, loss, jitter,
coverage, thresholds, explanations, incidents, and visible configuration-change
annotations from the existing audit log. Include units, resolution, aggregation
version, explicit gap semantics, previous-period comparison, and rolling
baseline status including `INSUFFICIENT_BASELINE`. Use target ID plus visible
device context; IP is display metadata only.

Set maximum ranges and statement timeouts. Reject invalid timezones/ranges with
stable error codes and return `404` on denied device visibility. Add handler and
DB tests for every visibility mode, resolution selection, point limits,
partial coverage, old samples without evidence, and same-target cross-panel
isolation.

## Prompt 9: Make Prometheus the Permission-Aware Analytics Query Layer

Do not add ECharts or another frontend charting library. Grafana remains the
only interactive visualization surface, and Prometheus remains its only
datasource. Keep the PostgreSQL analytics, rollups, incidents, dimensions, and
APIs already implemented in Prompts 1-8 as the authoritative long-term
calculation layer.
Do not use those APIs as a frontend analytics datasource; retain them for
canonical calculations, reports, network diagnostics, and parity verification.

Add a PostgreSQL-backed Prometheus remote-read bridge under
`backend/internal/prombridge` and internal-only handlers under
`backend/internal/api`. Map an allowlisted metric contract to raw/hourly/daily
PostgreSQL analytics, including status, quality, RTT, loss, jitter, coverage,
`NO_DATA`, availability, thresholds, incidents, instability, comparison, and
baseline results. Use stable `target_id` labels and bounded enum labels only;
never expose user, device name, dashboard name, panel name, IP, raw reason text,
or report title as Prometheus labels. Choose resolution by range and step, keep
queries bounded, and return explicit gaps rather than fabricated samples.

Add a Grafana-to-Prometheus query proxy that validates a Grafana service secret
and trusted `X-Grafana-User`, resolves that application user's current visible
target IDs through Prompt 2, parses PromQL with an official parser, and
intersects every device-series selector with the visible target set. Apply the
same enforcement to query, query-range, series, labels, label-values, exemplars,
and metadata endpoints. Reject unknown metric namespaces, unscoped selectors,
and attempts to access targets or reports outside the current user's
visibility. Do not implement authorization with regex or string replacement.

Configure `deploy/prometheus.yml:1-8` with `remote_read` to the internal-only
bridge and update
`deploy/grafana-provisioning/datasources/datasource.yml:1-10` so Grafana uses
the permission-aware query proxy. Direct Prometheus and bridge access must
remain internal/admin-only. Test owner, admin, dashboard share, panel share,
revoked share, same-target/different-panel, PromQL nesting/subqueries, label
discovery, hidden target injection, query timeouts, and remote-read
raw/hourly/daily parity with Prompt 8.

## Prompt 10: Rebuild Device Insights as a Grafana Dashboard

Use `deploy/grafana-provisioning/dashboards/device-metrics.json:1-120` as source
context and create `device-insights.json`; keep the old dashboard only for the
Prompt 10 compatibility fallback until Prompt 21. Grafana remains the complete
Device Insights renderer. Use a stable `target_id` variable, not IP, and query
only the Prometheus contract from Prompt 9. Include:

- Status and quality state timelines.
- RTT, loss, and jitter with persisted threshold lines.
- Transparent `NO_DATA` and coverage panels.
- Incident/recovery and visible configuration-change annotations.
- Optional visible route/`one_before` evidence.
- 1h, 6h, 24h, 7d, 30d, and custom Grafana ranges.
- Previous-period and prior-seven-day baseline comparisons.
- Explicit `INSUFFICIENT_BASELINE` and low-coverage states.
- Incident age/time since recovery, availability, no-data percentage, incident
  count, longest outage, MTTR, P95 latency, peak loss, and peak jitter.

Refactor the Grafana block at
`frontend/src/views/DeviceDetails.vue:124-139` so
`VITE_GRAFANA_DEVICE_INSIGHTS_ENABLED` renders one secured Grafana dashboard;
keep the six independent `d-solo` panels as the disabled-by-default
compatibility fallback until Prompt 21. Add a same-origin Grafana bootstrap
endpoint that accepts the existing application authentication and issues a
signed, short-lived HttpOnly embed-ticket cookie scoped to `/grafana`. The
trusted reverse proxy validates that ticket and injects the Grafana auth-proxy
identity; Grafana must never trust browser-supplied identity headers directly.

Replace the hard-coded origin at
`frontend/src/views/DeviceDetails.vue:461-462` with
`VITE_GRAFANA_BASE_URL`, pass only `target_id`, time range, timezone, and theme,
and keep an open-in-Grafana action. Preserve snapshot refresh at
`frontend/src/views/DeviceDetails.vue:358-408`, WebSockets, tab visibility, and
the automatic traceroute tested at
`frontend/src/tests/deviceDetails.test.js:110-252`.
Snapshot refreshes must not reload the Grafana iframe. Test URL construction,
session expiry, missing Grafana configuration, RTL embedding, denied targets,
and restoration after Grafana restarts.

## Prompt 11: Build Network Health and Incident Workflows Around Grafana

Create `deploy/grafana-provisioning/dashboards/network-health.json`. Add a
lightweight `frontend/src/views/NetworkHealth.vue` shell at
`frontend/src/router/index.js:75-79` and navigation near
`frontend/src/App.vue:20-24`; it may provide application filter controls and
workflow actions, but all charts, statistics, heatmaps, timelines, tables, and
analytical explanations must render in Grafana. Do not add native chart
components.

The dashboard must use Prometheus only and show visible-scope verdict/counts,
DOWN/FLICKERING/DEGRADED/BAD/`NO_DATA`, critical impact, active incident age
and recovery trend, availability/quality trends, dashboard/panel heatmaps, top
instability/loss/latency/degradation, threshold breaches, comparisons, and
likely shared-cause evidence with confidence. Application controls may resolve
human-readable dashboard/panel/device names to numeric Grafana variables, but
names must not become Prometheus labels.

Add only the non-visual workflow endpoints still needed after Prompt 8:

- `GET /api/analytics/incidents/:id`
- `PATCH /api/analytics/incidents/:id`

The update route may change only technician-owned acknowledgement, notes,
resolution, and confirmed-cause fields and must record actor/time. Grafana data
links may open the application workflow panel, while computed evidence remains
read-only. Keep Network Summary/export separate. Test scope variables,
drill-down URLs, regular-user versus admin dashboards, incident updates,
missing/partial data, likely-cause wording, and query-proxy isolation.

## Prompt 12: Add Persistent, Owned Report Jobs and Artifacts

Add the next migration for `report_jobs`, `report_artifacts`, and
`report_dimension_snapshots`; defer schedules until recurring delivery exists.
Include UUID identity, human-readable title separate from storage keys,
requester, type, scope JSON, period, timezone, partial/finalized mode, status,
progress, cancellation, analysis/coverage JSON, generator version, stable error
fields, timestamps, artifact format/key/size/checksum, and constraints/indexes.

Add `backend/internal/domain/report_job.go` and
`backend/internal/db/report_jobs.go`. Implement create, ownership-checked get/
list/delete, cancellation request, rerun settings, artifact reads, durable
stage progress, and atomic claiming with `FOR UPDATE SKIP LOCKED`. Validate
queued/running/complete/partial/failed/cancelled transitions in one place and
recover stale jobs only when the stage is idempotent.

Keep the synchronous generator at
`backend/internal/rollup/report.go:34-400` as a temporary admin compatibility
path. Test two-user isolation, admin access, claim races, cancellation, invalid
transitions, distinct rerun IDs, and stale-job recovery.

## Prompt 13: Implement Report Scope, Preview, and Canonical Analysis

Add `backend/internal/domain/report_scope.go`,
`backend/internal/db/report_scope.go`, and analysis under
`backend/internal/reports`. Resolve scope with Prompt 2; reject hidden explicit
IDs and never broaden partially valid scope. Deduplicate target samples while
retaining each visible device alias in `report_dimension_snapshots`.

Implement preview and canonical analysis for weekly network health and
availability/SLA first. Support timezone, custom range, partial/finalized mode,
critical/muted filters, previous-period comparison, rolling baseline,
correlations, charts, and optional raw samples. Reuse Prompts 3, 7, and 8;
renderers and Grafana must not recalculate formulas. Persist coverage,
`INSUFFICIENT_BASELINE`, threshold breaches, critical impact, and the exact
aggregation version.

Classify periods/buckets as `future`, `in_progress`, `no_data`, or
`collection_gap`. Finalized mode rejects an unelapsed end time. Compute a
missing aggregate from bounded raw PostgreSQL history or report the gap; never
substitute zero. Preserve the Sunday compatibility helpers at
`backend/internal/api/report_handlers.go:70-105` and
`frontend/src/utils/reportingWeek.js`. Test panel shares, duplicate aliases,
hidden IDs, empty scope, DST, current/future periods, and comparisons.

## Prompt 14: Add the Report Worker, Storage, Job API, and Grafana Report Series

Add:

- `backend/internal/reports/service.go`
- `backend/internal/reports/worker.go`
- `backend/internal/reports/storage.go`
- `backend/internal/api/report_job_handlers.go`

Add storage/worker configuration in
`backend/internal/config/config.go:13-20`, outside the source tree by default.
Start/stop workers with `backend/cmd/pinger/main.go:48-70` and
`backend/cmd/pinger/main.go:119-128`. Workers claim jobs, honor cancellation
between durable stages, build one canonical analysis, persist it in PostgreSQL
in a shape the Prompt 9 remote-read bridge can expose, then invoke artifact
renderers.

Register preview/create/list/detail/cancel/rerun/delete/artifact routes near
`backend/internal/api/api.go:101-104`. Creation returns `202`. Downloads use
authorized job/artifact IDs. List filters must not broaden visibility. Return
stable errors including `invalid_period`, `scope_forbidden`,
`insufficient_coverage`, `job_not_cancellable`, and `artifact_not_found`.

Expose allowlisted, bounded `pingo_report_*` virtual series through the
Prompt 9 remote-read bridge, keyed by report job ID and numeric scope IDs, so a
Grafana report dashboard can visualize the persisted canonical result. The
query proxy must authorize report IDs separately from target visibility and
must reject another user's report. Do not encode titles, usernames, or error
messages in labels.

Write artifacts to `<storage>/<job-id>/<artifact-id>.tmp`, close/checksum,
atomically rename, then insert the row. Clean temporary files on failure or
cancellation. Keep legacy `/reports/*` admin-only. Test shutdown, cancellation,
concurrent reruns, atomic failure, ownership, remote-read report isolation, and
unique artifacts.

## Prompt 15: Render Typed XLSX and CSV From Canonical Analysis

Split `backend/internal/rollup/report.go:34-400` into
`backend/internal/reports/xlsx.go` and `backend/internal/reports/csv.go`.
Render only persisted analysis. Implement `Executive Summary`, `Incidents`,
`Device Health`, `Dashboard and Panel Summary`, `Daily or Hourly Trend`,
`Data Coverage`, optional `Raw Samples`, and `Methodology`.

Write typed numbers/dates, tables, filters, frozen headers, conditional
formatting, units, timezone, report ID, generator version, coverage rules, and
persisted thresholds. CSV uses stable raw headers/values. Workbook charts use
the same typed cells; formulas may reference them but must not become another
authoritative calculation path.

Test reopened workbooks for sheets, types, formats, filters, metadata, chart
parts, partial/`NO_DATA`, and exact parity with persisted analysis and the
`pingo_report_*` series used by Grafana. Keep the old renderer only for the
compatibility route until Prompt 21.

## Prompt 16: Rebuild Reports Around Jobs and Grafana Visualization

Add:

- `frontend/src/services/reports.js`
- `frontend/src/components/reports/ReportBuilder.vue`
- `frontend/src/components/reports/ReportPreview.vue`
- `frontend/src/components/reports/ReportLibrary.vue`
- `frontend/src/components/reports/ReportDetail.vue`
- `deploy/grafana-provisioning/dashboards/report-analysis.json`

Refactor `frontend/src/views/Reports.vue:1-204`. The application owns builder
inputs, preview metadata, job state, filters, downloads, rerun/duplicate,
cancel, and delete. Grafana owns all interactive analytical charts, scorecards,
tables, comparisons, incident views, and explanations on report detail. Do not
add a frontend charting library.

Support current/last shift, day, week, month, and custom range; visible scope;
critical/muted filters; partial/final mode; previous-period/baseline;
correlations; raw samples; and workbook charts. Debounce/cancel previews, add
the `202` job immediately, and poll with backoff or consume job events.

Embed `report-analysis.json` through the secured Grafana session from Prompt
10 using only an authorized report job ID and timezone. Keep failed, partial,
and cancelled jobs visible with actionable non-sensitive reasons. Add library
filters for type, creator where authorized, date, scope, and status. Preserve
the Sunday preset. Test preview races, progress, filters, Grafana report
isolation, session expiry, duplicate settings, cancellation, denied artifacts,
RTL embedding, and unmount cleanup.

## Prompt 17: Add Remaining Reports, Schedules, Retention, and Delivery

Add shift handover, incident, and device evidence/raw metric templates using
the same canonical analysis and `pingo_report_*` Grafana contract. Do not
fork formulas. Add `report_schedules` and APIs for recurring period
calculation, timezone/DST, current visibility revalidation, recipients,
pause/resume, next run, last result, and failure state.

The scheduler creates ordinary owned jobs. If access is revoked, fail with
`scope_forbidden`; historical snapshots never grant current access. Add
artifact and report-series retention with cleanup only after a checked database
transition; never delete running jobs or leave Grafana-visible orphan series.

Delivery adapters are disabled unless configured and never log credentials or
artifact contents. Defer PDF until XLSX/CSV, Grafana, and persisted-analysis
parity are stable. Test DST, missed runs, duplicates, revoked scope, retention
races, paused schedules, delivery failures, remote-read cleanup, and rerun
idempotency.

## Prompt 18: Expand Prometheus Metrics for Network Analytics

Extend `backend/internal/metrics/metrics.go:5-135` with the network-facing
series needed by Device Insights, Network Health, reports, and fleet
diagnostics:

- Probe attempts/outcomes and bounded error reasons/protocols.
- Current RTT plus aggregatable RTT, loss, and jitter series.
- Active monitored targets and observation freshness/deadline.
- Current status/quality, coverage, and explicit `NO_DATA` state.
- Persisted threshold-breach, incident, instability, comparison, and baseline
  series where they are not already supplied by Prompt 9 remote read.

Add parallel stable-identity device metrics using `target_id`; keep existing
IP-labeled series for one compatibility release only. Never add usernames,
device/dashboard/panel names, raw URLs, error text, or other unbounded labels.
Numeric hierarchy IDs may appear only in bounded info/virtual series where
required for Grafana filtering and must have explicit cardinality tests.

Extend registry tests for duplicate registration, bounded labels, cleanup, and
disabled scraping. Add tests proving deleted targets remove their series and
that metric publication does not alter probing or canonical analytics results.

## Prompt 19: Add User-Facing Network Analytics Recording Rules

Add version-controlled
`deploy/prometheus-rules/pingo-recording.yml`. Load it in
`deploy/prometheus.yml`, `k8s/configmap.yaml:51+`, and the air-gap config near
`scripts/build.ps1:86-136`; mount the same file everywhere.

Recording rules must support the Grafana dashboards with actual metric names:
fresh/`NO_DATA` state, status/quality fleet counts, rolling availability and
coverage, RTT/loss/jitter summaries, threshold breaches, instability rankings,
and critical impact. Do not duplicate formulas already served as
PostgreSQL-backed remote-read series; document whether each panel uses local
network series, a recording rule, or remote-read analytics.

Replace the invalid `avg_over_time(pinger_rtt_ms[5m])` at
`scripts/build.ps1:112` with a valid expression backed by the actual RTT metric
type.

Run `promtool check config` and `promtool check rules` in CI/build and air-gap
packaging. Test representative dashboard PromQL against seeded network series,
not syntax alone.

## Prompt 20: Consolidate, Secure, and Package Grafana/Prometheus

Keep these dashboards as version-controlled source under
`deploy/grafana-provisioning/dashboards`:

- `device-insights.json`
- `network-health.json`
- `report-analysis.json`
- `network-fleet-diagnostics.json`

Also package `device-metrics.json` only while the Prompt 10 compatibility
fallback exists; Prompt 21 removes it with that fallback.

Generate Kubernetes dashboard data currently duplicated around
`k8s/configmap.yaml:93-199` and air-gap provisioning from those files. Make
datasource/dashboard provisioning idempotent and detect generated drift.

Pin tested Prometheus/Grafana versions at
`deploy/docker-compose.dev.yml:17,27`,
`k8s/prometheus.yaml:38`, and `k8s/grafana.yaml:24`. Configure Prometheus
remote-read, rules, persistence, retention, and internal-only direct access.
Configure Grafana persistence, subpath/root URL, auth proxy, embedding, disabled
anonymous access, disabled regular-user Explore/editing, `send_user_header`,
and the permission-aware datasource/query proxy. Direct Grafana service ports
must be development/admin-only; regular users enter through the authenticated
same-origin `/grafana` path.

Use `VITE_GRAFANA_BASE_URL` for all embeds/links and support local, TLS,
subpath, reverse-proxy, Kubernetes, and air-gap URLs. Keep
`rollup.prom_url` at `backend/internal/config/config.go:109-115` if it is used
for Prometheus integration; otherwise replace it with clearly named bridge/
query settings. Document PostgreSQL as calculation/history authority,
Prometheus as the Grafana query layer, and Grafana as the interactive analytics
UI. Validate JSON, YAML, Compose, generated ConfigMaps, datasource
connectivity, remote-read query correctness, auth-proxy behavior, and
deterministic regeneration.

## Prompt 21: Backfill, Roll Out, Verify, and Remove Only Legacy Paths

Backfill a bounded PostgreSQL analytics window and expose it through the
Prometheus remote-read bridge. Compare Prometheus/Grafana values with Prompt 8
API responses and PostgreSQL aggregates for adaptive cadence, outages,
flapping, monitoring gaps, comparisons, and baselines. Record tolerances and
investigate every material mismatch.

Roll out in this order: visibility/query proxy; remote-read shadow queries;
admin-only Grafana Device Insights; regular-user Device Insights; Network
Health; report jobs and Grafana report analysis; network recording rules; then
default-enable secured Grafana embeds. Run load tests for
1h/24h/7d/30d/custom Grafana ranges, remote read, PromQL rewriting, concurrent
reports, and realistic visible target counts. Run end-to-end tests for
cross-user, revoked-share, report-owner, and same-target/cross-panel isolation.

After the compatibility window and telemetry show successful use:

- Remove the six legacy `d-solo` iframe compatibility fallback after the single
  secured Device Insights Grafana dashboard is stable.
- Remove IP-based Grafana variables/links after target-ID dashboards are live.
- Remove `/api/metrics/top-unstable` after Grafana uses the defined instability
  series.
- Remove filesystem report listing/download and the synchronous generator.
- Stop reading/writing legacy biased rollup fields, then remove them in a later
  dedicated migration.
- Remove temporary flags, shadow comparisons, and compatibility IP metrics.

Do not remove Grafana, Prometheus, the secured embeds, or the PostgreSQL
analytics foundation. Final acceptance: Grafana is the only interactive
analytics renderer; Prometheus is its only datasource and enforces application
visibility through the query proxy; PostgreSQL supplies correct long-term
analytics through remote read and reports; `NO_DATA`, comparisons, baselines,
incidents, and permissions agree across all three layers.
