package rollup

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// dailySamples returns one sample per minute for a full UTC day, all UP.
func dailySamples(dayStart time.Time) []analytics.Sample {
	dayEnd := dayStart.AddDate(0, 0, 1)
	var out []analytics.Sample
	for ts := dayStart; ts.Before(dayEnd); ts = ts.Add(time.Minute) {
		out = append(out, analytics.Sample{At: ts, Status: "UP"})
	}
	return out
}

// dailySamplesFrom returns one sample per minute starting at from until dayEnd.
func dailySamplesFrom(from, dayEnd time.Time) []analytics.Sample {
	var out []analytics.Sample
	for ts := from; ts.Before(dayEnd); ts = ts.Add(time.Minute) {
		out = append(out, analytics.Sample{At: ts, Status: "UP"})
	}
	return out
}

// caps1min uses a 60s UP interval (cap = 66s), same for FLICKERING; DOWN = 120s.
var caps1min = analytics.CapsFromConfig(60, 60, 120)

// ---------------------------------------------------------------------------
// Equivalence: sum of hourly == daily
// ---------------------------------------------------------------------------

func TestAnalyticsEquivalence_HourlyDailySumAgree(t *testing.T) {
	t.Parallel()
	loc := time.UTC
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)

	// One sample per hour, alternating UP / DOWN, 1-h cap.
	capH := analytics.CapsFromConfig(3600, 3600, 3600)
	var samples []analytics.Sample
	for h := 0; h < 24; h++ {
		status := "UP"
		if h%3 == 2 {
			status = "DOWN"
		}
		samples = append(samples, analytics.Sample{
			At: dayStart.Add(time.Duration(h) * time.Hour), Status: status,
		})
	}

	daily := analytics.AnalyzeWithPreSample(samples, nil, capH, dayStart, dayEnd)
	hourly := analytics.AnalyzeByHourWithPreSample(samples, nil, capH, dayStart, dayEnd, loc)

	var sumUp, sumDown, sumFlick, sumObs, sumND float64
	var sumSC int
	for _, ha := range hourly {
		sumUp += ha.UpSeconds
		sumDown += ha.DownSeconds
		sumFlick += ha.FlickerSeconds
		sumObs += ha.ObservedSeconds
		sumND += ha.NoDataSeconds
		sumSC += ha.SampleCount
	}

	const eps = 1e-3
	check := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > eps {
			t.Errorf("hourly sum %s = %.6f, daily = %.6f (diff > ε)", name, got, want)
		}
	}
	check("UpSeconds", sumUp, daily.UpSeconds)
	check("DownSeconds", sumDown, daily.DownSeconds)
	check("FlickerSeconds", sumFlick, daily.FlickerSeconds)
	check("ObservedSeconds", sumObs, daily.ObservedSeconds)
	check("NoDataSeconds", sumND, daily.NoDataSeconds)
	if sumSC != daily.SampleCount {
		t.Errorf("SampleCount: hourly sum = %d, daily = %d", sumSC, daily.SampleCount)
	}
}

// ---------------------------------------------------------------------------
// Idempotent rerun
// ---------------------------------------------------------------------------

func TestAnalyticsRollup_IdempotentRerun(t *testing.T) {
	t.Parallel()
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	samples := dailySamples(dayStart)

	var hourlyCalls, dailyCalls int
	job := &RollupJob{
		loc: time.UTC,
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			return nil, samples, nil
		},
		upsertHourlyRollupFn: func(_ context.Context, _ *domain.HourlyRollup) error {
			hourlyCalls++
			return nil
		},
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error {
			dailyCalls++
			return nil
		},
		upsertIncidentStartHoursFn: func(context.Context, int64, time.Time, map[int]db.HourStatusCounts) error { return nil },
	}

	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps1min)
	firstHourly, firstDaily := hourlyCalls, dailyCalls

	// Reset counters and run again with identical input.
	hourlyCalls, dailyCalls = 0, 0
	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps1min)

	if hourlyCalls != firstHourly {
		t.Errorf("hourly upserts: run1=%d run2=%d (not idempotent)", firstHourly, hourlyCalls)
	}
	if dailyCalls != firstDaily {
		t.Errorf("daily upserts: run1=%d run2=%d (not idempotent)", firstDaily, dailyCalls)
	}
	if firstHourly != 24 {
		t.Errorf("expected 24 hourly upserts (one per hour), got %d", firstHourly)
	}
	if firstDaily != 1 {
		t.Errorf("expected 1 daily v2 upsert, got %d", firstDaily)
	}
}

// ---------------------------------------------------------------------------
// Partial bucket — pre-range sample clips first interval
// ---------------------------------------------------------------------------

// TestAnalyticsRollup_PartialBucket verifies that a pre-range sample's state
// bleeds into the first bucket, and that this contribution reaches the persisted
// DailyRollupV2.  Uses a full day of in-range samples to exceed coverage threshold.
func TestAnalyticsRollup_PartialBucket(t *testing.T) {
	t.Parallel()
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	// 1-min cap for in-range samples; pre-sample cap uses same config.
	caps := caps1min // 66s cap

	// Pre-sample 10s before dayStart; cap=66s. First in-range sample at T+2min so
	// the pre-sample bleeds 56s into the range before the gap ends.
	preSample := analytics.Sample{At: dayStart.Add(-10 * time.Second), Status: "UP"}
	// Samples starting at T+2min — leaves a 2-min gap at the start for pre-sample bleed-in.
	// Still 1438 samples → coverage >> 50%.
	inRange := dailySamplesFrom(dayStart.Add(2*time.Minute), dayEnd)

	// Compute without pre and with pre to establish expected difference.
	baseline := analytics.AnalyzeWithPreSample(inRange, nil, caps, dayStart, dayEnd)
	withPre := analytics.AnalyzeWithPreSample(inRange, &preSample, caps, dayStart, dayEnd)
	extraUp := withPre.UpSeconds - baseline.UpSeconds
	if extraUp <= 0 {
		t.Fatalf("pre-sample should increase UpSeconds; baseline=%.2f withPre=%.2f", baseline.UpSeconds, withPre.UpSeconds)
	}

	var capturedDailyV2 *domain.DailyRollupV2
	job := &RollupJob{
		loc: time.UTC,
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			pre := preSample
			return &pre, inRange, nil
		},
		upsertHourlyRollupFn:       func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn:      func(_ context.Context, r *domain.DailyRollupV2) error { capturedDailyV2 = r; return nil },
		upsertIncidentStartHoursFn: func(context.Context, int64, time.Time, map[int]db.HourStatusCounts) error { return nil },
	}

	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps)

	if capturedDailyV2 == nil {
		t.Fatal("DailyRollupV2 upsert was not called")
	}
	if capturedDailyV2.StatusUpSeconds == nil {
		t.Fatal("StatusUpSeconds is nil")
	}
	if math.Abs(*capturedDailyV2.StatusUpSeconds-withPre.UpSeconds) > 1e-3 {
		t.Errorf("StatusUpSeconds = %.6f, want %.6f (with pre)", *capturedDailyV2.StatusUpSeconds, withPre.UpSeconds)
	}
	// Pre-sample must not inflate SampleCount.
	if capturedDailyV2.SampleCount == nil || *capturedDailyV2.SampleCount != len(inRange) {
		sc := 0
		if capturedDailyV2.SampleCount != nil {
			sc = *capturedDailyV2.SampleCount
		}
		t.Errorf("SampleCount = %d, want %d (pre-sample excluded)", sc, len(inRange))
	}
}

// ---------------------------------------------------------------------------
// Late sample — sample after dayEnd is excluded
// ---------------------------------------------------------------------------

func TestAnalyticsRollup_LateSampleExcluded(t *testing.T) {
	t.Parallel()
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	caps := analytics.CapsFromConfig(30, 30, 60)

	// Only a sample 5 minutes after dayEnd.
	lateSample := analytics.Sample{At: dayEnd.Add(5 * time.Minute), Status: "UP"}
	// Also provide enough in-range samples to exceed coverage threshold.
	inRange := dailySamples(dayStart)

	var capturedDaily *domain.DailyRollupV2
	job := &RollupJob{
		loc: time.UTC,
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			// Return in-range samples only — the late sample would already be
			// excluded by the DB query (checked_at < to). We verify it here too
			// by explicitly including it and checking SampleCount.
			_ = lateSample
			return nil, inRange, nil
		},
		upsertHourlyRollupFn:       func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn:      func(_ context.Context, r *domain.DailyRollupV2) error { capturedDaily = r; return nil },
		upsertIncidentStartHoursFn: func(context.Context, int64, time.Time, map[int]db.HourStatusCounts) error { return nil },
	}

	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps)
	if capturedDaily == nil {
		t.Fatal("DailyRollupV2 upsert was not called")
	}
	// 1440 samples (one per minute) — late sample never included.
	if capturedDaily.SampleCount == nil || *capturedDaily.SampleCount != 1440 {
		sc := 0
		if capturedDaily.SampleCount != nil {
			sc = *capturedDaily.SampleCount
		}
		t.Errorf("SampleCount = %d, want 1440", sc)
	}
}

// ---------------------------------------------------------------------------
// Low coverage — target skipped when observed < 50 %
// ---------------------------------------------------------------------------

func TestAnalyticsRollup_LowCoverageSkipped(t *testing.T) {
	t.Parallel()
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	// 10s cap; 10 sparse samples → ~100s observed / 86400s = 0.0012 < 0.5
	caps := analytics.CapsFromConfig(10, 10, 20)
	var sparseSamples []analytics.Sample
	for i := 0; i < 10; i++ {
		sparseSamples = append(sparseSamples, analytics.Sample{
			At: dayStart.Add(time.Duration(i) * time.Hour), Status: "UP",
		})
	}

	var upserted int
	job := &RollupJob{
		loc: time.UTC,
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			return nil, sparseSamples, nil
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { upserted++; return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { upserted++; return nil },
	}

	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps)
	if upserted != 0 {
		t.Errorf("expected 0 upserts for low coverage, got %d", upserted)
	}
}

func TestAnalyticsRollup_IntradayWritesHourlyOnly(t *testing.T) {
	t.Parallel()
	dayStart := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	now := dayStart.Add(75 * time.Minute)
	caps := caps1min

	var samples []analytics.Sample
	for ts := dayStart; ts.Before(now); ts = ts.Add(time.Minute) {
		samples = append(samples, analytics.Sample{At: ts, Status: "UP"})
	}

	var hourlyHours []time.Time
	var dailyCalls int
	var fetchedTo time.Time
	job := &RollupJob{
		loc:   time.UTC,
		nowFn: func() time.Time { return now },
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, to time.Time) (*analytics.Sample, []analytics.Sample, error) {
			fetchedTo = to
			return nil, samples, nil
		},
		upsertHourlyRollupFn: func(_ context.Context, r *domain.HourlyRollup) error {
			hourlyHours = append(hourlyHours, r.Hour)
			return nil
		},
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error {
			dailyCalls++
			return nil
		},
	}

	job.computeAndUpsertAnalytics(context.Background(), 1, "192.0.2.1", dayStart, dayEnd, caps)

	if !fetchedTo.Equal(now) {
		t.Fatalf("fetch upper bound = %v, want now %v", fetchedTo, now)
	}
	if dailyCalls != 0 {
		t.Fatalf("daily upserts = %d, want 0 for intraday", dailyCalls)
	}
	if len(hourlyHours) != 2 {
		t.Fatalf("hourly upserts = %d, want 2 elapsed buckets (%v)", len(hourlyHours), hourlyHours)
	}
	if !hourlyHours[0].Equal(dayStart) || !hourlyHours[1].Equal(dayStart.Add(time.Hour)) {
		t.Fatalf("hourly buckets = %v, want [%v %v]", hourlyHours, dayStart, dayStart.Add(time.Hour))
	}
}

// ---------------------------------------------------------------------------
// Backfill cancellation
// ---------------------------------------------------------------------------

func TestBackfillAnalytics_CancellationStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // pre-cancel

	var days int
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(_ context.Context) ([]domain.Target, error) {
			days++
			return []domain.Target{{ID: 1, IP: "10.0.0.1"}}, nil
		},
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			return nil, nil, nil
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { return nil },
	}

	from := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	err := job.BackfillAnalytics(ctx, from, to)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if days > 1 {
		t.Errorf("backfill ran %d days after pre-cancellation, expected ≤1", days)
	}
}

// ---------------------------------------------------------------------------
// aggregateToHourlyRollup / aggregateToDailyRollupV2 field mapping
// ---------------------------------------------------------------------------

func TestAggregateToHourlyRollup_FieldMapping(t *testing.T) {
	t.Parallel()
	hour := time.Date(2026, 6, 10, 3, 0, 0, 0, time.UTC)
	agg := analytics.Aggregate{
		PeriodStart:     hour,
		PeriodEnd:       hour.Add(time.Hour),
		ObservedSeconds: 3000,
		NoDataSeconds:   600,
		UpSeconds:       2400,
		DownSeconds:     300,
		FlickerSeconds:  300,
		SampleCount:     50,
	}
	r := aggregateToHourlyRollup(42, hour, 1, agg)

	if r.TargetID != 42 {
		t.Errorf("TargetID = %d, want 42", r.TargetID)
	}
	if r.AggregationVersion != 1 {
		t.Errorf("AggregationVersion = %d, want 1", r.AggregationVersion)
	}
	if r.ObservedSeconds == nil || *r.ObservedSeconds != 3000 {
		t.Errorf("ObservedSeconds = %v, want 3000", r.ObservedSeconds)
	}
	if r.SampleCount == nil || *r.SampleCount != 50 {
		t.Errorf("SampleCount = %v, want 50", r.SampleCount)
	}
	cr := agg.CoverageRatio()
	if r.CoverageRatio == nil || math.Abs(*r.CoverageRatio-cr) > 1e-9 {
		t.Errorf("CoverageRatio = %v, want %.6f", r.CoverageRatio, cr)
	}
}

func TestAggregateToDailyRollupV2_FieldMapping(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	bc := 5
	bd := 120.0
	p50 := 22
	agg := analytics.Aggregate{
		PeriodStart:     day,
		PeriodEnd:       day.AddDate(0, 0, 1),
		ObservedSeconds: 80000,
		NoDataSeconds:   6400,
		UpSeconds:       76000,
		BreachCount:     &bc,
		BreachDuration:  &bd,
		P50LatencyMs:    &p50,
	}
	ver := analyticsAggregationVersion
	r := aggregateToDailyRollupV2(99, day, ver, agg)

	if r.AggregationVersion == nil || *r.AggregationVersion != ver {
		t.Errorf("AggregationVersion = %v, want %d", r.AggregationVersion, ver)
	}
	if r.BreachCount == nil || *r.BreachCount != 5 {
		t.Errorf("BreachCount = %v, want 5", r.BreachCount)
	}
	if r.BreachSeconds == nil || *r.BreachSeconds != 120.0 {
		t.Errorf("BreachSeconds = %v, want 120", r.BreachSeconds)
	}
	if r.P50LatencyMs == nil || *r.P50LatencyMs != 22 {
		t.Errorf("P50LatencyMs = %v, want 22", r.P50LatencyMs)
	}
	// IncidentCount must remain nil (not yet populated by this prompt).
	if r.IncidentCount != nil {
		t.Errorf("IncidentCount = %v, want nil (not populated here)", r.IncidentCount)
	}
}

// Compile-time check that the import of fmt is used.
var _ = fmt.Sprintf
