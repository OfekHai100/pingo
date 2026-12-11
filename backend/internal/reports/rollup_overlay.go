package reports

import (
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
)

// civilDate is a timezone-agnostic (Y,M,D) key used to match a rollup row's
// day (a DATE column, decoded by pgx as UTC-labeled midnight but preserving
// the civil date it was originally written with — see db.DailyRollupRow)
// against a report day-bucket's PeriodStart (midnight in the report's own
// Location). This is only a safe match when the rollup job and the report
// share the same named timezone — see AnalysisConfig.RollupLocation.
type civilDate struct {
	Year  int
	Month time.Month
	Day   int
}

func civilDateOf(t time.Time) civilDate {
	y, m, d := t.Date()
	return civilDate{Year: y, Month: m, Day: d}
}

// applyDailyRollupOverlay corrects day-level aggregates for periods where raw
// ping_history has since been thinned by the nightly job (rollup.thinDownHistory
// / thinAllHistory), using the corresponding target_daily_rollup row instead.
// Rollups are guaranteed to never regress below their best-seen coverage (see
// db.UpsertDailyRollupV2's coverage guard), so once a day's raw coverage
// drops below what its rollup already recorded, the rollup is strictly more
// accurate.
//
// A day is overridden only when the rollup's coverage ratio for that civil
// date is strictly higher than what the (possibly-thinned) raw samples
// currently yield — so this can never make a day's numbers worse, and days
// where raw data is still fresher (or no rollup row exists) are returned
// unchanged. anyOverridden reports whether at least one day was corrected, so
// the caller knows whether to also re-derive period-level headline totals
// (see sumDayAggregates) instead of reusing the whole-period raw aggregate.
//
// Only meaningful for whole-day buckets (AnalyzeByDayWithPreSample output,
// used by week/month/custom reports); daily reports break down by hour and
// are never passed through here.
func applyDailyRollupOverlay(dayAggs []analytics.Aggregate, rollupRows []db.DailyRollupRow) (corrected []analytics.Aggregate, anyOverridden bool) {
	if len(rollupRows) == 0 {
		return dayAggs, false
	}

	byDate := make(map[civilDate]db.DailyRollupRow, len(rollupRows))
	for _, r := range rollupRows {
		byDate[civilDateOf(r.Day)] = r
	}

	out := make([]analytics.Aggregate, len(dayAggs))
	for i, da := range dayAggs {
		row, ok := byDate[civilDateOf(da.PeriodStart)]
		if !ok || row.CoverageRatio <= da.CoverageRatio() {
			out[i] = da
			continue
		}
		out[i] = overrideFromRollup(da, row)
		anyOverridden = true
	}
	return out, anyOverridden
}

// overrideFromRollup returns a copy of da with status/quality/observed/
// no-data/sample-count/breach fields replaced by row's values. PeriodStart,
// PeriodEnd, FirstSample, LastSample, and all latency/loss/jitter stats are
// preserved from da — rollups don't store per-day percentile distributions,
// and DayResult (the only consumer of day-level aggregates) doesn't surface
// them anyway.
func overrideFromRollup(da analytics.Aggregate, row db.DailyRollupRow) analytics.Aggregate {
	da.ObservedSeconds = row.ObservedSeconds
	da.NoDataSeconds = row.NoDataSeconds
	da.UpSeconds = row.StatusUpSeconds
	da.DownSeconds = row.StatusDownSeconds
	da.FlickerSeconds = row.StatusFlickeringSeconds
	da.UnknownSeconds = row.StatusUnknownSeconds
	da.GoodSeconds = row.QualityGoodSeconds
	da.DegradedSeconds = row.QualityDegradedSeconds
	da.BadSeconds = row.QualityBadSeconds
	da.SampleCount = row.SampleCount
	da.BreachCount = row.BreachCount
	da.BreachDuration = row.BreachSeconds
	return da
}

// sumDayAggregates derives period-level status/quality/coverage/breach
// totals by summing the (possibly rollup-corrected) day aggregates into a
// single Aggregate covering [periodStart, periodEnd). Only these summed
// fields are meaningful in the result — latency/loss/jitter percentiles
// cannot be correctly derived from a sum of daily aggregates (a true P95
// cannot be reconstructed from daily P95s), so callers must keep using the
// original whole-period raw-sample aggregate for those.
func sumDayAggregates(dayAggs []analytics.Aggregate, periodStart, periodEnd time.Time) analytics.Aggregate {
	sum := analytics.Aggregate{PeriodStart: periodStart, PeriodEnd: periodEnd}

	var breachCount int
	var breachSeconds float64
	haveBreachCount, haveBreachSeconds := false, false

	for _, da := range dayAggs {
		sum.ObservedSeconds += da.ObservedSeconds
		sum.NoDataSeconds += da.NoDataSeconds
		sum.UpSeconds += da.UpSeconds
		sum.DownSeconds += da.DownSeconds
		sum.FlickerSeconds += da.FlickerSeconds
		sum.UnknownSeconds += da.UnknownSeconds
		sum.GoodSeconds += da.GoodSeconds
		sum.DegradedSeconds += da.DegradedSeconds
		sum.BadSeconds += da.BadSeconds
		sum.SampleCount += da.SampleCount
		if da.BreachCount != nil {
			haveBreachCount = true
			breachCount += *da.BreachCount
		}
		if da.BreachDuration != nil {
			haveBreachSeconds = true
			breachSeconds += *da.BreachDuration
		}
	}
	if haveBreachCount {
		sum.BreachCount = &breachCount
	}
	if haveBreachSeconds {
		sum.BreachDuration = &breachSeconds
	}
	return sum
}
