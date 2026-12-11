package reports

import (
	"testing"
	"time"
)

// TestReportingWeekNumber verifies the Sunday-based week-of-year numbering used
// in report titles. Mirrors the frontend reportingWeekNumber test values.
func TestReportingWeekNumber(t *testing.T) {
	mk := func(s string) time.Time {
		tm, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatalf("parse %s: %v", s, err)
		}
		return tm // UTC
	}

	if got := ReportingWeekNumber(mk("2026-01-01")); got != 1 { // Thursday → week 1
		t.Errorf("2026-01-01 week = %d, want 1", got)
	}
	if got := ReportingWeekNumber(mk("2026-01-03")); got != 1 { // Saturday, same week
		t.Errorf("2026-01-03 week = %d, want 1", got)
	}
	if got := ReportingWeekNumber(mk("2026-01-04")); got != 2 { // next Sunday
		t.Errorf("2026-01-04 week = %d, want 2", got)
	}

	sun := ReportingWeekNumber(mk("2026-06-07")) // a Sunday
	if got := ReportingWeekNumber(mk("2026-06-13")); got != sun {
		t.Errorf("2026-06-13 week = %d, want %d (same week)", got, sun)
	}
	if got := ReportingWeekNumber(mk("2026-06-14")); got != sun+1 {
		t.Errorf("2026-06-14 week = %d, want %d (next week)", got, sun+1)
	}
}
