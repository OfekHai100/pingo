package reports

import (
	"context"
	"errors"
	"testing"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock store
// ---------------------------------------------------------------------------

// mockStore satisfies the Store interface with per-targetID sample responses.
type mockStore struct {
	// responses maps targetID → (preSample, samples, error).
	responses map[int64]mockResponse
	// ips maps targetID → address; nil means no addresses (fall back to ID).
	ips map[int64]string
	// dailyRollups maps targetID → target_daily_rollup rows, for testing the
	// rollup-overlay correction; nil means no rollup data (overlay is a no-op).
	dailyRollups map[int64][]db.DailyRollupRow
	// yesterdayStatuses maps targetID → status, for testing a daily report's
	// snapshot "changed from yesterday" comparison; nil means no prior data.
	yesterdayStatuses map[int64]string
}

type mockResponse struct {
	pre     *analytics.Sample
	samples []analytics.Sample
	err     error
}

func (m *mockStore) FetchPingHistorySamples(_ context.Context, targetID int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
	if r, ok := m.responses[targetID]; ok {
		return r.pre, r.samples, r.err
	}
	return nil, nil, nil
}

func (m *mockStore) FetchRollupSummary(_ context.Context, _ []int64, _, _ time.Time) (*db.RollupPreviewSummary, error) {
	return &db.RollupPreviewSummary{AvgAvailability: -1}, nil
}

func (m *mockStore) FetchPerTargetRollup(_ context.Context, _ []int64, _, _ time.Time) (map[int64]db.TargetRollupMetrics, error) {
	return map[int64]db.TargetRollupMetrics{}, nil
}

func (m *mockStore) FetchDailyRollupRows(_ context.Context, _ []int64, _, _ time.Time) (map[int64][]db.DailyRollupRow, error) {
	if m.dailyRollups == nil {
		return map[int64][]db.DailyRollupRow{}, nil
	}
	return m.dailyRollups, nil
}

func (m *mockStore) FetchBulkPingHistory(_ context.Context, targetIDs []int64, from, to time.Time, _ int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error {
	for _, id := range targetIDs {
		r := m.responses[id]
		if err := onTarget(id, r.pre, r.samples); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockStore) GetTargetIPs(_ context.Context, targetIDs []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range targetIDs {
		if ip, ok := m.ips[id]; ok {
			out[id] = ip
		}
	}
	return out, nil
}

func (m *mockStore) FetchStatusesAt(_ context.Context, targetIDs []int64, _ time.Time) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range targetIDs {
		if s, ok := m.yesterdayStatuses[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

// upSample returns a simple UP sample at t.
func upSample(t time.Time) analytics.Sample {
	return analytics.Sample{At: t, Status: "UP", Quality: "GOOD"}
}

// downSample returns a DOWN sample at t.
func downSample(t time.Time) analytics.Sample {
	return analytics.Sample{At: t, Status: "DOWN", Quality: "BAD"}
}

// testCaps returns stable scheduler caps for test use.
func testCaps() analytics.SchedulerCaps {
	return analytics.CapsFromConfig(30, 15, 60)
}

// testScope builds a ResolvedScope from a list of (targetID, isCritical, isMuted) tuples.
func testScope(entries ...scopeEntry) *db.ResolvedScope {
	var devices []db.ScopeDevice
	var targetIDs []int64
	seen := map[int64]struct{}{}
	for i, e := range entries {
		devices = append(devices, db.ScopeDevice{
			DeviceID:    int64(i + 1),
			DeviceName:  "dev",
			TargetID:    e.targetID,
			IsCritical:  e.critical,
			IsMuted:     e.muted,
			PanelID:     1,
			DashboardID: 1,
		})
		if _, ok := seen[e.targetID]; !ok {
			seen[e.targetID] = struct{}{}
			targetIDs = append(targetIDs, e.targetID)
		}
	}
	return &db.ResolvedScope{Devices: devices, TargetIDs: targetIDs}
}

type scopeEntry struct {
	targetID int64
	critical bool
	muted    bool
}

// TestRunAnalysis_AddressTargetAndWeekNumber verifies the report rework outputs:
// human-readable addresses, the availability-target verdict, and (for weekly
// reports) the Sunday-based week number.
func TestRunAnalysis_AddressTargetAndWeekNumber(t *testing.T) {
	start := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC) // Sunday
	end := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)  // following Sunday
	now := end.Add(time.Hour)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{
				upSample(start.Add(time.Hour)),
				upSample(start.Add(2 * time.Hour)),
			}},
		},
		ips: map[int64]string{1: "10.0.0.5"},
	}

	cfg := AnalysisConfig{
		ReportType:  TypeWeekly,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		Caps:        testCaps(),
		Now:         now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	if ra.AvailabilityTargetPct != DefaultAvailabilityTargetPct {
		t.Errorf("AvailabilityTargetPct = %v, want %v", ra.AvailabilityTargetPct, DefaultAvailabilityTargetPct)
	}
	if ra.WeekNumber == nil {
		t.Error("weekly report should set WeekNumber")
	}
	if len(ra.Targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(ra.Targets))
	}
	ta := ra.Targets[0]
	if ta.Address != "10.0.0.5" {
		t.Errorf("Address = %q, want 10.0.0.5", ta.Address)
	}
	// All observed time is UP → availability 1.0 → meets the 99% target.
	if ta.MeetsTarget == nil || !*ta.MeetsTarget {
		t.Errorf("MeetsTarget = %v, want true", ta.MeetsTarget)
	}
}

// ---------------------------------------------------------------------------
// Snapshot "status changed" helpers
// ---------------------------------------------------------------------------

func TestAnyStatusChanged(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		want     *bool
	}{
		{"empty", nil, nil},
		{"single reading", []string{"UP"}, nil},
		{"single reading with no-data gaps", []string{"", "UP", ""}, nil},
		{"two identical", []string{"UP", "UP"}, boolPtr(false)},
		{"two different", []string{"UP", "DOWN"}, boolPtr(true)},
		{"identical ignoring no-data gaps", []string{"UP", "", "UP"}, boolPtr(false)},
		{"differs across a no-data gap", []string{"UP", "", "DOWN"}, boolPtr(true)},
		{"three identical", []string{"UP", "UP", "UP"}, boolPtr(false)},
		{"change on the last day only", []string{"UP", "UP", "DOWN"}, boolPtr(true)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := anyStatusChanged(c.statuses)
			assertOptBoolEqual(t, got, c.want)
		})
	}
}

func TestStatusDiffers(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want *bool
	}{
		{"both empty", "", "", nil},
		{"a empty", "", "UP", nil},
		{"b empty", "UP", "", nil},
		{"equal", "UP", "UP", boolPtr(false)},
		{"different", "UP", "DOWN", boolPtr(true)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := statusDiffers(c.a, c.b)
			assertOptBoolEqual(t, got, c.want)
		})
	}
}

func assertOptBoolEqual(t *testing.T, got, want *bool) {
	t.Helper()
	if (got == nil) != (want == nil) {
		t.Fatalf("got %v, want %v", optBoolStr(got), optBoolStr(want))
	}
	if got != nil && *got != *want {
		t.Fatalf("got %v, want %v", optBoolStr(got), optBoolStr(want))
	}
}

func optBoolStr(v *bool) string {
	if v == nil {
		return "nil"
	}
	if *v {
		return "true"
	}
	return "false"
}

func TestRunAnalysis_DailyReport_StatusChangedFromYesterday(t *testing.T) {
	day := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC) // Wednesday
	start := day
	end := day.AddDate(0, 0, 1)
	now := end.Add(time.Hour)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{
				downSample(day.Add(7*time.Hour + 59*time.Minute)),  // 07:59 — just before the 08:00 snapshot
				downSample(day.Add(19*time.Hour + 59*time.Minute)), // 19:59 — just before the 20:00 snapshot
			}},
		},
		yesterdayStatuses: map[int64]string{1: "UP"},
	}

	cfg := AnalysisConfig{
		ReportType:  TypeDaily,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		Caps:        testCaps(),
		Now:         now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	if len(ra.Targets) != 1 {
		t.Fatalf("got %d targets, want 1", len(ra.Targets))
	}
	ta := ra.Targets[0]
	if ta.MorningStatusChanged == nil || !*ta.MorningStatusChanged {
		t.Errorf("MorningStatusChanged = %v, want true (DOWN today vs UP yesterday)", optBoolStr(ta.MorningStatusChanged))
	}
	if ta.EveningStatusChanged == nil || !*ta.EveningStatusChanged {
		t.Errorf("EveningStatusChanged = %v, want true (DOWN today vs UP yesterday)", optBoolStr(ta.EveningStatusChanged))
	}
}

func TestRunAnalysis_DailyReport_StatusUnchangedFromYesterday(t *testing.T) {
	day := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	start := day
	end := day.AddDate(0, 0, 1)
	now := end.Add(time.Hour)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{upSample(day.Add(7*time.Hour + 59*time.Minute))}},
		},
		yesterdayStatuses: map[int64]string{1: "UP"},
	}

	cfg := AnalysisConfig{
		ReportType:  TypeDaily,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		Caps:        testCaps(),
		Now:         now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	ta := ra.Targets[0]
	if ta.MorningStatusChanged == nil || *ta.MorningStatusChanged {
		t.Errorf("MorningStatusChanged = %v, want false (UP today, UP yesterday)", optBoolStr(ta.MorningStatusChanged))
	}
}

func TestRunAnalysis_WeeklyReport_StatusChangedAcrossDays(t *testing.T) {
	start := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC) // Sunday
	end := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)  // following Sunday
	now := end.Add(time.Hour)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{
				upSample(start.Add(8 * time.Hour)),                    // Sunday 08:00 → UP
				downSample(start.AddDate(0, 0, 1).Add(8 * time.Hour)), // Monday 08:00 → DOWN
			}},
		},
	}

	cfg := AnalysisConfig{
		ReportType:  TypeWeekly,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		Caps:        testCaps(),
		Now:         now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	ta := ra.Targets[0]
	if ta.MorningStatusChanged == nil || !*ta.MorningStatusChanged {
		t.Errorf("MorningStatusChanged = %v, want true (UP Sunday, DOWN Monday)", optBoolStr(ta.MorningStatusChanged))
	}
}

func TestRunAnalysis_WeeklyReport_StatusUnchangedAcrossDays(t *testing.T) {
	start := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)
	now := end.Add(time.Hour)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{
				upSample(start.Add(8 * time.Hour)),
				upSample(start.AddDate(0, 0, 1).Add(8 * time.Hour)),
			}},
		},
	}

	cfg := AnalysisConfig{
		ReportType:  TypeWeekly,
		PeriodStart: start,
		PeriodEnd:   end,
		Location:    time.UTC,
		Timezone:    "UTC",
		Caps:        testCaps(),
		Now:         now,
	}

	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("RunAnalysis: %v", err)
	}
	ta := ra.Targets[0]
	if ta.MorningStatusChanged == nil || *ta.MorningStatusChanged {
		t.Errorf("MorningStatusChanged = %v, want false (UP both days)", optBoolStr(ta.MorningStatusChanged))
	}
}

// ---------------------------------------------------------------------------
// Period classification
// ---------------------------------------------------------------------------

func TestClassifyBucket_Future(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	start := now.Add(time.Hour)
	end := start.Add(24 * time.Hour)
	if got := ClassifyBucket(start, end, now); got != BucketClassFuture {
		t.Fatalf("expected future, got %s", got)
	}
}

func TestClassifyBucket_InProgress(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	start := now.Add(-time.Hour)
	end := now.Add(time.Hour)
	if got := ClassifyBucket(start, end, now); got != BucketClassInProgress {
		t.Fatalf("expected in_progress, got %s", got)
	}
}

func TestClassifyBucket_Complete(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	start := now.Add(-48 * time.Hour)
	end := now.Add(-24 * time.Hour)
	if got := ClassifyBucket(start, end, now); got != BucketClassComplete {
		t.Fatalf("expected complete, got %s", got)
	}
}

func TestUpgradeBucketClass_NoData(t *testing.T) {
	got := UpgradeBucketClass(BucketClassComplete, 0, 0, 0.5)
	if got != BucketClassNoData {
		t.Fatalf("expected no_data, got %s", got)
	}
}

func TestUpgradeBucketClass_CollectionGap(t *testing.T) {
	got := UpgradeBucketClass(BucketClassComplete, 3, 0.1, 0.5)
	if got != BucketClassCollectionGap {
		t.Fatalf("expected collection_gap, got %s", got)
	}
}

func TestUpgradeBucketClass_Complete(t *testing.T) {
	got := UpgradeBucketClass(BucketClassComplete, 10, 0.9, 0.5)
	if got != BucketClassComplete {
		t.Fatalf("expected complete, got %s", got)
	}
}

func TestUpgradeBucketClass_NonCompletePassthrough(t *testing.T) {
	for _, base := range []BucketClass{BucketClassFuture, BucketClassInProgress} {
		got := UpgradeBucketClass(base, 0, 0, 0.5)
		if got != base {
			t.Fatalf("expected %s to pass through, got %s", base, got)
		}
	}
}

// ---------------------------------------------------------------------------
// Finalized-mode rejection
// ---------------------------------------------------------------------------

func TestRunAnalysis_FinalizedRejectsFuturePeriod(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: now.Add(-24 * time.Hour),
		PeriodEnd:   now.Add(time.Hour), // still in the future
		Partial:     false,
		Caps:        testCaps(),
		Now:         now,
	}
	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{}}

	_, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err == nil {
		t.Fatal("expected ErrPeriodNotElapsed, got nil")
	}
	if err != ErrPeriodNotElapsed {
		t.Fatalf("expected ErrPeriodNotElapsed, got %v", err)
	}
}

func TestRunAnalysis_PartialAllowsFuturePeriod(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	cfg := AnalysisConfig{
		ReportType:  "availability_sla",
		PeriodStart: now.Add(-24 * time.Hour),
		PeriodEnd:   now.Add(time.Hour), // not elapsed
		Partial:     true,               // partial = OK
		Caps:        testCaps(),
		Now:         now,
	}
	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: nil}}}

	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ra.IsPartial {
		t.Fatal("expected IsPartial=true")
	}
	if ra.PeriodClass != BucketClassInProgress {
		t.Fatalf("expected period in_progress, got %s", ra.PeriodClass)
	}
}

func TestRunAnalysis_PartialFlagOnCompletePeriodDoesNotMarkPartial(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	cfg := AnalysisConfig{
		ReportType:  TypeWeeklyNetworkHealth,
		PeriodStart: now.Add(-48 * time.Hour),
		PeriodEnd:   now.Add(-24 * time.Hour),
		Partial:     true,
		Caps:        testCaps(),
		Now:         now,
	}
	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: nil}}}

	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.IsPartial {
		t.Fatal("completed periods must not be marked partial only because input partial=true")
	}
	if ra.PeriodClass != BucketClassComplete {
		t.Fatalf("expected period complete, got %s", ra.PeriodClass)
	}
}

// ---------------------------------------------------------------------------
// Duplicate aliases (same target_id, multiple device rows)
// ---------------------------------------------------------------------------

func TestRunAnalysis_DuplicateAliases_DeduplicatesTargets(t *testing.T) {
	// Two devices pointing to the same target.
	scope := testScope(
		scopeEntry{targetID: 42, critical: true, muted: false},
		scopeEntry{targetID: 42, critical: false, muted: true},
	)
	if len(scope.TargetIDs) != 1 || scope.TargetIDs[0] != 42 {
		t.Fatalf("expected 1 deduplicated target, got %v", scope.TargetIDs)
	}
	if len(scope.Devices) != 2 {
		t.Fatalf("expected 2 device aliases, got %d", len(scope.Devices))
	}

	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-24 * time.Hour)
	to := now.Add(-time.Second) // completed

	t1 := from.Add(time.Minute)
	samples := []analytics.Sample{upSample(t1), upSample(t1.Add(time.Minute))}
	store := &mockStore{responses: map[int64]mockResponse{42: {samples: samples}}}

	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Only one TargetAnalysis despite two device aliases.
	if len(ra.Targets) != 1 {
		t.Fatalf("expected 1 target analysis, got %d", len(ra.Targets))
	}
	ta := ra.Targets[0]
	// IsCritical = any(true, false) = true.
	if !ta.IsCritical {
		t.Error("expected IsCritical=true (at least one alias is critical)")
	}
	// IsMuted = all(false, true) = false.
	if ta.IsMuted {
		t.Error("expected IsMuted=false (not all aliases are muted)")
	}
}

func TestRunAnalysis_DuplicateAliases_AllMuted(t *testing.T) {
	// Two aliases, both muted → target IsMuted=true.
	scope := testScope(
		scopeEntry{targetID: 5, muted: true},
		scopeEntry{targetID: 5, muted: true},
	)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)

	store := &mockStore{responses: map[int64]mockResponse{5: {}}}
	cfg := AnalysisConfig{
		ReportType:  "availability_sla",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ra.Targets[0].IsMuted {
		t.Error("expected IsMuted=true when all aliases are muted")
	}
}

// ---------------------------------------------------------------------------
// Empty scope
// ---------------------------------------------------------------------------

func TestRunAnalysis_EmptyScopeAfterFilter_ZeroTargets(t *testing.T) {
	// Scope has one non-critical device; CriticalOnly filter removes it.
	scope := testScope(scopeEntry{targetID: 99, critical: false})
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	cfg := AnalysisConfig{
		ReportType:   "weekly_network_health",
		PeriodStart:  now.Add(-24 * time.Hour),
		PeriodEnd:    now.Add(-time.Second),
		CriticalOnly: true,
		Caps:         testCaps(),
		Now:          now,
	}
	store := &mockStore{}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.TotalTargets != 0 {
		t.Fatalf("expected 0 targets after critical-only filter, got %d", ra.TotalTargets)
	}
	if ra.NetworkAggregate != nil {
		t.Error("expected nil NetworkAggregate for empty scope")
	}
}

// ---------------------------------------------------------------------------
// No-data bucket classification
// ---------------------------------------------------------------------------

func TestRunAnalysis_NoSamples_ClassifiesNoData(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-48 * time.Hour) // two full days in the past
	to := now.Add(-24 * time.Hour)

	scope := testScope(scopeEntry{targetID: 7})
	store := &mockStore{responses: map[int64]mockResponse{7: {samples: nil}}}

	cfg := AnalysisConfig{
		ReportType:  "availability_sla",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]
	if ta.SampleCount != 0 {
		t.Fatalf("expected 0 samples, got %d", ta.SampleCount)
	}
	// Days that are complete with 0 samples → no_data.
	for _, d := range ta.Days {
		if d.Class != BucketClassNoData && d.Class != BucketClassComplete {
			t.Errorf("unexpected class %s for day %s", d.Class, d.Day)
		}
	}
}

// ---------------------------------------------------------------------------
// DST: Israel spring-forward (23-hour day on the last Friday of March)
// ---------------------------------------------------------------------------

func TestRunAnalysis_DST_IsraelSpringForward(t *testing.T) {
	// 2026 Israeli DST starts at 2026-03-27 02:00 → clocks move to 03:00 (23h day).
	il, err := time.LoadLocation("Asia/Jerusalem")
	if err != nil {
		t.Skip("Asia/Jerusalem timezone not available:", err)
	}

	// midnight 27 Mar → midnight 28 Mar in Israel local time
	from := time.Date(2026, 3, 27, 0, 0, 0, 0, il)
	to := time.Date(2026, 3, 28, 0, 0, 0, 0, il)
	now := to.Add(time.Hour) // period has elapsed

	// 10 UP probes spread across the 23-hour day.
	samples := make([]analytics.Sample, 10)
	interval := to.Sub(from) / 11
	for i := range samples {
		samples[i] = upSample(from.Add(interval * time.Duration(i+1)))
	}
	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: samples}}}

	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Location:    il,
		Timezone:    "Asia/Jerusalem",
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("DST RunAnalysis error: %v", err)
	}
	if len(ra.Targets) == 0 {
		t.Fatal("expected at least one target")
	}
	ta := ra.Targets[0]
	// The day is at most 23 h = 82800 s; ObservedSeconds must not exceed it.
	if ta.ObservedSeconds > 82800 {
		t.Fatalf("ObservedSeconds %.0f exceeds 23h (82800 s)", ta.ObservedSeconds)
	}
	if ta.Availability <= 0 {
		t.Fatal("expected positive availability for all-UP probes")
	}
}

// ---------------------------------------------------------------------------
// Current period (in progress)
// ---------------------------------------------------------------------------

func TestRunAnalysis_CurrentPeriod_InProgress(t *testing.T) {
	now := time.Date(2026, 6, 10, 15, 0, 0, 0, time.UTC)
	// Period started at midnight today, ends at midnight tomorrow (not yet).
	from := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 6, 11, 0, 0, 0, 0, time.UTC)

	samples := []analytics.Sample{upSample(from.Add(time.Hour))}
	scope := testScope(scopeEntry{targetID: 3})
	store := &mockStore{responses: map[int64]mockResponse{3: {samples: samples}}}

	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Partial:     true, // must be partial since it's in progress
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.PeriodClass != BucketClassInProgress {
		t.Fatalf("expected in_progress, got %s", ra.PeriodClass)
	}
	// Today's bucket should also be in_progress.
	ta := ra.Targets[0]
	if len(ta.Days) == 0 {
		t.Fatal("expected day buckets")
	}
	found := false
	for _, d := range ta.Days {
		if d.Class == BucketClassInProgress {
			found = true
		}
	}
	if !found {
		t.Error("expected at least one in_progress day bucket")
	}
}

// ---------------------------------------------------------------------------
// Future period
// ---------------------------------------------------------------------------

func TestRunAnalysis_FuturePeriod_AllFutureBuckets(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// Entire period is in the future.
	from := now.Add(24 * time.Hour)
	to := now.Add(48 * time.Hour)

	scope := testScope(scopeEntry{targetID: 11})
	store := &mockStore{responses: map[int64]mockResponse{}}

	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Partial:     true, // needed since period is in the future
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.PeriodClass != BucketClassFuture {
		t.Fatalf("expected future, got %s", ra.PeriodClass)
	}
}

// ---------------------------------------------------------------------------
// Previous-period comparison
// ---------------------------------------------------------------------------

func TestRunAnalysis_Comparison_PrevPeriodFetched(t *testing.T) {
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	// Current week: Jun 7–14.
	from := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)
	// Previous week: May 31 – Jun 7.
	prevFrom := from.Add(-to.Sub(from))

	// Current period: 95% UP.
	var curSamples []analytics.Sample
	for i := 0; i < 100; i++ {
		t2 := from.Add(time.Duration(i) * 90 * time.Minute)
		if i < 95 {
			curSamples = append(curSamples, upSample(t2))
		} else {
			curSamples = append(curSamples, downSample(t2))
		}
	}

	// Previous period: 80% UP.
	var prevSamples []analytics.Sample
	for i := 0; i < 100; i++ {
		t2 := prevFrom.Add(time.Duration(i) * 90 * time.Minute)
		if i < 80 {
			prevSamples = append(prevSamples, upSample(t2))
		} else {
			prevSamples = append(prevSamples, downSample(t2))
		}
	}

	// The mock returns different samples depending on the queried range.
	store := &compareMockStore{
		cur:      curSamples,
		prev:     prevSamples,
		curFrom:  from,
		curTo:    to,
		prevFrom: prevFrom,
		prevTo:   from,
	}

	scope := testScope(scopeEntry{targetID: 20})
	cfg := AnalysisConfig{
		ReportType:        "availability_sla",
		PeriodStart:       from,
		PeriodEnd:         to,
		Caps:              testCaps(),
		IncludeComparison: true,
		Now:               now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]

	if ta.PrevPeriodFrom == nil {
		t.Fatal("expected PrevPeriodFrom to be set")
	}
	if ta.PrevAvailability == nil {
		t.Fatal("expected PrevAvailability to be set")
	}
	if ta.AvailDeltaPct == nil {
		t.Fatal("expected AvailDeltaPct to be set")
	}
	// Delta should be positive (current is better than previous).
	if *ta.AvailDeltaPct <= 0 {
		t.Fatalf("expected positive availability delta, got %.2f", *ta.AvailDeltaPct)
	}
}

// TestRunAnalysis_Comparison_NoPreviousData_SkipsDelta guards against a bug
// where a target with zero rollup rows in the previous period (absent from
// FetchPerTargetRollup's map) had its comparison computed against the map's
// zero value (Availability: 0) instead of being skipped — fabricating a
// misleadingly large "improvement" for e.g. a device that didn't exist yet
// in the previous period.
func TestRunAnalysis_Comparison_NoPreviousData_SkipsDelta(t *testing.T) {
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)
	from := time.Date(2026, 6, 7, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)

	store := &mockStore{
		responses: map[int64]mockResponse{
			1: {samples: []analytics.Sample{upSample(from.Add(time.Hour))}},
		},
	}
	cfg := AnalysisConfig{
		ReportType:        "availability_sla",
		PeriodStart:       from,
		PeriodEnd:         to,
		Caps:              testCaps(),
		IncludeComparison: true,
		Now:               now,
	}
	ra, err := RunAnalysis(context.Background(), store, testScope(scopeEntry{targetID: 1}), cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]
	if ta.PrevAvailability != nil {
		t.Errorf("expected PrevAvailability nil (no previous rollup data), got %v", *ta.PrevAvailability)
	}
	if ta.AvailDeltaPct != nil {
		t.Errorf("expected AvailDeltaPct nil (no previous rollup data), got %v", *ta.AvailDeltaPct)
	}
}

// compareMockStore returns different samples based on the requested time range.
type compareMockStore struct {
	cur, prev        []analytics.Sample
	curFrom, curTo   time.Time
	prevFrom, prevTo time.Time
}

func (m *compareMockStore) FetchPingHistorySamples(_ context.Context, _ int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error) {
	if from.Equal(m.curFrom) && to.Equal(m.curTo) {
		return nil, m.cur, nil
	}
	if from.Equal(m.prevFrom) && to.Equal(m.prevTo) {
		return nil, m.prev, nil
	}
	return nil, nil, nil
}

func (m *compareMockStore) FetchRollupSummary(_ context.Context, _ []int64, _, _ time.Time) (*db.RollupPreviewSummary, error) {
	return &db.RollupPreviewSummary{AvgAvailability: -1}, nil
}

// FetchPerTargetRollup simulates the real rollup table: it derives an actual
// availability fraction from m.prev (rather than returning an empty map),
// so this test exercises the genuine "previous period had real data" path —
// not the coincidental zero-value-as-availability-0 behavior that used to
// mask a bug where absent map entries fabricated a fake comparison.
func (m *compareMockStore) FetchPerTargetRollup(_ context.Context, targetIDs []int64, _, _ time.Time) (map[int64]db.TargetRollupMetrics, error) {
	if len(m.prev) == 0 {
		return map[int64]db.TargetRollupMetrics{}, nil
	}
	up := 0
	for _, s := range m.prev {
		if s.Status == "UP" {
			up++
		}
	}
	metrics := db.TargetRollupMetrics{
		Availability:  float64(up) / float64(len(m.prev)),
		CoverageRatio: 1,
		SampleCount:   len(m.prev),
	}
	out := make(map[int64]db.TargetRollupMetrics, len(targetIDs))
	for _, id := range targetIDs {
		out[id] = metrics
	}
	return out, nil
}

func (m *compareMockStore) FetchDailyRollupRows(_ context.Context, _ []int64, _, _ time.Time) (map[int64][]db.DailyRollupRow, error) {
	return map[int64][]db.DailyRollupRow{}, nil
}

func (m *compareMockStore) FetchBulkPingHistory(_ context.Context, targetIDs []int64, from, to time.Time, _ int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error {
	for _, id := range targetIDs {
		var samples []analytics.Sample
		if from.Equal(m.curFrom) && to.Equal(m.curTo) {
			samples = m.cur
		}
		if err := onTarget(id, nil, samples); err != nil {
			return err
		}
	}
	return nil
}

func (m *compareMockStore) GetTargetIPs(_ context.Context, _ []int64) (map[int64]string, error) {
	return map[int64]string{}, nil
}

func (m *compareMockStore) FetchStatusesAt(_ context.Context, _ []int64, _ time.Time) (map[int64]string, error) {
	return map[int64]string{}, nil
}

// ---------------------------------------------------------------------------
// CriticalOnly filter
// ---------------------------------------------------------------------------

func TestRunAnalysis_CriticalOnlyFilter(t *testing.T) {
	scope := testScope(
		scopeEntry{targetID: 1, critical: true},
		scopeEntry{targetID: 2, critical: false},
		scopeEntry{targetID: 3, critical: true},
	)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)

	store := &mockStore{responses: map[int64]mockResponse{
		1: {samples: []analytics.Sample{upSample(from.Add(time.Minute))}},
		2: {samples: []analytics.Sample{upSample(from.Add(time.Minute))}},
		3: {samples: []analytics.Sample{upSample(from.Add(time.Minute))}},
	}}

	cfg := AnalysisConfig{
		ReportType:   "weekly_network_health",
		PeriodStart:  from,
		PeriodEnd:    to,
		CriticalOnly: true,
		Caps:         testCaps(),
		Now:          now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.TotalTargets != 2 {
		t.Fatalf("expected 2 critical targets, got %d", ra.TotalTargets)
	}
	for _, ta := range ra.Targets {
		if !ta.IsCritical {
			t.Errorf("target %d is not critical but was included", ta.TargetID)
		}
	}
}

// ---------------------------------------------------------------------------
// ExcludeMuted filter
// ---------------------------------------------------------------------------

func TestRunAnalysis_ExcludeMutedFilter(t *testing.T) {
	scope := testScope(
		scopeEntry{targetID: 10, muted: false},
		scopeEntry{targetID: 11, muted: true},
	)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)

	store := &mockStore{responses: map[int64]mockResponse{
		10: {samples: []analytics.Sample{upSample(from.Add(time.Minute))}},
		11: {samples: []analytics.Sample{upSample(from.Add(time.Minute))}},
	}}

	cfg := AnalysisConfig{
		ReportType:   "availability_sla",
		PeriodStart:  from,
		PeriodEnd:    to,
		ExcludeMuted: true,
		Caps:         testCaps(),
		Now:          now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.TotalTargets != 1 {
		t.Fatalf("expected 1 non-muted target, got %d", ra.TotalTargets)
	}
	if ra.Targets[0].TargetID != 10 {
		t.Errorf("expected target 10, got %d", ra.Targets[0].TargetID)
	}
}

// ---------------------------------------------------------------------------
// Baseline classification
// ---------------------------------------------------------------------------

func TestRunAnalysis_Baseline_InsufficientWhenNoHistory(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-24 * time.Hour)
	to := now.Add(-time.Second)

	// Only current-period samples; baseline query returns nothing.
	samples := []analytics.Sample{upSample(from.Add(time.Minute))}
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: samples}}}

	scope := testScope(scopeEntry{targetID: 1})
	cfg := AnalysisConfig{
		ReportType:      "availability_sla",
		PeriodStart:     from,
		PeriodEnd:       to,
		IncludeBaseline: true,
		Caps:            testCaps(),
		Now:             now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]
	if ta.BaselineStatus != string(domain.BaselineStatusInsufficient) {
		t.Fatalf("expected INSUFFICIENT_BASELINE, got %s", ta.BaselineStatus)
	}
}

// ---------------------------------------------------------------------------
// Aggregation version is persisted
// ---------------------------------------------------------------------------

func TestRunAnalysis_AggregationVersionPersisted(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)

	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {}}}
	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.AggregationVersion != ReportsAggregationVersion {
		t.Errorf("expected version %d, got %d", ReportsAggregationVersion, ra.AggregationVersion)
	}
	if len(ra.Targets) > 0 && ra.Targets[0].AggregationVersion != ReportsAggregationVersion {
		t.Errorf("target aggregation version mismatch: %d", ra.Targets[0].AggregationVersion)
	}
}

// ---------------------------------------------------------------------------
// Raw samples opt-in
// ---------------------------------------------------------------------------

func TestRunAnalysis_RawSamplesIncluded(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)

	t1 := from.Add(time.Minute)
	samples := []analytics.Sample{upSample(t1), downSample(t1.Add(5 * time.Minute))}
	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: samples}}}

	cfg := AnalysisConfig{
		ReportType:        "availability_sla",
		PeriodStart:       from,
		PeriodEnd:         to,
		IncludeRawSamples: true,
		Caps:              testCaps(),
		Now:               now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]
	if len(ta.RawSamples) != 2 {
		t.Fatalf("expected 2 raw samples, got %d", len(ta.RawSamples))
	}
	if ta.RawSamples[0].Status != "UP" || ta.RawSamples[1].Status != "DOWN" {
		t.Error("raw samples order or status mismatch")
	}
}

func TestComputeCorrelations_UsesBoundedTimeWindow(t *testing.T) {
	base := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	targets := []TargetAnalysis{
		{
			TargetID: 1,
			Incidents: []IncidentRecord{{
				StartedAt: base,
				Status:    "DOWN",
			}},
		},
		{
			TargetID: 2,
			Incidents: []IncidentRecord{{
				StartedAt: base.Add(-time.Minute),
				Status:    "DOWN",
			}},
		},
		{
			TargetID: 3,
			Incidents: []IncidentRecord{{
				StartedAt: base.Add(-2 * time.Hour),
				Status:    "DOWN",
			}},
		},
	}
	devices := []db.ScopeDevice{
		{TargetID: 1, PanelID: 10, DashboardID: 20},
		{TargetID: 2, PanelID: 10, DashboardID: 20},
		{TargetID: 3, PanelID: 10, DashboardID: 20},
	}

	if err := computeCorrelations(context.Background(), targets, devices); err != nil {
		t.Fatalf("computeCorrelations: %v", err)
	}

	if len(targets[0].Correlations) != 1 {
		t.Fatalf("expected one correlation for target 1, got %d", len(targets[0].Correlations))
	}
	gotRelated := targets[0].Correlations[0].RelatedTargetIDs
	if len(gotRelated) != 1 || gotRelated[0] != 2 {
		t.Fatalf("expected only target 2 inside correlation window, got %v", gotRelated)
	}
}

func TestComputeCorrelations_StopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	targets := []TargetAnalysis{
		{TargetID: 1, Incidents: []IncidentRecord{{StartedAt: time.Now(), Status: "DOWN"}}},
		{TargetID: 2, Incidents: []IncidentRecord{{StartedAt: time.Now(), Status: "DOWN"}}},
	}
	err := computeCorrelations(ctx, targets, []db.ScopeDevice{{TargetID: 1}, {TargetID: 2}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Network aggregate
// ---------------------------------------------------------------------------

func TestRunAnalysis_NetworkAggregate_MultipleTargets(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)
	t1 := from.Add(time.Minute)

	scope := testScope(
		scopeEntry{targetID: 1, critical: true},
		scopeEntry{targetID: 2},
	)
	store := &mockStore{responses: map[int64]mockResponse{
		1: {samples: []analytics.Sample{upSample(t1)}},
		2: {samples: []analytics.Sample{downSample(t1)}},
	}}

	cfg := AnalysisConfig{
		ReportType:  "weekly_network_health",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ra.NetworkAggregate == nil {
		t.Fatal("expected NetworkAggregate to be non-nil")
	}
	if ra.NetworkAggregate.TotalTargets != 2 {
		t.Fatalf("expected 2 targets in network aggregate, got %d", ra.NetworkAggregate.TotalTargets)
	}
}

// ---------------------------------------------------------------------------
// Breach count and threshold breach propagated correctly
// ---------------------------------------------------------------------------

func TestRunAnalysis_BreachCountPropagated(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	from := now.Add(-time.Hour)
	to := now.Add(-time.Second)
	t1 := from.Add(time.Minute)

	lossPct := 20.0 // above degraded threshold 10%
	thresh := &analytics.Thresholds{LossPct: 10, BadLossPct: 50, JitterMs: 100, BadJitterMs: 250}
	s := analytics.Sample{At: t1, Status: "UP", Quality: "DEGRADED", LossPct: &lossPct, Thresholds: thresh}

	scope := testScope(scopeEntry{targetID: 1})
	store := &mockStore{responses: map[int64]mockResponse{1: {samples: []analytics.Sample{s}}}}

	cfg := AnalysisConfig{
		ReportType:  "availability_sla",
		PeriodStart: from,
		PeriodEnd:   to,
		Caps:        testCaps(),
		Now:         now,
	}
	ra, err := RunAnalysis(context.Background(), store, scope, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ta := ra.Targets[0]
	if ta.BreachCount == nil {
		t.Fatal("expected BreachCount to be non-nil for sample with known thresholds")
	}
	if *ta.BreachCount < 1 {
		t.Fatalf("expected at least 1 breach, got %d", *ta.BreachCount)
	}
}
