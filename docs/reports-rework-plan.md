# Reports Page and Generation Rework Plan

Date reviewed: 2026-06-10

Code references use the current workspace line numbers as of the review date.

## Executive Assessment

The current Reports page is a file launcher, not a reporting product. It lets
an authenticated user choose an ISO week, synchronously generates one global
workbook, and lists every `.xlsx` file in a shared runtime directory.

Before redesigning the page, the report data must be made correct and scoped.
The current daily rollup calculation is biased by adaptive probe intervals, so
availability and status-minute figures cannot be treated as authoritative.

## Current Flow

1. [`frontend/src/views/Reports.vue:7`](../frontend/src/views/Reports.vue#L7)
   renders the HTML week form, initializes its default at
   [`frontend/src/views/Reports.vue:87`](../frontend/src/views/Reports.vue#L87),
   and posts one `week` string at
   [`frontend/src/views/Reports.vue:122`](../frontend/src/views/Reports.vue#L122).
2. The authenticated route is registered at
   [`backend/internal/api/api.go:94`](../backend/internal/api/api.go#L94).
   [`backend/internal/api/report_handlers.go:38`](../backend/internal/api/report_handlers.go#L38)
   parses the week and calls `rollup.GenerateWeeklyReport` synchronously at
   [`backend/internal/api/report_handlers.go:44`](../backend/internal/api/report_handlers.go#L44).
3. [`backend/internal/rollup/report.go:42`](../backend/internal/rollup/report.go#L42)
   loads all daily rollups and
   [`backend/internal/rollup/report.go:48`](../backend/internal/rollup/report.go#L48)
   loads all targets.
4. It creates `Summary` and `Daily Detail` sheets.
5. It writes `reports/report_<year>_W<week>.xlsx` at
   [`backend/internal/rollup/report.go:226`](../backend/internal/rollup/report.go#L226)
   and
   [`backend/internal/rollup/report.go:232`](../backend/internal/rollup/report.go#L232).
6. The status handler enumerates the shared directory at
   [`backend/internal/api/report_handlers.go:92`](../backend/internal/api/report_handlers.go#L92),
   while the frontend loads it at
   [`frontend/src/views/Reports.vue:97`](../frontend/src/views/Reports.vue#L97)
   and downloads by filename at
   [`frontend/src/views/Reports.vue:137`](../frontend/src/views/Reports.vue#L137).

There is no queue despite the frontend success-state variable used at
[`frontend/src/views/Reports.vue:124`](../frontend/src/views/Reports.vue#L124);
`/reports/status` only lists completed files.

## Findings

### P0: Availability and duration calculations are biased

`AggregatePingHistoryRollups` calculates uptime as the percentage of samples
whose status is `UP`, and calculates minutes as sample count multiplied by the
base interval.

Code evidence:

- The aggregation entry point is
  [`backend/internal/db/rollup.go:55`](../backend/internal/db/rollup.go#L55).
- It counts `UP` samples and derives state seconds from one supplied interval in
  [`backend/internal/db/rollup.go:64`](../backend/internal/db/rollup.go#L64).
- The rollup job obtains one base interval and expected sample count at
  [`backend/internal/rollup/rollup.go:140`](../backend/internal/rollup/rollup.go#L140)
  through
  [`backend/internal/rollup/rollup.go:143`](../backend/internal/rollup/rollup.go#L143).
- The scheduler changes the next interval according to state and jitter in
  [`backend/internal/sched/sched.go:260`](../backend/internal/sched/sched.go#L260)
  through
  [`backend/internal/sched/sched.go:269`](../backend/internal/sched/sched.go#L269).

The scheduler intentionally probes:

- `FLICKERING` targets faster than `UP`.
- `DOWN` targets using a configurable interval range.
- Every state with random interval jitter.

Consequences:

- Frequently sampled states receive more weight.
- Uptime is not time-weighted.
- Down, flicker, and up minutes can be materially wrong.
- Expected-sample coverage assumes one fixed interval and can reject valid
  adaptive histories or accept incomplete ones.

Required fix:

- Calculate state duration using timestamp deltas, normally with `LEAD`.
- Cap each delta by a state-aware maximum expected interval.
- Classify excess gaps as `NO_DATA`, not as the previous state.
- Store observed duration, no-data duration, and coverage percentage.

### P0: Reports are global rather than user-scoped

All report endpoints are authenticated but not admin-only or owner-scoped.
Generation calls `GetAllRollups` and `ListTargets`, and the report library lists
one shared filesystem directory.

Code evidence:

- All three routes sit directly in the authenticated group at
  [`backend/internal/api/api.go:94`](../backend/internal/api/api.go#L94) through
  [`backend/internal/api/api.go:96`](../backend/internal/api/api.go#L96).
- Global data is loaded at
  [`backend/internal/rollup/report.go:42`](../backend/internal/rollup/report.go#L42)
  and
  [`backend/internal/rollup/report.go:48`](../backend/internal/rollup/report.go#L48).
- The existing visibility-aware hierarchy query begins at
  [`backend/internal/db/network_summary.go:81`](../backend/internal/db/network_summary.go#L81),
  and its export handler is already wired at
  [`backend/internal/api/network_summary_export.go:19`](../backend/internal/api/network_summary_export.go#L19).

Consequences:

- A regular user can generate a report covering targets outside their visible
  dashboards.
- Every authenticated user sees and can download the same report artifacts.
- Device, panel, dashboard, share, and ownership rules are absent.

The existing Network Summary query and export already implement visibility
rules and hierarchical dashboard/panel/device output. That code is a better
starting point than extending the current global target report.

### P0: Historical identity is not preserved

The workbook uses current targets and IP addresses. It does not preserve the
device name, panel, dashboard, owner, critical flag, or mute state as they were
during the reporting period.

Targets are global and may be referenced by several device aliases. Deleted
targets cascade-delete rollups, and renamed or moved devices change the context
of old data.

Code evidence:

- The current aggregate model is target-centric at
  [`backend/internal/domain/models.go:201`](../backend/internal/domain/models.go#L201).
- The original `daily_rollups` schema is defined at
  [`backend/internal/db/migrations/001_initial_schema.sql:58`](../backend/internal/db/migrations/001_initial_schema.sql#L58)
  and does not snapshot device/dashboard dimensions.

Required fix:

- Report by visible device context while deduplicating shared target samples.
- Snapshot report dimensions at generation time.
- For authoritative history, record device/dashboard context on events or in a
  slowly changing history table.

### P1: Generation lifecycle is fragile

- Generation blocks the HTTP request.
- Request cancellation is discarded because the generator reads with
  `context.Background()` at
  [`backend/internal/rollup/report.go:42`](../backend/internal/rollup/report.go#L42)
  and
  [`backend/internal/rollup/report.go:48`](../backend/internal/rollup/report.go#L48).
- A rerun for the same week overwrites the deterministic filename created at
  [`backend/internal/rollup/report.go:232`](../backend/internal/rollup/report.go#L232).
- Two concurrent requests can write the same path.
- Status, progress, failure details, ownership, filters, and generator version
  are not persisted.
- Paths depend on the backend working directory.
- A missed nightly rollup is not backfilled during generation.

### P1: Current and future weeks produce misleading coverage

The page defaults to the current week. Daily rollups are created after a day
ends, while the report always expects all seven days. The result can label
future days and the current unfinished day as missing.

Code evidence:

- The current-week default is set at
  [`frontend/src/views/Reports.vue:87`](../frontend/src/views/Reports.vue#L87).
- The generator always calculates a seven-day end at
  [`backend/internal/rollup/report.go:38`](../backend/internal/rollup/report.go#L38)
  and builds all report days at
  [`backend/internal/rollup/report.go:252`](../backend/internal/rollup/report.go#L252).
- The parser accepts any numeric week from 1 through 53 at
  [`backend/internal/api/report_handlers.go:79`](../backend/internal/api/report_handlers.go#L79)
  without a completed-period policy.

The API also allows arbitrary future weeks.

Required behavior:

- Distinguish `future`, `in progress`, `no data`, and `collection gap`.
- For a current period, report only elapsed time and visibly mark it partial.
- Offer a finalized-report mode that accepts only completed periods.

### P1: The workbook lacks operational value

Current content is limited to:

- Target ID and IP.
- Average daily uptime.
- Average latency.
- Total up, down, and flicker minutes.
- A long text string describing missing rollups.

It lacks:

- Dashboard, panel, and device context.
- Incident count, duration, longest outage, MTTR, and recovery state.
- Packet loss and jitter.
- P50/P95/max latency.
- Quality degradation and threshold-breach time.
- Critical-device impact.
- Data confidence and no-data minutes.
- Comparisons with the prior period or baseline.
- Root-cause or simultaneous-failure grouping.
- Charts, conditional formatting, filters, formulas, and useful drill-downs.

Several numeric values are written as formatted strings, reducing Excel's
ability to sort, chart, and calculate them correctly.

Code evidence:

- Workbook construction starts at
  [`backend/internal/rollup/report.go:57`](../backend/internal/rollup/report.go#L57).
- Summary rows and daily-detail rows are assembled directly in that generator,
  with display formatting mixed into data generation around
  [`backend/internal/rollup/report.go:123`](../backend/internal/rollup/report.go#L123)
  and
  [`backend/internal/rollup/report.go:199`](../backend/internal/rollup/report.go#L199).

### P1: The page does not help a technician build the right report

The only input is a week. There is no visible explanation of scope, timezone,
included devices, data completeness, or report content. Raw filenames are used
as the report library UI.

Code evidence:

- The builder surface is one `type="week"` field at
  [`frontend/src/views/Reports.vue:12`](../frontend/src/views/Reports.vue#L12).
- The library table renders filename, size, and created time at
  [`frontend/src/views/Reports.vue:50`](../frontend/src/views/Reports.vue#L50)
  through
  [`frontend/src/views/Reports.vue:62`](../frontend/src/views/Reports.vue#L62).

## Target Product

### Report Builder

Replace the single week form with a guided builder:

1. Report type:
   - Shift handover
   - Incident report
   - Availability/SLA
   - Weekly network health
   - Device evidence/raw metrics
2. Scope:
   - All visible dashboards
   - Selected dashboards, panels, or devices
   - Critical devices only
   - Include or exclude muted devices
3. Period:
   - Current shift, last shift, day, week, month, or custom range
   - Explicit timezone
   - Finalized period or partial live period
4. Analysis options:
   - Compare with previous period
   - Include incident correlation
   - Include raw samples
   - Include charts
5. Output:
   - XLSX first
   - CSV for raw data
   - PDF only after the report model is stable

Before generation, show a preview containing the device count, date range,
estimated data coverage, missing sources, and expected sheets.

### Report Library

Each row should show:

- Human-readable title and report type.
- Requested period and timezone.
- Scope summary.
- Owner/requester.
- Status: queued, running, complete, partial, failed, or cancelled.
- Coverage/confidence.
- Created time, duration, and file size.
- Actions: open summary, download, rerun, duplicate settings, cancel, delete.

Filters should include type, creator, date, scope, and status.

### Report Detail

Opening a report should first show an HTML summary:

- Overall verdict.
- Availability and data confidence.
- Critical incidents.
- Most unstable and most degraded devices.
- Likely shared-cause groups.
- Comparison with the previous period.

The downloadable workbook becomes an artifact of the same persisted analysis,
not a separate implementation with different conclusions.

## Data and API Design

### Persisted models

Add:

- `report_jobs`: requester, type, scope JSON, period, timezone, status,
  progress, timestamps, error, generator version, coverage summary.
- `report_artifacts`: job ID, format, storage key, size, checksum, created time.
- `report_schedules`: optional recurring reports and recipients.
- `report_dimension_snapshot`: the device/dashboard context included in a job,
  either as rows or versioned JSON.

Store files outside the source tree in a configured data directory. Use a UUID
for artifact identity and keep the display title separate from the storage key.

### API

Proposed endpoints:

- `POST /api/report-jobs/preview`
- `POST /api/report-jobs`
- `GET /api/report-jobs`
- `GET /api/report-jobs/:id`
- `POST /api/report-jobs/:id/cancel`
- `POST /api/report-jobs/:id/rerun`
- `DELETE /api/report-jobs/:id`
- `GET /api/report-jobs/:id/artifacts/:format`

Every query must use the requester's effective dashboard/panel visibility.
Admins may explicitly select an all-network scope.

### Generation pipeline

1. Validate period, scope, permissions, and timezone.
2. Snapshot visible dimensions.
3. Backfill or calculate missing time-weighted aggregates from `ping_history`.
4. Build one canonical analysis result.
5. Persist summary and confidence metadata.
6. Render XLSX/CSV artifacts from that result.
7. Publish completion through polling or WebSocket.

Workers should claim jobs with database locking, honor cancellation, use
timeouts, and write artifacts atomically through a temporary file plus rename.

## Metrics to Include

Per device and aggregate scope:

- Time-weighted availability.
- `UP`, `FLICKERING`, `DOWN`, and `NO_DATA` duration.
- Incident count, longest incident, MTTR, and unrecovered incidents.
- P50/P95/max latency.
- Average/max packet loss and jitter.
- Time in `GOOD`, `DEGRADED`, and `BAD` quality.
- Threshold breach count and duration.
- Sample coverage and first/last sample.
- Change versus previous period and rolling baseline.
- Critical-device impact.

Definitions must be documented in the UI and workbook. A report must never
silently treat missing data as uptime.

## Workbook Design

Recommended sheets:

1. `Executive Summary`
2. `Incidents`
3. `Device Health`
4. `Dashboard and Panel Summary`
5. `Daily or Hourly Trend`
6. `Data Coverage`
7. `Raw Samples`, optional
8. `Methodology`

Use real numeric/date cells, Excel tables, filters, frozen headers, conditional
formatting, named units, and charts. Include the report ID, generator version,
timezone, scope, and generation timestamp.

## Implementation Guide

### 1. Establish authoritative metric definitions

Files to add or change:

- Add `backend/internal/analytics/time_weighted.go` for interval construction,
  gap classification, boundary splitting, and aggregate formulas.
- Add `backend/internal/analytics/time_weighted_test.go` with deterministic
  sample timelines.
- Replace the fixed-interval query behind
  [`backend/internal/db/rollup.go:55`](../backend/internal/db/rollup.go#L55).
- Extend the rollup model at
  [`backend/internal/domain/models.go:201`](../backend/internal/domain/models.go#L201).

Implementation sequence:

1. Sort samples by `target_id, checked_at` and use the next sample timestamp as
   the candidate end of each state interval.
2. Calculate a state-aware maximum expected gap from the same scheduler policy
   used around
   [`backend/internal/sched/sched.go:260`](../backend/internal/sched/sched.go#L260).
3. Attribute `min(next_timestamp - checked_at, maximum_gap)` to the observed
   state and attribute the remainder to `NO_DATA`.
4. Split intervals at report, day, and hour boundaries before summing them.
5. Define availability as `up_seconds / observed_seconds`; expose a separate
   `coverage_pct = observed_seconds / period_seconds`. Do not include
   `NO_DATA` in either the numerator or silently in the denominator.
6. Add tests for adaptive intervals, duplicate timestamps, first/last sample,
   long gaps, cross-midnight intervals, daylight-saving transitions, and an
   entirely empty period.

Use a next-numbered migration in `backend/internal/db/migrations` to add
`observed_seconds`, `no_data_seconds`, `coverage_pct`, percentile metrics, and
the aggregation version. The current migration sequence ends at
`014_status_history_indexes.sql`; coordinate numbering with any other pending
audit migrations.

### 2. Centralize visibility and scope resolution

Files to add or change:

- Add `backend/internal/db/report_scope.go`.
- Add `backend/internal/domain/report_scope.go`.
- Reuse the owner/share predicates at
  [`backend/internal/db/network_summary.go:87`](../backend/internal/db/network_summary.go#L87)
  through
  [`backend/internal/db/network_summary.go:100`](../backend/internal/db/network_summary.go#L100).
- Add `backend/internal/db/report_scope_test.go`.

Implementation sequence:

1. Define `ReportScope` with dashboard IDs, panel IDs, device IDs,
   `critical_only`, and `exclude_muted`.
2. Resolve that requested scope against the caller's effective visibility in
   one database query. Return the concrete visible device contexts, including
   owner, dashboard, panel, device, target, criticality, and mute state.
3. Reject any explicitly requested ID that is outside the caller's visibility
   instead of silently broadening or partially accepting the request.
4. Deduplicate raw target samples for calculations while retaining every
   visible device alias in the dimension snapshot.
5. Use this resolver for preview, generation, listing, detail, rerun, download,
   and delete authorization.

### 3. Add persistent jobs and artifacts

Add next-numbered migrations for:

- `report_jobs`
- `report_artifacts`
- `report_dimension_snapshots`
- `report_schedules`, only when recurring delivery is implemented

Minimum `report_jobs` fields:

`id UUID`, `requester_user_id`, `type`, `scope JSONB`, `period_start`,
`period_end`, `timezone`, `status`, `progress`, `cancel_requested_at`,
`analysis JSONB`, `coverage JSONB`, `generator_version`, `error_code`,
`error_message`, `created_at`, `started_at`, and `finished_at`.

Add:

- `backend/internal/db/report_jobs.go` for create, claim, update, cancel, list,
  and ownership-checked reads.
- `backend/internal/domain/report_job.go` for request and persisted state.
- Database constraints for valid state transitions and a unique artifact key.

Workers should claim one queued job with `FOR UPDATE SKIP LOCKED`, transition it
to `running` in the same transaction, and update progress between durable
stages. A stale-running-job recovery task should either requeue idempotent jobs
or mark them failed with an explicit reason.

### 4. Separate analysis from rendering

Replace the monolithic generator beginning at
[`backend/internal/rollup/report.go:32`](../backend/internal/rollup/report.go#L32)
with:

- `backend/internal/reports/service.go`: validation and orchestration
- `backend/internal/reports/analysis.go`: canonical report result
- `backend/internal/reports/worker.go`: claiming, cancellation, and progress
- `backend/internal/reports/xlsx.go`: Excel rendering only
- `backend/internal/reports/csv.go`: optional raw export
- `backend/internal/reports/storage.go`: configured paths and atomic writes

The analysis result must be a serializable domain object used by both the HTML
detail API and every artifact renderer. Rendering must not recalculate metrics.

For artifacts:

1. Write to `<storage>/<job-id>/<artifact-id>.tmp`.
2. Close and checksum the file.
3. Rename it atomically to its final UUID-based key.
4. Insert the `report_artifacts` row only after the rename succeeds.
5. On cancellation or failure, remove temporary files and preserve the job's
   diagnostic error.

### 5. Replace the API contract

Add `backend/internal/api/report_job_handlers.go` and register the proposed
`/report-jobs` routes next to the current routes at
[`backend/internal/api/api.go:93`](../backend/internal/api/api.go#L93).

Handler responsibilities:

1. Parse and validate range, timezone, report type, and scope.
2. Resolve visibility before creating a job.
3. Return `202 Accepted` plus job ID for generation.
4. Return stable error codes such as `invalid_period`, `scope_forbidden`,
   `insufficient_coverage`, and `job_not_cancellable`.
5. Stream downloads by artifact ID after an ownership check; never accept a
   filesystem filename from the client.

Keep the existing `/reports/*` endpoints only as a temporary compatibility
layer. Mark them deprecated, make them admin-only if they remain global, and
remove them once the new page no longer calls the service methods at
[`frontend/src/services/api.js:101`](../frontend/src/services/api.js#L101)
through
[`frontend/src/services/api.js:103`](../frontend/src/services/api.js#L103).

### 6. Rebuild the frontend around job state

Suggested files:

- `frontend/src/views/Reports.vue`: page shell and route-level state
- `frontend/src/components/reports/ReportBuilder.vue`
- `frontend/src/components/reports/ReportPreview.vue`
- `frontend/src/components/reports/ReportLibrary.vue`
- `frontend/src/components/reports/ReportDetail.vue`
- `frontend/src/services/reports.js`
- `frontend/src/utils/isoWeek.js`

Implementation sequence:

1. Extract the ISO-week logic currently at
   [`frontend/src/views/Reports.vue:87`](../frontend/src/views/Reports.vue#L87)
   into a tested utility returning both ISO year and week.
2. Load visible dashboards/panels/devices for the scope selector and show the
   resolved device count before submission.
3. Call preview after meaningful builder changes with request cancellation and
   a short debounce.
4. Submit a job, add it immediately to the library, then poll with backoff or
   consume a report-job WebSocket event.
5. Keep failed and partial jobs visible with actionable reasons. Do not reduce
   them to a transient toast.
6. Open report detail in HTML first; expose artifact downloads from that same
   persisted result.

### 7. Build the workbook from typed data

Refactor the direct cell-writing logic around
[`backend/internal/rollup/report.go:81`](../backend/internal/rollup/report.go#L81)
and
[`backend/internal/rollup/report.go:171`](../backend/internal/rollup/report.go#L171)
into reusable sheet writers.

Required rules:

- Write percentages and durations as numbers with Excel number formats, not
  preformatted strings such as the uptime value at
  [`backend/internal/rollup/report.go:199`](../backend/internal/rollup/report.go#L199).
- Write dates as Excel dates with explicit display formats.
- Use Excel tables and autofilters for device and incident sheets.
- Apply conditional formatting from the same persisted thresholds shown in the
  HTML detail.
- Include a Methodology sheet containing formulas, coverage rules, timezone,
  scope, generator version, and report ID.
- Add workbook tests that reopen the generated file and assert sheet names,
  typed cells, formulas, filters, and metadata.

### 8. Test and roll out safely

Required automated coverage:

- Unit tests for time weighting, coverage, incidents, percentiles, ISO weeks,
  comparisons, and workbook typing.
- Database tests for visibility, panel-only shares, duplicate target aliases,
  claim locking, cancellation, and job-state transitions.
- API tests with owner, admin, full-share, panel-share, and denied users.
- Frontend tests for builder validation, preview, progress, retry, cancellation,
  partial reports, and RTL layout.
- End-to-end tests proving two concurrent reruns create distinct artifacts and
  two users cannot list or download each other's jobs.

Rollout order:

1. Ship corrected aggregates and compare old/new results internally.
2. Enable new jobs for admins behind a feature flag.
3. Backfill a bounded recent period and validate representative devices.
4. Enable regular users after visibility tests pass.
5. Remove filesystem listing and the legacy synchronous generator after an
   agreed compatibility window.

## Delivery Plan

### Phase 0: Correctness

- Replace sample-count rollups with time-weighted aggregation and no-data time.
- Fix ISO week-year validation.
- Add rollup backfill and coverage tests.
- Define authoritative metric formulas.

### Phase 1: Secure report jobs

- Add job/artifact tables and scoped queries.
- Move generation to a worker.
- Add cancellation, atomic files, unique IDs, and ownership.
- Replace filesystem discovery with database-backed listing.

### Phase 2: Useful weekly and availability reports

- Add the builder, preview, library, and HTML detail.
- Add hierarchy, incidents, quality, loss, jitter, percentiles, and confidence.
- Reuse Network Summary analysis where appropriate.

### Phase 3: Handover, incident, and scheduled reports

- Add shift and incident templates.
- Add previous-period comparisons and shared-cause grouping.
- Add schedules, retention policy, and delivery integrations.

## Acceptance Criteria

- Two users see and generate only data they are allowed to access.
- A shared panel report contains only that panel.
- Availability is time-weighted and tested against adaptive probe intervals.
- Missing data is reported separately and cannot improve availability.
- Current periods are clearly marked partial.
- Invalid ISO week 53 values are rejected.
- Cancelling a job stops database and rendering work.
- Concurrent reruns cannot overwrite each other.
- The web summary and workbook use the same persisted analysis result.
- A technician can identify the worst device, longest outage, likely shared
  cause, recovery status, and data confidence without reading raw rows.
