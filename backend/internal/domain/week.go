package domain

import "time"

// StartOfSundayWeek returns midnight on the Sunday that starts t's week
// (Israel's calendar convention: weeks run Sunday->Saturday), in t's own
// location. DST-safe via AddDate. This is the single canonical definition of
// "start of week" for the whole project - never use ISO 8601 (Monday-start)
// week semantics anywhere in this codebase.
func StartOfSundayWeek(t time.Time) time.Time {
	wd := int(t.Weekday()) // time.Sunday == 0
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	return d.AddDate(0, 0, -wd)
}

// SundayWeekBounds returns the Sunday that starts t's week and a stable
// YYYYMMDD date key for that Sunday. The key is derived from the week's own
// start date rather than from t directly, so every t within the same
// physical Sunday-Saturday week (including across a Dec 31/Jan 1 boundary)
// produces the identical key - unlike a week-number scheme (e.g. ISO week or
// this package's own ReportingWeekNumber-style helpers used for report
// display labels), a date key needs no "which year does this week belong to"
// decision at all, so it has no year-boundary ambiguity to get right.
func SundayWeekBounds(t time.Time) (start time.Time, dateKey string) {
	start = StartOfSundayWeek(t)
	return start, start.Format("20060102")
}
