package reports

import (
	"fmt"
	"time"

	"pinger/backend/internal/domain"
)

// ComputePeriod returns the start and end of the most recently elapsed
// period for the given recurrence type, relative to now in loc.
//
// All arithmetic uses calendar-day and clock-hour steps so DST transitions
// are handled correctly: a spring-forward day has 23 hours, a fall-back day
// has 25 hours, and both produce correct boundaries.
func ComputePeriod(recur domain.RecurPeriod, loc *time.Location, now time.Time) (start, end time.Time, err error) {
	if loc == nil {
		loc = time.UTC
	}
	n := now.In(loc)

	switch recur {
	case domain.RecurPeriodShift12h:
		// Operational shifts in the schedule's timezone (matches the day/night
		// shift definition used elsewhere in the app, e.g. NetworkSummary.vue):
		//   day:   09:00 – 20:59:59.999999999
		//   night: 21:00 – 08:59:59.999999999 (crosses midnight)
		// We return the shift that most recently completed before now — i.e.
		// the one *before* whichever shift is currently in progress.
		today9 := time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, loc)
		today21 := time.Date(n.Year(), n.Month(), n.Day(), 21, 0, 0, 0, loc)
		yesterday := n.AddDate(0, 0, -1)
		yesterday9 := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 9, 0, 0, 0, loc)
		yesterday21 := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 21, 0, 0, 0, loc)

		switch {
		case n.Before(today9):
			// Still inside last night's shift — most recently completed is
			// yesterday's day shift.
			start = yesterday9
			end = yesterday21.Add(-time.Nanosecond)
		case n.Before(today21):
			// Still inside today's day shift — most recently completed is
			// last night's shift.
			start = yesterday21
			end = today9.Add(-time.Nanosecond)
		default:
			// Still inside tonight's shift — most recently completed is
			// today's day shift.
			start = today9
			end = today21.Add(-time.Nanosecond)
		}

	case domain.RecurPeriodDaily:
		y := n.AddDate(0, 0, -1)
		start = time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, loc)
		end = time.Date(y.Year(), y.Month(), y.Day(), 23, 59, 59, 999_999_999, loc)

	case domain.RecurPeriodWeeklySunday:
		// Find the most recently completed Saturday in loc.
		// Go weekday: Sun=0, Mon=1, …, Sat=6.
		// Days since last Saturday = (weekday - 6 + 7) % 7.
		// When today IS Saturday (result 0) we want the one 7 days back (previous week).
		weekday := int(n.Weekday())
		daysToLastSat := (weekday - 6 + 7) % 7
		if daysToLastSat == 0 {
			daysToLastSat = 7
		}
		sat := n.AddDate(0, 0, -daysToLastSat)
		sun := sat.AddDate(0, 0, -6)
		start = time.Date(sun.Year(), sun.Month(), sun.Day(), 0, 0, 0, 0, loc)
		end = time.Date(sat.Year(), sat.Month(), sat.Day(), 23, 59, 59, 999_999_999, loc)

	case domain.RecurPeriodMonthly:
		firstOfThisMonth := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc)
		lastOfLastMonth := firstOfThisMonth.Add(-time.Nanosecond)
		start = time.Date(lastOfLastMonth.Year(), lastOfLastMonth.Month(), 1, 0, 0, 0, 0, loc)
		end = time.Date(lastOfLastMonth.Year(), lastOfLastMonth.Month(), lastOfLastMonth.Day(), 23, 59, 59, 999_999_999, loc)

	default:
		err = fmt.Errorf("unknown recur_period %q", recur)
	}
	return
}

// DefaultTypeForRecur maps a schedule's recurrence to the report "type" (i.e.
// labelling/breakdown granularity, see the Type* constants) its generated
// jobs should use when the caller doesn't specify one explicitly. shift_12h
// has no matching granularity, so it falls back to TypeCustom, which labels
// the report with its full start–end timestamp rather than a single date.
func DefaultTypeForRecur(recur domain.RecurPeriod) string {
	switch recur {
	case domain.RecurPeriodDaily:
		return TypeDaily
	case domain.RecurPeriodWeeklySunday:
		return TypeWeekly
	case domain.RecurPeriodMonthly:
		return TypeMonthly
	default:
		return TypeCustom
	}
}

// NextRunTime returns the next future time at which a schedule with the given
// recurrence should fire, relative to now in loc.
//
// Missed runs (next_run_at already in the past) are handled by the scheduler:
// it fires exactly once for the most recent period and calls NextRunTime(now)
// to advance, never backfilling multiple missed periods.
func NextRunTime(recur domain.RecurPeriod, loc *time.Location, now time.Time) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	n := now.In(loc)

	switch recur {
	case domain.RecurPeriodShift12h:
		// Next shift boundary (09:00 or 21:00) + 1 minute.
		today9 := time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, loc)
		today21 := time.Date(n.Year(), n.Month(), n.Day(), 21, 0, 0, 0, loc)
		switch {
		case n.Before(today9):
			return time.Date(n.Year(), n.Month(), n.Day(), 9, 1, 0, 0, loc), nil
		case n.Before(today21):
			return time.Date(n.Year(), n.Month(), n.Day(), 21, 1, 0, 0, loc), nil
		default:
			tomorrow := n.AddDate(0, 0, 1)
			return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 9, 1, 0, 0, loc), nil
		}

	case domain.RecurPeriodDaily:
		tomorrow := n.AddDate(0, 0, 1)
		return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 1, 0, 0, loc), nil

	case domain.RecurPeriodWeeklySunday:
		// Fire on Monday 00:01 after the completed Sun–Sat week.
		weekday := int(n.Weekday()) // 0=Sun…6=Sat
		daysToNextMon := (8 - weekday) % 7
		if daysToNextMon == 0 {
			daysToNextMon = 7 // already Monday: fire next Monday
		}
		next := n.AddDate(0, 0, daysToNextMon)
		return time.Date(next.Year(), next.Month(), next.Day(), 0, 1, 0, 0, loc), nil

	case domain.RecurPeriodMonthly:
		// 1st of next month 00:01.
		return time.Date(n.Year(), n.Month()+1, 1, 0, 1, 0, 0, loc), nil

	default:
		return time.Time{}, fmt.Errorf("unknown recur_period %q", recur)
	}
}
