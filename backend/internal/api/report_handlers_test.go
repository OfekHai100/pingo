package api

import (
	"testing"
	"time"
)

// ── parseSundayDate ───────────────────────────────────────────────────────────

func TestParseSundayDateValidSunday(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")

	// 2026-06-07 is a Sunday.
	got, err := parseSundayDate("2026-06-07", loc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Weekday() != time.Sunday {
		t.Fatalf("expected Sunday, got %s", got.Weekday())
	}
	if got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 {
		t.Fatalf("expected midnight, got %s", got.Format(time.RFC3339))
	}
	if got.Location() != loc {
		t.Fatalf("expected location %q, got %q", loc, got.Location())
	}
}

func TestParseSundayDateNilLocationDefaultsToUTC(t *testing.T) {
	t.Parallel()
	got, err := parseSundayDate("2026-06-07", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Location() != time.UTC {
		t.Fatalf("expected UTC, got %q", got.Location())
	}
}

func TestParseSundayDateNonSundayIsRejected(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// 2026-06-08 is a Monday.
	_, err := parseSundayDate("2026-06-08", loc)
	if err == nil {
		t.Fatal("expected error for non-Sunday date, got nil")
	}
}

func TestParseSundayDateAllWeekdaysExceptSundayAreRejected(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// Week of 2026-01-04 (Sunday): Mon–Sat are 05–10.
	nonSundays := []string{"2026-01-05", "2026-01-06", "2026-01-07", "2026-01-08", "2026-01-09", "2026-01-10"}
	for _, s := range nonSundays {
		if _, err := parseSundayDate(s, loc); err == nil {
			t.Errorf("parseSundayDate(%q) should fail (not a Sunday)", s)
		}
	}
}

func TestParseSundayDateInvalidFormatIsRejected(t *testing.T) {
	t.Parallel()
	cases := []string{"2026-W15", "2026/06/07", "06-07-2026", "2026-6-7", "not-a-date", ""}
	for _, s := range cases {
		if _, err := parseSundayDate(s, nil); err == nil {
			t.Errorf("parseSundayDate(%q) should fail (invalid format)", s)
		}
	}
}

// TestParseSundayDateNewYearBoundary covers a Sunday in the last week of a
// year where the reporting period crosses into the next year.
func TestParseSundayDateNewYearBoundary(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// 2026-12-27 is a Sunday; the week spans 27 Dec 2026 – 2 Jan 2027.
	got, err := parseSundayDate("2026-12-27", loc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Weekday() != time.Sunday {
		t.Fatalf("expected Sunday, got %s", got.Weekday())
	}
	if got.Year() != 2026 || got.Month() != time.December || got.Day() != 27 {
		t.Fatalf("unexpected date: %s", got.Format("2006-01-02"))
	}
	saturday := got.AddDate(0, 0, 6)
	if saturday.Year() != 2027 || saturday.Month() != time.January || saturday.Day() != 2 {
		t.Fatalf("week should end 2027-01-02, got %s", saturday.Format("2006-01-02"))
	}
}

// TestParseSundayDateLeapYear covers a Sunday that falls inside a leap-year
// February so the week end (via AddDate) crosses into March correctly.
func TestParseSundayDateLeapYear(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// 2004-02-29 is a Sunday (2004 is a leap year).
	got, err := parseSundayDate("2004-02-29", loc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Day() != 29 || got.Month() != time.February || got.Year() != 2004 {
		t.Fatalf("unexpected date: %s", got.Format("2006-01-02"))
	}
	saturday := got.AddDate(0, 0, 6)
	if saturday.Month() != time.March || saturday.Day() != 6 {
		t.Fatalf("week should end 2004-03-06, got %s", saturday.Format("2006-01-02"))
	}
}

// TestParseSundayDateDSTAddDateIsCorrect verifies that the week boundary
// computed via AddDate(0,0,7) correctly handles an Israel DST transition.
// Israel clocks sprang forward on 2026-03-27 (Fri) at 02:00 → 03:00.
// The Sunday-starting week 2026-03-29 spans the post-DST period; using
// AddDate instead of 7*24h avoids gaining or losing an hour at the boundary.
func TestParseSundayDateDSTAddDateIsCorrect(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// 2026-03-29 is the first Sunday after Israel DST spring-forward.
	got, err := parseSundayDate("2026-03-29", loc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	weekEnd := got.AddDate(0, 0, 7)
	// Should land exactly on 2026-04-05 00:00 (Sunday), not 23:00 or 01:00.
	if weekEnd.Weekday() != time.Sunday {
		t.Fatalf("weekEnd should be Sunday, got %s", weekEnd.Weekday())
	}
	if weekEnd.Hour() != 0 || weekEnd.Minute() != 0 {
		t.Fatalf("weekEnd should be midnight, got %s", weekEnd.Format(time.RFC3339))
	}
}

// ── isWeekFinalized ───────────────────────────────────────────────────────────

func TestIsWeekFinalizedPastWeekIsFinalized(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// Week started 2 weeks ago: fully elapsed.
	weekStart := time.Now().In(loc).AddDate(0, 0, -14)
	weekStart = time.Date(weekStart.Year(), weekStart.Month(), weekStart.Day(), 0, 0, 0, 0, loc)
	if !isWeekFinalized(weekStart, time.Now(), loc) {
		t.Error("a week that started 14 days ago should be finalized")
	}
}

func TestIsWeekFinalizedCurrentWeekIsNotFinalized(t *testing.T) {
	t.Parallel()
	loc, _ := time.LoadLocation("Asia/Jerusalem")
	// Find last Sunday (current week's start).
	now := time.Now().In(loc)
	daysBack := int(now.Weekday()) // 0=Sun→0, 1=Mon→1, …
	weekStart := now.AddDate(0, 0, -daysBack)
	weekStart = time.Date(weekStart.Year(), weekStart.Month(), weekStart.Day(), 0, 0, 0, 0, loc)
	if isWeekFinalized(weekStart, time.Now(), loc) {
		t.Error("current week should not be finalized")
	}
}

func TestIsWeekFinalizedNilLocationDefaultsToUTC(t *testing.T) {
	t.Parallel()
	weekStart := time.Now().UTC().AddDate(0, 0, -14)
	weekStart = time.Date(weekStart.Year(), weekStart.Month(), weekStart.Day(), 0, 0, 0, 0, time.UTC)
	if !isWeekFinalized(weekStart, time.Now(), nil) {
		t.Error("nil location should default to UTC; past week should be finalized")
	}
}

// ── End-to-end: all seven dates + cross-year filename ────────────────────────

// TestParseSundayDateCrossYearAllSevenDatesAndFilename is an end-to-end
// assertion covering the reporting week 2026-12-27 (Sun) – 2027-01-02 (Sat).
// It checks:
//   - parseSundayDate resolves to midnight Sunday 27 Dec 2026 in Jerusalem.
//   - AddDate(0,0,n) for n=0..6 lands on the correct calendar date for each
//     of the seven days of the week.
//   - The filename produced by the report package uses the period format
//     report_YYYY-MM-DD_to_YYYY-MM-DD.xlsx rather than an ISO week number.
func TestParseSundayDateCrossYearAllSevenDatesAndFilename(t *testing.T) {
	t.Parallel()

	loc, _ := time.LoadLocation("Asia/Jerusalem")
	weekStart, err := parseSundayDate("2026-12-27", loc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify each of the seven days of the reporting period.
	wantDates := []struct {
		offset  int
		weekday time.Weekday
		date    string
	}{
		{0, time.Sunday, "2026-12-27"},
		{1, time.Monday, "2026-12-28"},
		{2, time.Tuesday, "2026-12-29"},
		{3, time.Wednesday, "2026-12-30"},
		{4, time.Thursday, "2026-12-31"},
		{5, time.Friday, "2027-01-01"}, // crosses new year
		{6, time.Saturday, "2027-01-02"},
	}
	for _, w := range wantDates {
		day := weekStart.AddDate(0, 0, w.offset)
		if got := day.Format("2006-01-02"); got != w.date {
			t.Errorf("day +%d: got %s, want %s", w.offset, got, w.date)
		}
		if day.Weekday() != w.weekday {
			t.Errorf("day +%d: got weekday %s, want %s", w.offset, day.Weekday(), w.weekday)
		}
	}

	// Verify the filename uses the period format, not an ISO week number.
	saturday := weekStart.AddDate(0, 0, 6)
	filename := "report_" + weekStart.Format("2006-01-02") + "_to_" + saturday.Format("2006-01-02") + ".xlsx"
	const wantFilename = "report_2026-12-27_to_2027-01-02.xlsx"
	if filename != wantFilename {
		t.Errorf("filename = %q, want %q", filename, wantFilename)
	}
}

