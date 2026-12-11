package rollup

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

// gaugeValue reads the current value of a plain (unlabeled) prometheus.Gauge.
func gaugeValue(t *testing.T, g prometheus.Gauge) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := g.Write(m); err != nil {
		t.Fatalf("write gauge: %v", err)
	}
	return m.GetGauge().GetValue()
}

// counterValue reads the current total for a CounterVec at the given labels.
func counterValue(t *testing.T, cv *prometheus.CounterVec, labels ...string) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := cv.WithLabelValues(labels...).Write(m); err != nil {
		return 0
	}
	return m.GetCounter().GetValue()
}

func TestDayBoundsUsesRollupLocationCalendar(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}

	job := &RollupJob{loc: loc}
	input := time.Date(2026, time.April, 6, 22, 30, 0, 0, time.UTC)

	start, end := job.dayBounds(input)

	if start.Location() != loc {
		t.Fatalf("expected start location %q, got %q", loc, start.Location())
	}
	if end.Location() != loc {
		t.Fatalf("expected end location %q, got %q", loc, end.Location())
	}

	if start.Format(time.RFC3339) != "2026-04-07T00:00:00+03:00" {
		t.Fatalf("expected Jerusalem day start, got %s", start.Format(time.RFC3339))
	}
	if end.Format(time.RFC3339) != "2026-04-08T00:00:00+03:00" {
		t.Fatalf("expected next Jerusalem midnight, got %s", end.Format(time.RFC3339))
	}
}

// thinDownHistory must short-circuit before touching the store (which is nil
// here) whenever rollups are disabled or the cutoff is non-positive. A nil-store
// panic would mean the gate let a no-op run reach the database.
func TestThinDownHistory_NoOpWhenDisabledOrZeroCutoff(t *testing.T) {
	t.Parallel()

	cases := map[string]config.RollupConfig{
		"rollups disabled":  {Enable: false, PingHistoryDownThinAfterHours: 24},
		"thinning disabled": {Enable: true, PingHistoryDownThinAfterHours: 0},
	}
	for name, rc := range cases {
		t.Run(name, func(t *testing.T) {
			job := &RollupJob{cfg: &config.Config{Rollup: rc}} // store deliberately nil
			job.thinDownHistory(context.Background())          // must not panic
		})
	}
}

// thinAllHistory must short-circuit before touching the store (which is nil
// here) whenever rollups are disabled or the cutoff is non-positive.
func TestThinAllHistory_NoOpWhenDisabledOrZeroCutoff(t *testing.T) {
	t.Parallel()

	cases := map[string]config.RollupConfig{
		"rollups disabled":  {Enable: false, PingHistoryThinAfterHours: 168, PingHistoryThinBucketMinutes: 5},
		"thinning disabled": {Enable: true, PingHistoryThinAfterHours: 0, PingHistoryThinBucketMinutes: 5},
	}
	for name, rc := range cases {
		t.Run(name, func(t *testing.T) {
			job := &RollupJob{cfg: &config.Config{Rollup: rc}} // store deliberately nil
			job.thinAllHistory(context.Background())           // must not panic
		})
	}
}

func TestRunOnce_SucceedsAndRunsAnalyticsForAllTargets(t *testing.T) {
	var analyticsFetches int
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(context.Context) ([]domain.Target, error) {
			return []domain.Target{
				{ID: 1, IP: "10.0.0.1"},
				{ID: 2, IP: "10.0.0.2"},
			}, nil
		},
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			analyticsFetches++
			return nil, nil, nil // low coverage → skipped, but no error
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { return nil },
	}

	err := job.RunOnce(context.Background(), time.Date(2026, time.April, 7, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if analyticsFetches != 2 {
		t.Fatalf("expected 2 analytics fetch calls (one per target), got %d", analyticsFetches)
	}
}

func TestRunOnce_FailsOnListTargetsError(t *testing.T) {
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(context.Context) ([]domain.Target, error) {
			return nil, errors.New("db error")
		},
	}

	err := job.RunOnce(context.Background(), time.Date(2026, time.April, 7, 12, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("RunOnce should return error when list targets fails")
	}
}

func TestRunOnce_AnalyticsErrorsAreNonFatal(t *testing.T) {
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(context.Context) ([]domain.Target, error) {
			return []domain.Target{{ID: 1, IP: "10.0.0.1"}}, nil
		},
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			return nil, nil, errors.New("fetch error")
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { return nil },
	}

	// Analytics errors are logged per-target but never fail RunOnce.
	err := job.RunOnce(context.Background(), time.Date(2026, time.April, 7, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("analytics error must not fail RunOnce; got %v", err)
	}
}

// TestRunOnce_AnalyticsErrorsAreReflectedInHealthMetrics is the regression
// test for rollup health metrics always reporting success: a per-target
// fetch error must show up in RollupLastRunFailures/FailureRatio, flip
// RollupLastRunSuccessful to 0, and increment RollupTargetFailuresTotal by
// stage — not vanish into a log line while the metrics claim a clean run.
func TestRunOnce_AnalyticsErrorsAreReflectedInHealthMetrics(t *testing.T) {
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(context.Context) ([]domain.Target, error) {
			return []domain.Target{{ID: 1, IP: "10.0.0.1"}, {ID: 2, IP: "10.0.0.2"}}, nil
		},
		fetchPingHistorySamplesFn: func(_ context.Context, targetID int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			if targetID == 1 {
				return nil, nil, errors.New("fetch error")
			}
			return nil, nil, nil // target 2: low coverage (no samples), not an error
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { return nil },
	}

	fetchFailuresBefore := counterValue(t, metrics.RollupTargetFailuresTotal, "fetch")

	err := job.RunOnce(context.Background(), time.Date(2026, time.April, 7, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("analytics error must not fail RunOnce; got %v", err)
	}

	if got := gaugeValue(t, metrics.RollupLastRunTargets); got != 2 {
		t.Errorf("RollupLastRunTargets = %v, want 2", got)
	}
	if got := gaugeValue(t, metrics.RollupLastRunFailures); got != 1 {
		t.Errorf("RollupLastRunFailures = %v, want 1 (target 1's fetch failed)", got)
	}
	if got := gaugeValue(t, metrics.RollupLastRunFailureRatio); got != 0.5 {
		t.Errorf("RollupLastRunFailureRatio = %v, want 0.5", got)
	}
	if got := gaugeValue(t, metrics.RollupLastRunSuccessful); got != 0 {
		t.Errorf("RollupLastRunSuccessful = %v, want 0 when a target failed", got)
	}
	if delta := counterValue(t, metrics.RollupTargetFailuresTotal, "fetch") - fetchFailuresBefore; delta != 1 {
		t.Errorf("RollupTargetFailuresTotal{stage=fetch} increased by %v, want 1", delta)
	}
}

// TestRunOnce_AllTargetsSucceed_ReportsSuccessfulHealthMetrics is the
// complementary case: with no per-target errors, the health gauges must show
// zero failures and successful=1 (not just "success" because listTargets
// didn't error, regardless of what happened per-target).
func TestRunOnce_AllTargetsSucceed_ReportsSuccessfulHealthMetrics(t *testing.T) {
	job := &RollupJob{
		loc: time.UTC,
		listTargetsFn: func(context.Context) ([]domain.Target, error) {
			return []domain.Target{{ID: 1, IP: "10.0.0.1"}}, nil
		},
		fetchPingHistorySamplesFn: func(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
			return nil, nil, nil
		},
		upsertHourlyRollupFn:  func(_ context.Context, _ *domain.HourlyRollup) error { return nil },
		upsertDailyRollupV2Fn: func(_ context.Context, _ *domain.DailyRollupV2) error { return nil },
	}

	err := job.RunOnce(context.Background(), time.Date(2026, time.April, 7, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if got := gaugeValue(t, metrics.RollupLastRunFailures); got != 0 {
		t.Errorf("RollupLastRunFailures = %v, want 0", got)
	}
	if got := gaugeValue(t, metrics.RollupLastRunFailureRatio); got != 0 {
		t.Errorf("RollupLastRunFailureRatio = %v, want 0", got)
	}
	if got := gaugeValue(t, metrics.RollupLastRunSuccessful); got != 1 {
		t.Errorf("RollupLastRunSuccessful = %v, want 1", got)
	}
}

// TestComputeAndUpsertAnalytics_UpsertErrorsCountedAsFailure verifies that
// hourly/daily upsert errors (not just fetch errors) are reported as target
// failures, and that a low-coverage skip is NOT counted as a failure.
func TestComputeAndUpsertAnalytics_UpsertErrorsCountedAsFailure(t *testing.T) {
	caps := analytics.CapsFromConfig(30, 15, 30)
	dayStart := time.Date(2026, time.April, 7, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)

	samples := make([]analytics.Sample, 0, 2880)
	for ts := dayStart; ts.Before(dayEnd); ts = ts.Add(30 * time.Second) {
		samples = append(samples, analytics.Sample{At: ts, Status: "UP", Quality: "GOOD"})
	}

	t.Run("daily upsert failure is reported", func(t *testing.T) {
		job := &RollupJob{
			loc:   time.UTC,
			nowFn: func() time.Time { return dayEnd.Add(time.Hour) },
			fetchPingHistorySamplesFn: func(context.Context, int64, time.Time, time.Time) (*analytics.Sample, []analytics.Sample, error) {
				return nil, samples, nil
			},
			upsertHourlyRollupFn:       func(context.Context, *domain.HourlyRollup) error { return nil },
			upsertDailyRollupV2Fn:      func(context.Context, *domain.DailyRollupV2) error { return errors.New("db write failed") },
			upsertIncidentStartHoursFn: func(context.Context, int64, time.Time, map[int]db.HourStatusCounts) error { return nil },
		}
		failed := job.computeAndUpsertAnalytics(context.Background(), 1, "10.0.0.1", dayStart, dayEnd, caps)
		if !failed {
			t.Error("expected failed=true when the daily upsert errors")
		}
	})

	t.Run("low coverage skip is not a failure", func(t *testing.T) {
		job := &RollupJob{
			loc:   time.UTC,
			nowFn: func() time.Time { return dayEnd.Add(time.Hour) },
			fetchPingHistorySamplesFn: func(context.Context, int64, time.Time, time.Time) (*analytics.Sample, []analytics.Sample, error) {
				return nil, nil, nil
			},
			upsertHourlyRollupFn:  func(context.Context, *domain.HourlyRollup) error { return nil },
			upsertDailyRollupV2Fn: func(context.Context, *domain.DailyRollupV2) error { return nil },
		}
		failed := job.computeAndUpsertAnalytics(context.Background(), 1, "10.0.0.1", dayStart, dayEnd, caps)
		if failed {
			t.Error("a low-coverage skip must not be counted as a failure")
		}
	})
}
