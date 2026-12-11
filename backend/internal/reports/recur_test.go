package reports

import (
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

// mustLoadLoc panics on bad timezone (test helper only).
func mustLoadLoc(tz string) *time.Location {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		panic(err)
	}
	return loc
}

// localTime builds a time in the given location.
func localTime(loc *time.Location, year int, month time.Month, day, hour, min int) time.Time {
	return time.Date(year, month, day, hour, min, 0, 0, loc)
}

// ── ComputePeriod ─────────────────────────────────────────────────────────────

func TestComputePeriod_Daily_NormalDay(t *testing.T) {
	loc := mustLoadLoc("Asia/Jerusalem")
	now := localTime(loc, 2026, time.June, 16, 10, 0) // Tuesday 10:00
	start, end, err := ComputePeriod(domain.RecurPeriodDaily, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := localTime(loc, 2026, time.June, 15, 0, 0)
	wantEnd := time.Date(2026, time.June, 15, 23, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Daily_DST_SpringForward(t *testing.T) {
	// Israel spring-forward 2026: clocks jump from 02:00 → 03:00 on 2026-03-27.
	// The day 2026-03-27 is 23 hours long.
	loc := mustLoadLoc("Asia/Jerusalem")
	now := localTime(loc, 2026, time.March, 28, 10, 0) // day after spring-forward
	start, end, err := ComputePeriod(domain.RecurPeriodDaily, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := localTime(loc, 2026, time.March, 27, 0, 0)
	// End should be 2026-03-27 23:59:59 local (only 23 hours in that day).
	wantEnd := time.Date(2026, time.March, 27, 23, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("DST spring: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("DST spring: end: got %v want %v", end, wantEnd)
	}
	// The day is shorter — duration should be < 24h.
	dur := end.Sub(start)
	if dur >= 24*time.Hour {
		t.Errorf("DST spring: day duration %v should be < 24h", dur)
	}
}

func TestComputePeriod_Weekly_FromWednesday(t *testing.T) {
	loc := mustLoadLoc("Asia/Jerusalem")
	// Wednesday 2026-06-17 → last week was Sun 2026-06-07 – Sat 2026-06-13.
	now := localTime(loc, 2026, time.June, 17, 10, 0)
	start, end, err := ComputePeriod(domain.RecurPeriodWeeklySunday, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := localTime(loc, 2026, time.June, 7, 0, 0)
	wantEnd := time.Date(2026, time.June, 13, 23, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("weekly from Wed: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("weekly from Wed: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Weekly_FromSunday(t *testing.T) {
	loc := mustLoadLoc("Asia/Jerusalem")
	// Sunday 2026-06-14: the most recently completed week was Sun 06-07–Sat 06-13.
	now := localTime(loc, 2026, time.June, 14, 10, 0)
	start, end, err := ComputePeriod(domain.RecurPeriodWeeklySunday, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := localTime(loc, 2026, time.June, 7, 0, 0)
	wantEnd := time.Date(2026, time.June, 13, 23, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("weekly from Sun: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("weekly from Sun: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Weekly_PeriodIsSevenDays(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// For any weekday, end-start should be exactly 7 days minus one nanosecond.
	for dow := 0; dow <= 6; dow++ {
		// Pick a known date for each weekday (2026-06-14 is Sunday)
		d := time.Date(2026, time.June, 14+dow, 10, 0, 0, 0, loc)
		start, end, err := ComputePeriod(domain.RecurPeriodWeeklySunday, loc, d)
		if err != nil {
			t.Fatalf("dow %d: %v", dow, err)
		}
		dur := end.Sub(start)
		want := 7*24*time.Hour - time.Nanosecond
		if dur != want {
			t.Errorf("dow %d: duration %v want %v", dow, dur, want)
		}
	}
}

func TestComputePeriod_Monthly_June(t *testing.T) {
	loc := mustLoadLoc("UTC")
	now := time.Date(2026, time.June, 15, 10, 0, 0, 0, loc)
	start, end, err := ComputePeriod(domain.RecurPeriodMonthly, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, time.May, 1, 0, 0, 0, 0, loc)
	wantEnd := time.Date(2026, time.May, 31, 23, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("monthly May: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("monthly May: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Monthly_February_LeapYear(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 2028 is a leap year; February has 29 days.
	now := time.Date(2028, time.March, 1, 0, 0, 0, 0, loc)
	_, end, err := ComputePeriod(domain.RecurPeriodMonthly, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantEnd := time.Date(2028, time.February, 29, 23, 59, 59, 999_999_999, loc)
	if !end.Equal(wantEnd) {
		t.Errorf("leap Feb: end: got %v want %v", end, wantEnd)
	}
}

// Shift boundaries match this app's day/night shift definition (see
// NetworkSummary.vue): day 09:00–21:00, night 21:00–09:00.

func TestComputePeriod_Shift12h_BeforeMorningBoundary(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 05:00 → still inside last night's shift; most recently completed is
	// YESTERDAY's day shift (09:00–21:00).
	now := time.Date(2026, time.June, 16, 5, 0, 0, 0, loc)
	start, end, err := ComputePeriod(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, time.June, 15, 9, 0, 0, 0, loc)
	wantEnd := time.Date(2026, time.June, 15, 20, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("before morning: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("before morning: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Shift12h_DuringDayShift(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 14:00 → still inside today's day shift; most recently completed is
	// last night's shift (yesterday 21:00 → today 09:00).
	now := time.Date(2026, time.June, 16, 14, 0, 0, 0, loc)
	start, end, err := ComputePeriod(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, time.June, 15, 21, 0, 0, 0, loc)
	wantEnd := time.Date(2026, time.June, 16, 8, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("during day shift: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("during day shift: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_Shift12h_DuringNightShift(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 23:00 → still inside tonight's shift; most recently completed is
	// today's day shift (09:00–21:00).
	now := time.Date(2026, time.June, 16, 23, 0, 0, 0, loc)
	start, end, err := ComputePeriod(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, time.June, 16, 9, 0, 0, 0, loc)
	wantEnd := time.Date(2026, time.June, 16, 20, 59, 59, 999_999_999, loc)
	if !start.Equal(wantStart) {
		t.Errorf("during night shift: start: got %v want %v", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("during night shift: end: got %v want %v", end, wantEnd)
	}
}

func TestComputePeriod_UnknownPeriod(t *testing.T) {
	_, _, err := ComputePeriod("bogus", time.UTC, time.Now())
	if err == nil {
		t.Fatal("expected error for unknown recur period")
	}
}

// ── NextRunTime ───────────────────────────────────────────────────────────────

func TestNextRunTime_Daily(t *testing.T) {
	loc := mustLoadLoc("UTC")
	now := time.Date(2026, time.June, 16, 10, 0, 0, 0, loc) // Tuesday
	next, err := NextRunTime(domain.RecurPeriodDaily, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 17, 0, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("daily next: got %v want %v", next, want)
	}
}

func TestNextRunTime_Weekly_FromWednesday(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// Wednesday 2026-06-17: next Monday is 2026-06-22.
	now := time.Date(2026, time.June, 17, 10, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodWeeklySunday, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 22, 0, 1, 0, 0, loc) // Monday
	if !next.Equal(want) {
		t.Errorf("weekly Wed: got %v want %v", next, want)
	}
}

func TestNextRunTime_Weekly_FromMonday(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// Monday 2026-06-22: next Monday is 2026-06-29.
	now := time.Date(2026, time.June, 22, 10, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodWeeklySunday, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 29, 0, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("weekly Mon: got %v want %v", next, want)
	}
}

func TestNextRunTime_Shift12h_BeforeMorningBoundary(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 03:00: next boundary is 09:00 today, so next run = 09:01 today.
	now := time.Date(2026, time.June, 16, 3, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 16, 9, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("before morning: got %v want %v", next, want)
	}
}

func TestNextRunTime_Shift12h_DuringDayShift(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 14:00: next boundary is 21:00 today, so next run = 21:01 today.
	now := time.Date(2026, time.June, 16, 14, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 16, 21, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("during day shift: got %v want %v", next, want)
	}
}

func TestNextRunTime_Shift12h_DuringNightShift_WrapsToNextDay(t *testing.T) {
	loc := mustLoadLoc("UTC")
	// 23:00: next boundary is 09:00 tomorrow, so next run = 09:01 tomorrow.
	now := time.Date(2026, time.June, 16, 23, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodShift12h, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.June, 17, 9, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("during night shift: got %v want %v", next, want)
	}
}

func TestNextRunTime_Monthly(t *testing.T) {
	loc := mustLoadLoc("UTC")
	now := time.Date(2026, time.June, 15, 10, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodMonthly, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.July, 1, 0, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("monthly: got %v want %v", next, want)
	}
}

func TestNextRunTime_Monthly_YearBoundary(t *testing.T) {
	loc := mustLoadLoc("UTC")
	now := time.Date(2026, time.December, 15, 10, 0, 0, 0, loc)
	next, err := NextRunTime(domain.RecurPeriodMonthly, loc, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2027, time.January, 1, 0, 1, 0, 0, loc)
	if !next.Equal(want) {
		t.Errorf("monthly year boundary: got %v want %v", next, want)
	}
}

func TestNextRunTime_IsAlwaysInFuture(t *testing.T) {
	loc := mustLoadLoc("Asia/Jerusalem")
	now := time.Now().In(loc)
	for _, recur := range []domain.RecurPeriod{
		domain.RecurPeriodShift12h,
		domain.RecurPeriodDaily,
		domain.RecurPeriodWeeklySunday,
		domain.RecurPeriodMonthly,
	} {
		next, err := NextRunTime(recur, loc, now)
		if err != nil {
			t.Errorf("%s: %v", recur, err)
			continue
		}
		if !next.After(now) {
			t.Errorf("%s: next=%v is not after now=%v", recur, next, now)
		}
	}
}

func TestNextRunTime_UnknownPeriod(t *testing.T) {
	_, err := NextRunTime("bogus", time.UTC, time.Now())
	if err == nil {
		t.Fatal("expected error for unknown recur period")
	}
}

// ── DefaultTypeForRecur ───────────────────────────────────────────────────────

func TestDefaultTypeForRecur(t *testing.T) {
	cases := []struct {
		recur domain.RecurPeriod
		want  string
	}{
		{domain.RecurPeriodDaily, TypeDaily},
		{domain.RecurPeriodWeeklySunday, TypeWeekly},
		{domain.RecurPeriodMonthly, TypeMonthly},
		// shift_12h has no matching granularity — falls back to custom so the
		// report is labelled with its full start–end timestamp rather than a
		// misleading single date.
		{domain.RecurPeriodShift12h, TypeCustom},
		{"bogus", TypeCustom},
	}
	for _, c := range cases {
		if got := DefaultTypeForRecur(c.recur); got != c.want {
			t.Errorf("DefaultTypeForRecur(%q) = %q, want %q", c.recur, got, c.want)
		}
	}
}

// Every type DefaultTypeForRecur can produce must itself pass validation —
// otherwise a schedule created without an explicit type would be rejected by
// its own auto-derived value.
func TestDefaultTypeForRecur_AlwaysValid(t *testing.T) {
	for _, recur := range []domain.RecurPeriod{
		domain.RecurPeriodShift12h,
		domain.RecurPeriodDaily,
		domain.RecurPeriodWeeklySunday,
		domain.RecurPeriodMonthly,
	} {
		typ := DefaultTypeForRecur(recur)
		if !ValidReportTypes[typ] {
			t.Errorf("DefaultTypeForRecur(%q) = %q, which is not in ValidReportTypes", recur, typ)
		}
	}
}
