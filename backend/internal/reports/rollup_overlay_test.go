package reports

import (
	"context"
	"testing"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
)

func dayAgg(start time.Time, observedSec, noDataSec, downSec float64) analytics.Aggregate {
	upSec := observedSec - downSec
	if upSec < 0 {
		upSec = 0
	}
	return analytics.Aggregate{
		PeriodStart:     start,
		PeriodEnd:       start.Add(24 * time.Hour),
		ObservedSeconds: observedSec,
		NoDataSeconds:   noDataSec,
		UpSeconds:       upSec,
		DownSeconds:     downSec,
		GoodSeconds:     upSec,
		SampleCount:     100,
	}
}

func TestApplyDailyRollupOverlay_OverridesWhenRollupCoverageHigher(t *testing.T) {
	t.Parallel()

	day1 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// Raw samples for day1: heavily thinned. Only 6 minutes "observed" out of
	// 24h (matches the finding's exact failure mode: DOWN samples thinned to
	// ~1/hour, each capped at a short interval, the rest becomes NO_DATA).
	raw := []analytics.Aggregate{dayAgg(day1, 360, 86040, 360)}

	rollupRows := []db.DailyRollupRow{
		{
			Day:                day1,
			CoverageRatio:      1.0, // full day observed when the rollup was computed
			StatusUpSeconds:    64800,
			StatusDownSeconds:  21600, // 6 real hours of downtime
			ObservedSeconds:    86400,
			NoDataSeconds:      0,
			QualityGoodSeconds: 64800,
			SampleCount:        2000,
		},
	}

	corrected, overridden := applyDailyRollupOverlay(raw, rollupRows)
	if !overridden {
		t.Fatal("expected overridden=true when rollup coverage is strictly higher")
	}
	if len(corrected) != 1 {
		t.Fatalf("corrected length = %d, want 1", len(corrected))
	}
	got := corrected[0]
	if got.DownSeconds != 21600 {
		t.Errorf("DownSeconds = %v, want 21600 (rollup value, not the thinned 360)", got.DownSeconds)
	}
	if got.ObservedSeconds != 86400 {
		t.Errorf("ObservedSeconds = %v, want 86400", got.ObservedSeconds)
	}
	if got.CoverageRatio() != 1.0 {
		t.Errorf("CoverageRatio = %v, want 1.0", got.CoverageRatio())
	}
	// PeriodStart/PeriodEnd must be preserved from the raw aggregate (rollup
	// rows don't carry bucket boundaries).
	if !got.PeriodStart.Equal(day1) {
		t.Errorf("PeriodStart = %v, want %v", got.PeriodStart, day1)
	}
}

func TestApplyDailyRollupOverlay_KeepsRawWhenRollupCoverageNotHigher(t *testing.T) {
	t.Parallel()

	day1 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// Raw samples are fresh and fully covered — better than or equal to the rollup.
	raw := []analytics.Aggregate{dayAgg(day1, 86400, 0, 100)}

	rollupRows := []db.DailyRollupRow{
		{Day: day1, CoverageRatio: 0.5, StatusDownSeconds: 999999},
	}

	corrected, overridden := applyDailyRollupOverlay(raw, rollupRows)
	if overridden {
		t.Fatal("expected overridden=false when rollup coverage is not higher than raw")
	}
	if corrected[0].DownSeconds != 100 {
		t.Errorf("DownSeconds = %v, want unchanged raw value 100", corrected[0].DownSeconds)
	}
}

func TestApplyDailyRollupOverlay_NoRollupRowsIsNoOp(t *testing.T) {
	t.Parallel()

	day1 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	raw := []analytics.Aggregate{dayAgg(day1, 360, 86040, 360)}

	corrected, overridden := applyDailyRollupOverlay(raw, nil)
	if overridden {
		t.Fatal("expected overridden=false with no rollup rows")
	}
	if len(corrected) != 1 || corrected[0].DownSeconds != 360 {
		t.Errorf("corrected = %+v, want unchanged raw aggregate", corrected)
	}
}

func TestApplyDailyRollupOverlay_UnmatchedDayLeftUnchanged(t *testing.T) {
	t.Parallel()

	day1 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
	raw := []analytics.Aggregate{
		dayAgg(day1, 360, 86040, 360),
		dayAgg(day2, 86400, 0, 50),
	}
	// Only day1 has a rollup row.
	rollupRows := []db.DailyRollupRow{
		{Day: day1, CoverageRatio: 1.0, StatusDownSeconds: 21600, ObservedSeconds: 86400},
	}

	corrected, overridden := applyDailyRollupOverlay(raw, rollupRows)
	if !overridden {
		t.Fatal("expected overridden=true (day1 was corrected)")
	}
	if corrected[0].DownSeconds != 21600 {
		t.Errorf("day1 DownSeconds = %v, want 21600", corrected[0].DownSeconds)
	}
	if corrected[1].DownSeconds != 50 {
		t.Errorf("day2 DownSeconds = %v, want unchanged 50 (no matching rollup row)", corrected[1].DownSeconds)
	}
}

func TestSumDayAggregates_SumsStatusAndBreachFields(t *testing.T) {
	t.Parallel()

	periodStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	periodEnd := periodStart.AddDate(0, 0, 2)

	bc1, bs1 := 2, 120.0
	bc2 := 3
	days := []analytics.Aggregate{
		{ObservedSeconds: 86400, NoDataSeconds: 0, UpSeconds: 80000, DownSeconds: 6400, SampleCount: 100, BreachCount: &bc1, BreachDuration: &bs1},
		{ObservedSeconds: 43200, NoDataSeconds: 43200, UpSeconds: 40000, DownSeconds: 3200, SampleCount: 50, BreachCount: &bc2},
	}

	sum := sumDayAggregates(days, periodStart, periodEnd)

	if sum.ObservedSeconds != 129600 {
		t.Errorf("ObservedSeconds = %v, want 129600", sum.ObservedSeconds)
	}
	if sum.NoDataSeconds != 43200 {
		t.Errorf("NoDataSeconds = %v, want 43200", sum.NoDataSeconds)
	}
	if sum.DownSeconds != 9600 {
		t.Errorf("DownSeconds = %v, want 9600", sum.DownSeconds)
	}
	if sum.SampleCount != 150 {
		t.Errorf("SampleCount = %v, want 150", sum.SampleCount)
	}
	if sum.BreachCount == nil || *sum.BreachCount != 5 {
		t.Errorf("BreachCount = %v, want 5", sum.BreachCount)
	}
	if sum.BreachDuration == nil || *sum.BreachDuration != 120.0 {
		t.Errorf("BreachDuration = %v, want 120.0", sum.BreachDuration)
	}
	if !sum.PeriodStart.Equal(periodStart) || !sum.PeriodEnd.Equal(periodEnd) {
		t.Errorf("period = [%v, %v), want [%v, %v)", sum.PeriodStart, sum.PeriodEnd, periodStart, periodEnd)
	}
}

// ---------------------------------------------------------------------------
// End-to-end wiring through RunAnalysis
// ---------------------------------------------------------------------------

func rollupOverlayTestSetup() (start, end, now time.Time, samples []analytics.Sample, rollupRows []db.DailyRollupRow) {
	start = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	end = start.AddDate(0, 0, 3) // 3-day custom period
	now = end.Add(time.Hour)

	// Raw samples: one UP sample per day at noon — heavily thinned, so each
	// day's raw-derived coverage is tiny (capped at IntervalUpMaxSeconds=30s
	// per testCaps()), just like ping_history looks after the nightly thinning
	// job collapses it (see finding #2 / rollup.thinAllHistory).
	samples = []analytics.Sample{
		upSample(start.Add(12 * time.Hour)),
		upSample(start.AddDate(0, 0, 1).Add(12 * time.Hour)),
		upSample(start.AddDate(0, 0, 2).Add(12 * time.Hour)),
	}

	// Rollup rows: each day fully covered, with 2 real hours of downtime on
	// day 2 that the thinned raw samples above cannot see at all.
	rollupRows = []db.DailyRollupRow{
		{Day: start, CoverageRatio: 1.0, StatusUpSeconds: 86400, ObservedSeconds: 86400, QualityGoodSeconds: 86400, SampleCount: 2880},
		{Day: start.AddDate(0, 0, 1), CoverageRatio: 1.0, StatusUpSeconds: 79200, StatusDownSeconds: 7200, ObservedSeconds: 86400, QualityGoodSeconds: 79200, SampleCount: 2880},
		{Day: start.AddDate(0, 0, 2), CoverageRatio: 1.0, StatusUpSeconds: 86400, ObservedSeconds: 86400, QualityGoodSeconds: 86400, SampleCount: 2880},
	}
	return
}

func TestRunAnalysis_RollupOverlay_CorrectsHistoricalDowntimeWhenTimezonesMatch(t *testing.T) {
	t.Parallel()

	start, end, now, samples, rollupRows := rollupOverlayTestSetup()
	store := &mockStore{
		responses:    map[int64]mockResponse{1: {samples: samples}},
		dailyRollups: map[int64][]db.DailyRollupRow{1: rollupRows},
	}
	cfg := AnalysisConfig{
		ReportType:     TypeCustom,
		PeriodStart:    start,
		PeriodEnd:      end,
		Location:       time.UTC,
		Timezone:       "UTC",
		RollupLocation: time.UTC,
		Caps:           testCaps(),
		Now:            now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	if len(ra.Targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(ra.Targets))
	}
	ta := ra.Targets[0]

	if ta.DownSeconds != 7200 {
		t.Errorf("DownSeconds = %v, want 7200 (rollup-corrected; the thinned raw samples alone would show ~0)", ta.DownSeconds)
	}
	if ta.ObservedSeconds != 259200 { // 3 * 86400
		t.Errorf("ObservedSeconds = %v, want 259200 (full 3-day coverage from rollups)", ta.ObservedSeconds)
	}
	if len(ta.Days) != 3 {
		t.Fatalf("got %d days, want 3", len(ta.Days))
	}
	if ta.Days[1].DownSeconds != 7200 {
		t.Errorf("Days[1].DownSeconds = %v, want 7200", ta.Days[1].DownSeconds)
	}
	if ta.Days[0].DownSeconds != 0 || ta.Days[2].DownSeconds != 0 {
		t.Errorf("Days[0]/Days[2].DownSeconds should stay 0, got %v / %v", ta.Days[0].DownSeconds, ta.Days[2].DownSeconds)
	}
}

func TestRunAnalysis_RollupOverlay_DisabledWhenRollupLocationNil(t *testing.T) {
	t.Parallel()

	start, end, now, samples, rollupRows := rollupOverlayTestSetup()
	store := &mockStore{
		responses:    map[int64]mockResponse{1: {samples: samples}},
		dailyRollups: map[int64][]db.DailyRollupRow{1: rollupRows},
	}
	cfg := AnalysisConfig{
		ReportType:  TypeCustom,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		// RollupLocation intentionally left nil — overlay must stay disabled,
		// matching every caller that doesn't explicitly opt in (tests, and
		// analyzeTarget's single-target path).
		Caps: testCaps(),
		Now:  now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	ta := ra.Targets[0]
	if ta.DownSeconds != 0 {
		t.Errorf("DownSeconds = %v, want 0 (overlay must be disabled when RollupLocation is nil)", ta.DownSeconds)
	}
}

func TestRunAnalysis_RollupOverlay_DisabledWhenTimezonesMismatch(t *testing.T) {
	t.Parallel()

	start, end, now, samples, rollupRows := rollupOverlayTestSetup()
	store := &mockStore{
		responses:    map[int64]mockResponse{1: {samples: samples}},
		dailyRollups: map[int64][]db.DailyRollupRow{1: rollupRows},
	}
	jerusalem, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	cfg := AnalysisConfig{
		ReportType:     TypeCustom,
		PeriodStart:    start,
		PeriodEnd:      end,
		Location:       time.UTC, // report requested in UTC...
		Timezone:       "UTC",
		RollupLocation: jerusalem, // ...but the rollup job runs in a different zone
		Caps:           testCaps(),
		Now:            now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	ta := ra.Targets[0]
	if ta.DownSeconds != 0 {
		t.Errorf("DownSeconds = %v, want 0 (overlay must be disabled on a Location/RollupLocation zone mismatch)", ta.DownSeconds)
	}
}

func TestCivilDateOf_IgnoresLocationLabelPreservesCalendarDate(t *testing.T) {
	t.Parallel()

	// A DATE column round-tripped through pgx always comes back UTC-labeled,
	// but must still match a report's day-bucket computed in a different
	// Location, as long as the Y/M/D numbers agree.
	utcMidnight := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	jerusalem, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	jerusalemMidnight := time.Date(2026, 6, 1, 0, 0, 0, 0, jerusalem)

	if civilDateOf(utcMidnight) != civilDateOf(jerusalemMidnight) {
		t.Errorf("civilDateOf(%v) = %+v, civilDateOf(%v) = %+v, want equal",
			utcMidnight, civilDateOf(utcMidnight), jerusalemMidnight, civilDateOf(jerusalemMidnight))
	}
}
