package domain

import (
	"testing"
	"time"
)

func mkDate(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 15, 4, 5, 0, time.UTC) // arbitrary time-of-day, must not affect the result
}

func TestStartOfSundayWeek(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   time.Time
		want string // YYYY-MM-DD of the expected Sunday
	}{
		{"a Sunday maps to itself", mkDate(2026, 7, 12), "2026-07-12"},
		{"a Monday maps to the preceding Sunday", mkDate(2026, 7, 13), "2026-07-12"},
		{"a Saturday maps to the Sunday six days earlier", mkDate(2026, 7, 18), "2026-07-12"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := StartOfSundayWeek(tc.in).Format("2006-01-02")
			if got != tc.want {
				t.Errorf("StartOfSundayWeek(%s) = %s, want %s", tc.in.Format("2006-01-02"), got, tc.want)
			}
		})
	}
}

// TestSundayWeekBoundsStableAcrossYearBoundary is the case that motivated
// naming ping_history partitions by explicit Sunday date rather than by a
// week-of-year number (see partitions.go): in 2028, Jan 1 falls on a
// Saturday, so the Sunday-Saturday week containing it runs Sun 2027-12-26 to
// Sat 2028-01-01 - a single physical week straddling two calendar years.
// SundayWeekBounds must return the identical (start, dateKey) pair no matter
// which day of that week is passed in.
func TestSundayWeekBoundsStableAcrossYearBoundary(t *testing.T) {
	t.Parallel()

	const wantStart = "2027-12-26"
	const wantKey = "20271226"

	days := []time.Time{
		mkDate(2027, 12, 26), // Sunday - first day of the week
		mkDate(2027, 12, 29), // Wednesday - mid-week, still in the old year
		mkDate(2027, 12, 31), // last day of 2027
		mkDate(2028, 1, 1),   // Saturday - last day of the week, new year
	}
	for _, d := range days {
		start, key := SundayWeekBounds(d)
		if got := start.Format("2006-01-02"); got != wantStart {
			t.Errorf("SundayWeekBounds(%s) start = %s, want %s", d.Format("2006-01-02"), got, wantStart)
		}
		if key != wantKey {
			t.Errorf("SundayWeekBounds(%s) dateKey = %s, want %s", d.Format("2006-01-02"), key, wantKey)
		}
	}
}

func TestSundayWeekBoundsWithinOrdinaryWeek(t *testing.T) {
	t.Parallel()

	start, key := SundayWeekBounds(mkDate(2026, 7, 15)) // a Wednesday
	if got := start.Format("2006-01-02"); got != "2026-07-12" {
		t.Errorf("start = %s, want 2026-07-12", got)
	}
	if key != "20260712" {
		t.Errorf("dateKey = %s, want 20260712", key)
	}
}

func TestStartOfSundayWeekPreservesLocation(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Skipf("Asia/Jerusalem tzdata unavailable: %v", err)
	}
	in := time.Date(2026, 7, 15, 23, 30, 0, 0, loc)
	got := StartOfSundayWeek(in)
	if got.Location().String() != loc.String() {
		t.Errorf("location = %s, want %s", got.Location(), loc)
	}
	if got.Hour() != 0 || got.Minute() != 0 || got.Second() != 0 {
		t.Errorf("expected midnight, got %s", got.Format(time.RFC3339))
	}
}
