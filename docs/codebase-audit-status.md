# Codebase Audit Status

Date reviewed: 2026-06-10

Source audit: `C:\Users\OfekH\Downloads\codebase-audit.md`

All nine findings from the source audit are implemented and verified.

## Summary

| Classification | Count |
|---|---:|
| Fully done | 9 |
| Not fully done | 0 |
| Still untouched | 0 |

## Completed Findings

### 1. Shared dashboards receive authorized WebSocket updates

- WebSocket subscriptions use the same share lookup as REST at
  [`backend/internal/ws/ws.go:481`](../backend/internal/ws/ws.go#L481).
- Panel-level shares retain their allowed panel IDs in the subscription, so a
  shared user does not receive updates for hidden panels.

### 2. Target updates are broadcast with the correct device context

- Target status and alert broadcasts are now emitted once per concrete device,
  dashboard, and panel at
  [`backend/internal/ws/ws.go:343`](../backend/internal/ws/ws.go#L343) and
  [`backend/internal/ws/ws.go:369`](../backend/internal/ws/ws.go#L369).
- This prevents one device's metadata from being reused across every dashboard
  containing the same target.

### 3. Quality capping defaults to enabled

- `cap_quality_by_status` is optional and resolves omitted values to `true` in
  [`backend/internal/config/config.go:183`](../backend/internal/config/config.go#L183).
- Explicit `false` remains supported, and configuration tests cover omitted,
  enabled, disabled, and override behavior.

### 4. Reporting weeks no longer use ambiguous ISO year/week input

- The report API accepts an explicit Sunday `YYYY-MM-DD` at
  [`backend/internal/api/report_handlers.go:83`](../backend/internal/api/report_handlers.go#L83).
- Frontend and backend tests cover New Year, leap-year, and DST boundaries.

### 5. Air-gap bundles use the embedded migration source

- [`scripts/build.ps1:57`](../scripts/build.ps1#L57) copies migrations only from
  `backend/internal/db/migrations`.
- The build compares ordered source and bundle filenames and fails on any
  mismatch.
- The stale `backend/migrations` source was removed. The verified bundle
  contains migrations `001` through `016`.

### 6. Admin no-op writes return errors

- Approval, deletion, promotion, rejection, and password-reset denial inspect
  affected rows in
  [`backend/internal/db/users.go:138`](../backend/internal/db/users.go#L138) and
  [`backend/internal/db/password_reset.go:87`](../backend/internal/db/password_reset.go#L87).
- Registration rejection records history and deletes the pending account in
  one transaction.
- Concurrency tests prove only one conflicting admin action succeeds.

### 7. Blank usernames are rejected and constrained

- Registration trims and rejects blank usernames in
  [`backend/internal/api/auth_handlers.go:31`](../backend/internal/api/auth_handlers.go#L31).
- The database layer also rejects them, and migration
  `016_users_username_not_blank.sql` adds the schema constraint.

### 8. Report generation honors request cancellation

- The handler passes `c.Request.Context()` into report generation at
  [`backend/internal/api/report_handlers.go:51`](../backend/internal/api/report_handlers.go#L51).
- Database reads and workbook loops check that context in
  [`backend/internal/rollup/report.go:37`](../backend/internal/rollup/report.go#L37).
- Reports are written to a temporary workbook at
  [`backend/internal/rollup/report.go:281`](../backend/internal/rollup/report.go#L281)
  and published only after cancellation checks pass.
- Cancellation tests verify an in-flight query stops and later stages do not
  run.

### 9. Dev scripts are portable and process-scoped

- `scripts/start-backend.ps1` derives paths from `$PSScriptRoot`.
- Startup writes validated process metadata through
  [`scripts/dev-process.ps1:13`](../scripts/dev-process.ps1#L13).
- [`stop-dev.ps1:16`](../stop-dev.ps1#L16) stops only recorded process trees
  after matching PID, executable, command line, workspace, and creation time.
  It never falls back to terminating every `node` or `pinger` process.
- The process-isolation smoke test confirms an unrelated Node process remains
  running.

## Verification Performed

- `go test ./...` passed in `backend`.
- `go vet ./...` passed in `backend`.
- `npm test` passed in `frontend`: 5 files, 50 tests.
- `npm run build` passed in `frontend`.
- All changed PowerShell scripts passed parser validation.
- `scripts/test-dev-process-isolation.ps1` passed.
- An air-gap bundle build passed and copied the exact ordered set of all 16
  embedded migrations.
