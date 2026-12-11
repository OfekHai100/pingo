# Pingo Pinger — Project Conventions

## Israel's calendar conventions — mandatory, no exceptions

This project is built for use in Israel. Everywhere in this codebase — backend, frontend, database, docs, tests — the following conventions apply unconditionally:

- **Weeks run Sunday → Saturday.** Never use ISO 8601 (Monday-start) week semantics anywhere. This includes date-range partitioning, "this week"/"last week" calculations, week-of-year numbering, and weekly report periods.
- **Dates are day/month/year.**
- **Time is 24-hour, `HH:MM`.** Never introduce AM/PM formatting or parsing.

### Canonical helpers — use these, don't reimplement

- **Backend (Go):** `internal/domain/week.go` — `domain.StartOfSundayWeek(t time.Time) time.Time` and `domain.SundayWeekBounds(t time.Time) (start time.Time, dateKey string)`. Both `internal/db` and `internal/reports` already import `internal/domain`, so this is always reachable without a new dependency.
- **Frontend (Vue/JS):** `frontend/src/utils/reportingWeek.js` — `currentReportingSunday()`, `reportingWeekSaturday()`, `reportingWeekNumber()`, `addReportingDays()`. Asia/Jerusalem-locked via the `Intl` API, so results are correct regardless of the user's own browser timezone.
- **Raw SQL:** Postgres's `EXTRACT(DOW FROM ...)` already returns `0=Sunday .. 6=Saturday` — this is naturally compatible with the Sunday-Saturday convention, no adjustment needed. See `internal/db/logs.go`'s `week_start` CTE for the canonical Sunday-start SQL pattern (`date_trunc('day', now()) - (EXTRACT(DOW FROM now())::INT * INTERVAL '1 day')`).

### Why this matters

`internal/db/partitions.go` used to partition `ping_history` by ISO 8601 week (`t.ISOWeek()`, Monday-Sunday) while the rest of the app (`internal/reports`, `internal/db/logs.go`'s `SinceSunday` stat, the frontend) already used Sunday-Saturday — a real, silent inconsistency. It was fixed by renaming partitions to an explicit Sunday-date key (`ping_history_YYYYMMDD`) and migrating existing live data (`internal/db/partitions_migrate.go`, `MigrateISOWeekPartitions`). Don't reintroduce ISO/Monday-start week logic anywhere — if you need "start of week," call the canonical helper above instead of writing new date arithmetic.
