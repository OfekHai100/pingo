package sched

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"pinger/backend/internal/alerts"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
	"pinger/backend/internal/ping"
)

func TestBuildCycleStatesCreatesAndReusesStatePointers(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{
				Thresholds: config.PingThresholds{
					LossPct:               10,
					BadLossPct:            50,
					JitterMs:              100,
					BadJitterMs:           250,
					SuccessPct:            80,
					LatencyDriftPct:       100,
					BadLatencyDriftPct:    300,
					WindowSize:            3,
					StreakUpToFlick:       3,
					StreakFlickToUp:       3,
					StreakFlickToDown:     1,
					StreakDownToFlick:     1,
					QualityDegradeStreak:  3,
					QualityRecoveryStreak: 3,
				},
			},
		},
		states: make(map[int64]*TargetState),
	}
	scheduler.states[99] = NewTargetState(99, "10.0.0.99", domain.StatusUnknown, domain.QualityGood, testThresholds(3))

	targets := []domain.Target{
		{ID: 1, IP: "10.0.0.1", LastStatus: domain.StatusUp, LastQuality: domain.QualityGood},
		{ID: 2, IP: "10.0.0.2", LastStatus: domain.StatusDown, LastQuality: domain.QualityBad},
	}

	firstCycle := scheduler.buildCycleStates(targets)
	if len(firstCycle) != len(targets) {
		t.Fatalf("first cycle state count = %d, want %d", len(firstCycle), len(targets))
	}
	if len(scheduler.states) != len(targets) {
		t.Fatalf("scheduler state map size = %d, want %d", len(scheduler.states), len(targets))
	}
	if _, ok := scheduler.states[99]; ok {
		t.Fatal("stale target state was not pruned")
	}

	existing := firstCycle[0]
	secondCycle := scheduler.buildCycleStates(targets)
	if got := secondCycle[0]; got != existing {
		t.Fatal("existing target state pointer was replaced instead of reused")
	}
	if len(scheduler.states) != len(targets) {
		t.Fatalf("scheduler state map size after second cycle = %d, want %d", len(scheduler.states), len(targets))
	}
}

func TestCollectDueSnapshotsBurstStateUnderLock(t *testing.T) {
	t.Parallel()

	now := time.Now()
	target := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, testThresholds(1))
	target.NextProbeAt = now.Add(-time.Second)
	scheduler := &Scheduler{
		cfg: &config.Config{Ping: config.PingConfig{Burst: 5, BurstDown: 1}},
		states: map[int64]*TargetState{
			target.ID: target,
		},
	}

	due := scheduler.collectDue(now)
	if len(due) != 1 {
		t.Fatalf("due target count = %d, want 1", len(due))
	}

	scheduler.statesMu.Lock()
	target.Status = domain.StatusUp
	target.consecutiveAliveResults = 1
	scheduler.statesMu.Unlock()

	if got := scheduler.burstForStatus(due[0].status, due[0].inRecovery); got != 1 {
		t.Fatalf("burst from due snapshot = %d, want BurstDown=1", got)
	}
}

func TestStableDownHistorySamplingPreservesCoverageCap(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{IntervalDownMaxSeconds: 60},
		},
	}
	start := time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)
	target := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, testThresholds(1))
	target.LastHistoryAt = start

	unchanged := StateTransition{
		OldStatus:  domain.StatusDown,
		NewStatus:  domain.StatusDown,
		OldQuality: domain.QualityBad,
		NewQuality: domain.QualityBad,
	}

	// The next probe still lands within the 60-second DOWN coverage cap, so
	// persisting this intermediate sample would be redundant.
	target.NextProbeAt = start.Add(55 * time.Second)
	if scheduler.shouldRecordPingHistoryLocked(target, unchanged, start.Add(20*time.Second)) {
		t.Fatal("redundant DOWN sample should be skipped")
	}

	// If skipping would place the next sample beyond the coverage cap, persist
	// now so analytics never classify a synthetic NO_DATA gap.
	target.NextProbeAt = start.Add(75 * time.Second)
	if !scheduler.shouldRecordPingHistoryLocked(target, unchanged, start.Add(40*time.Second)) {
		t.Fatal("DOWN sample must be retained before coverage expires")
	}
	if got := target.LastHistoryAt; !got.Equal(start.Add(40 * time.Second)) {
		t.Fatalf("LastHistoryAt = %s, want %s", got, start.Add(40*time.Second))
	}
}

func TestHistorySamplingAlwaysKeepsTransitionsAndNonDownSamples(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{IntervalDownMaxSeconds: 60},
		},
	}
	start := time.Date(2026, 6, 21, 12, 0, 0, 0, time.UTC)
	target := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, testThresholds(1))
	target.LastHistoryAt = start
	target.NextProbeAt = start.Add(10 * time.Second)

	transition := StateTransition{
		OldStatus:  domain.StatusDown,
		NewStatus:  domain.StatusUp,
		OldQuality: domain.QualityBad,
		NewQuality: domain.QualityGood,
	}
	if !scheduler.shouldRecordPingHistoryLocked(target, transition, start.Add(time.Second)) {
		t.Fatal("status transition must always be retained")
	}

	upUnchanged := StateTransition{
		OldStatus:  domain.StatusUp,
		NewStatus:  domain.StatusUp,
		OldQuality: domain.QualityGood,
		NewQuality: domain.QualityGood,
	}
	if !scheduler.shouldRecordPingHistoryLocked(target, upUnchanged, start.Add(2*time.Second)) {
		t.Fatal("UP samples must remain unchanged by DOWN-only sampling")
	}
}

func TestThresholdsForTargetMergesIPOverride(t *testing.T) {
	t.Parallel()

	jitterOverride := 200.0
	windowOverride := 20
	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{
				Thresholds: config.PingThresholds{
					LossPct:               10,
					BadLossPct:            50,
					JitterMs:              100,
					BadJitterMs:           250,
					SuccessPct:            80,
					LatencyDriftPct:       100,
					BadLatencyDriftPct:    300,
					WindowSize:            10,
					StreakUpToFlick:       3,
					StreakFlickToUp:       3,
					StreakFlickToDown:     1,
					StreakDownToFlick:     1,
					QualityDegradeStreak:  3,
					QualityRecoveryStreak: 3,
				},
				Overrides: map[string]config.PingThresholdOverride{
					"192.168.0.1": {
						JitterMs:   &jitterOverride,
						WindowSize: &windowOverride,
					},
				},
			},
		},
	}

	thresholds := scheduler.thresholdsForTarget(domain.Target{IP: "192.168.0.1"})
	if thresholds.JitterMs != jitterOverride {
		t.Fatalf("jitter threshold = %v, want %v", thresholds.JitterMs, jitterOverride)
	}
	if thresholds.WindowSize != windowOverride {
		t.Fatalf("window size = %d, want %d", thresholds.WindowSize, windowOverride)
	}
	if thresholds.LossPct != 10 {
		t.Fatalf("loss threshold = %v, want inherited 10", thresholds.LossPct)
	}
}

func TestSchedulerHealthReportsHealthyWhenRunning(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{IntervalSeconds: 10},
		},
	}

	now := time.Now()
	scheduler.markRunning(now)

	status := scheduler.Health(now.Add(5 * time.Second))
	if !status.Healthy {
		t.Fatalf("expected scheduler to be healthy, got reason %q", status.Reason)
	}
	if !status.Running {
		t.Fatal("expected scheduler to be running")
	}
}

func TestSchedulerHealthReportsUnhealthyWhenStalled(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{
			Ping: config.PingConfig{IntervalSeconds: 5},
		},
	}

	now := time.Now()
	scheduler.markRunning(now)

	status := scheduler.Health(now.Add(statusThresholdForTest(scheduler) + time.Second))
	if status.Healthy {
		t.Fatal("expected scheduler to be unhealthy when stalled")
	}
	if status.Reason == "" {
		t.Fatal("expected scheduler health to include a reason")
	}
}

func TestAdaptiveHysteresisIgnoresSmallFleetWiggle(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if shouldRecomputeAdaptive(1000, 1050, now.Add(-3*time.Minute), now) {
		t.Fatal("5% target-count wiggle should not trigger recomputation")
	}
}

func TestAdaptiveHysteresisTriggersAtTenPercent(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if !shouldRecomputeAdaptive(1000, 1100, now.Add(-3*time.Minute), now) {
		t.Fatal("10% target-count change should trigger recomputation")
	}
}

func TestAdaptiveHysteresisTriggersAtTierBoundary(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if !shouldRecomputeAdaptive(990, 1005, now.Add(-3*time.Minute), now) {
		t.Fatal("tier boundary crossing should trigger recomputation")
	}
}

func TestAdaptiveHysteresisHonorsRateLimit(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if shouldRecomputeAdaptive(1000, 2000, now.Add(-time.Minute), now) {
		t.Fatal("adaptive recomputation must be rate-limited to once per two minutes")
	}
}

func TestNonAdaptiveIntervalsPreserveStaticConfiguration(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{
		cfg: &config.Config{Ping: config.PingConfig{
			IntervalUpSeconds:         30,
			IntervalFlickeringSeconds: 10,
			IntervalDownMinSeconds:    60,
			IntervalDownMaxSeconds:    60,
		}},
	}
	scheduler.storeIntervals(config.StaticEffectiveIntervals(scheduler.cfg.Ping))

	effective := scheduler.currentIntervals()
	if effective != (config.EffectiveIntervals{UpSec: 30, FlickSec: 10, DownMinSec: 60, DownMaxSec: 60}) {
		t.Fatalf("effective static intervals = %+v", effective)
	}
	if got := scheduler.intervalForStatus(domain.StatusDown); got != 60*time.Second {
		t.Fatalf("DOWN interval = %s, want 60s", got)
	}
	if got := scheduler.intervalForStatus(domain.StatusUnknown); got != 2*time.Second {
		t.Fatalf("UNKNOWN confirmation interval = %s, want 2s", got)
	}
}

func TestPingHistoryStatusForResultUsesKnownStateStatus(t *testing.T) {
	t.Parallel()

	status := pingHistoryStatusForResult(ProbeResult{
		SuccessRate: 0,
		LossPct:     100,
	}, domain.StatusUp, testThresholds(10))

	if status != domain.StatusUp {
		t.Fatalf("history status = %q, want %q", status, domain.StatusUp)
	}
}

func TestPingHistoryStatusForResultPreservesUnknownDuringConfirmation(t *testing.T) {
	t.Parallel()

	status := pingHistoryStatusForResult(ProbeResult{
		SuccessRate: 0,
		LossPct:     100,
	}, domain.StatusUnknown, testThresholds(10))

	if status != domain.StatusUnknown {
		t.Fatalf("history status = %q, want %q", status, domain.StatusUnknown)
	}
}

func TestPingHistoryStatusForResultDerivesFlickeringWhenStateUnknown(t *testing.T) {
	t.Parallel()

	status := pingHistoryStatusForResult(ProbeResult{
		SuccessRate: 0.70,
		LossPct:     30,
	}, "", testThresholds(10))

	if status != domain.StatusFlickering {
		t.Fatalf("history status = %q, want %q", status, domain.StatusFlickering)
	}
}

func TestPingHistoryStatusForResultDerivesUpWhenStateUnknown(t *testing.T) {
	t.Parallel()

	status := pingHistoryStatusForResult(ProbeResult{
		SuccessRate: 1,
		LossPct:     0,
	}, "", testThresholds(10))

	if status != domain.StatusUp {
		t.Fatalf("history status = %q, want %q", status, domain.StatusUp)
	}
}

// TestCheckTargetSkipsMetricsWhenTargetDeletedMidProbe is the regression test
// for the metric-series leak on target deletion: if the target is removed
// from the scheduler's live state map (as db.DeleteTarget's
// metrics.DeleteTargetMetrics call would coincide with) while a probe for it
// is still in flight, the probe's completion must not re-create the deleted
// metric series — otherwise they leak until process restart.
func TestCheckTargetSkipsMetricsWhenTargetDeletedMidProbe(t *testing.T) {
	t.Parallel()

	const targetID int64 = 987654321
	const ip = "10.99.99.99"
	idLabel := idStr(targetID)
	// Ensure a clean slate regardless of prior test runs in this binary.
	metrics.TargetRTT.DeleteLabelValues(idLabel, ip)
	metrics.ProbeAttemptsTotal.DeleteLabelValues(idLabel, "icmp")

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		store:    store,
		cfg:      &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter:  NewSubnetLimiter(1),
		states:   map[int64]*TargetState{},
		protocol: "icmp",
	}

	ts := NewTargetState(targetID, ip, domain.StatusUp, domain.QualityGood, testThresholds(1))
	scheduler.states[targetID] = ts

	// Simulate db.DeleteTarget racing with this in-flight probe: the target
	// is removed from the live state map (as syncTargets would do) at the
	// exact point a real network probe would still be pending.
	scheduler.prober = stubProber{
		successRate: 1, avgLatency: 42, jitterMs: 7,
		beforeReturn: func() {
			scheduler.statesMu.Lock()
			delete(scheduler.states, targetID)
			scheduler.statesMu.Unlock()
		},
	}

	scheduler.checkTarget(context.Background(), ts, nil)

	if existed := metrics.TargetRTT.DeleteLabelValues(idLabel, ip); existed {
		t.Error("TargetRTT series was re-created for a target deleted mid-probe; must stay deleted")
	}
	if existed := metrics.ProbeAttemptsTotal.DeleteLabelValues(idLabel, "icmp"); existed {
		t.Error("ProbeAttemptsTotal series was re-created for a target deleted mid-probe; must stay deleted")
	}
}

// TestCheckTargetWritesMetricsWhenTargetStillTracked is the non-regression
// counterpart: the normal case (target still present in the live state map)
// must still record its metric series as before.
func TestCheckTargetWritesMetricsWhenTargetStillTracked(t *testing.T) {
	t.Parallel()

	const targetID int64 = 987654322
	const ip = "10.99.99.100"
	idLabel := idStr(targetID)
	defer metrics.TargetRTT.DeleteLabelValues(idLabel, ip)
	defer metrics.ProbeAttemptsTotal.DeleteLabelValues(idLabel, "icmp")

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober:   stubProber{successRate: 1, avgLatency: 42, jitterMs: 7},
		store:    store,
		cfg:      &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter:  NewSubnetLimiter(1),
		states:   map[int64]*TargetState{},
		protocol: "icmp",
	}

	ts := NewTargetState(targetID, ip, domain.StatusUp, domain.QualityGood, testThresholds(1))
	scheduler.states[targetID] = ts

	scheduler.checkTarget(context.Background(), ts, nil)

	m := &dto.Metric{}
	if err := metrics.TargetRTT.WithLabelValues(idLabel, ip).Write(m); err != nil {
		t.Fatalf("write TargetRTT: %v", err)
	}
	if got := m.GetGauge().GetValue(); got != 42 {
		t.Errorf("TargetRTT = %v, want 42", got)
	}
}

// TestCheckTargetNoDataSkipsPushPersistenceAndMetrics is the core
// mem-reduction-plan.md Step 7 no-data contract test: a burst with
// UsableEchoes==0 must never reach Push/persistence/history, and must leave
// TargetStatus health state exactly as it was before the probe.
func TestCheckTargetNoDataSkipsPushPersistenceAndMetrics(t *testing.T) {
	t.Parallel()

	const targetID int64 = 987654330
	const ip = "10.99.99.130"
	idLabel := idStr(targetID)
	defer metrics.TargetNoData.DeleteLabelValues(idLabel, ip)

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober: stubProber{noData: true},
		store:  store,
		cfg: &config.Config{Ping: config.PingConfig{
			TimeoutMs: 1200, Burst: 3, IntervalUpSeconds: 30, IntervalDownMaxSeconds: 60,
		}},
		limiter:  NewSubnetLimiter(1),
		states:   map[int64]*TargetState{},
		protocol: "icmp",
	}

	ts := NewTargetState(targetID, ip, domain.StatusUp, domain.QualityGood, testThresholds(1))
	scheduler.states[targetID] = ts
	before := metricCounterValue(t, metrics.ProbeNoDataTotal)

	scheduler.checkTarget(context.Background(), ts, nil)

	if store.updateCalls != 0 {
		t.Errorf("update calls = %d, want 0 (no-data must never persist a live sample)", store.updateCalls)
	}
	if store.transitionCalls != 0 {
		t.Errorf("transition calls = %d, want 0 (no-data must never persist a transition)", store.transitionCalls)
	}
	if ts.Status != domain.StatusUp {
		t.Errorf("status = %q, want unchanged %q (Push must never run on a no-data cycle)", ts.Status, domain.StatusUp)
	}
	// >= rather than == : ProbeNoDataTotal is a package-global counter shared
	// with other t.Parallel() tests in this file that also exercise no-data.
	if got := metricCounterValue(t, metrics.ProbeNoDataTotal); got < before+1 {
		t.Errorf("ProbeNoDataTotal = %v, want >= %v", got, before+1)
	}
	m := &dto.Metric{}
	if err := metrics.TargetNoData.WithLabelValues(idLabel, ip).Write(m); err != nil {
		t.Fatalf("write TargetNoData: %v", err)
	}
	if got := m.GetGauge().GetValue(); got != 1 {
		t.Errorf("TargetNoData gauge = %v, want 1", got)
	}
	if !ts.NextProbeAt.After(time.Now()) {
		t.Error("NextProbeAt was not advanced into the future on a no-data cycle")
	}
	if ts.NoDataStreak != 1 {
		t.Errorf("NoDataStreak = %d, want 1", ts.NoDataStreak)
	}
}

// TestCheckTargetFrozenWhenHostNetworkGateActive verifies the host-network
// freeze gate (SetHostNetworkFreezeGate, driven by internal/hostnet.IsGatewayDown):
// while the host itself has no path to its default gateway, probing must be
// skipped entirely — not merely no-data — so ~all devices don't cascade into
// false DOWN transitions when the real cause is the host's own network.
func TestCheckTargetFrozenWhenHostNetworkGateActive(t *testing.T) {
	t.Parallel()

	const targetID int64 = 987654340
	const ip = "10.99.99.140"

	probeCalls := 0
	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober: stubProber{
			successRate:  0, // would hard-DOWN the target if Push ever ran
			beforeReturn: func() { probeCalls++ },
		},
		store: store,
		cfg: &config.Config{Ping: config.PingConfig{
			TimeoutMs: 1200, Burst: 3, IntervalUpSeconds: 30, IntervalDownMaxSeconds: 60,
		}},
		limiter:  NewSubnetLimiter(1),
		states:   map[int64]*TargetState{},
		protocol: "icmp",
	}
	scheduler.SetHostNetworkFreezeGate(func(ip string) bool { return true })

	ts := NewTargetState(targetID, ip, domain.StatusUp, domain.QualityGood, testThresholds(1))
	scheduler.states[targetID] = ts

	scheduler.checkTarget(context.Background(), ts, nil)

	if probeCalls != 0 {
		t.Errorf("prober was called %d times while frozen, want 0 — probing must be skipped entirely, not just its result discarded", probeCalls)
	}
	if store.updateCalls != 0 || store.transitionCalls != 0 {
		t.Errorf("store calls: update=%d transition=%d, want 0/0 — a frozen cycle must never persist anything", store.updateCalls, store.transitionCalls)
	}
	if ts.Status != domain.StatusUp {
		t.Errorf("status = %q, want unchanged %q (Push must never run while frozen)", ts.Status, domain.StatusUp)
	}
	if !ts.NextProbeAt.After(time.Now()) {
		t.Error("NextProbeAt was not advanced — a frozen target must still be rescheduled so probing resumes on time once unfrozen")
	}
}

// TestCheckTargetNoDataStreakBacksOffAndResets verifies the backoff doubles
// across consecutive no-data cycles (capped at the DOWN max interval) and
// that a subsequent usable probe resets the streak to 0.
func TestCheckTargetNoDataStreakBacksOffAndResets(t *testing.T) {
	t.Parallel()

	const targetID int64 = 987654331
	const ip = "10.99.99.131"
	idLabel := idStr(targetID)
	defer metrics.TargetNoData.DeleteLabelValues(idLabel, ip)
	defer metrics.TargetRTT.DeleteLabelValues(idLabel, ip)
	defer metrics.ProbeAttemptsTotal.DeleteLabelValues(idLabel, "icmp")

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober: stubProber{noData: true},
		store:  store,
		cfg: &config.Config{Ping: config.PingConfig{
			TimeoutMs: 1200, Burst: 3, IntervalDownMinSeconds: 10, IntervalDownMaxSeconds: 10,
		}},
		limiter:  NewSubnetLimiter(1),
		states:   map[int64]*TargetState{},
		protocol: "icmp",
	}

	ts := NewTargetState(targetID, ip, domain.StatusDown, domain.QualityBad, testThresholds(1))
	scheduler.states[targetID] = ts

	scheduler.checkTarget(context.Background(), ts, nil)
	if ts.NoDataStreak != 1 {
		t.Fatalf("after 1st no-data cycle: NoDataStreak = %d, want 1", ts.NoDataStreak)
	}
	firstBackoff := time.Until(ts.NextProbeAt)

	scheduler.checkTarget(context.Background(), ts, nil)
	if ts.NoDataStreak != 2 {
		t.Fatalf("after 2nd no-data cycle: NoDataStreak = %d, want 2", ts.NoDataStreak)
	}
	secondBackoff := time.Until(ts.NextProbeAt)
	if secondBackoff <= firstBackoff {
		t.Errorf("backoff did not increase: first=%s second=%s, want second > first", firstBackoff, secondBackoff)
	}

	// A usable probe must reset the streak, even though this scheduler has no
	// real store/persistence wiring beyond the stub.
	scheduler.prober = stubProber{successRate: 1, avgLatency: 5, jitterMs: 1}
	scheduler.checkTarget(context.Background(), ts, nil)
	if ts.NoDataStreak != 0 {
		t.Errorf("NoDataStreak after a usable probe = %d, want 0", ts.NoDataStreak)
	}
}

func metricCounterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := c.Write(m); err != nil {
		t.Fatalf("write counter: %v", err)
	}
	return m.GetCounter().GetValue()
}

func TestCheckTargetPersistsLiveSampleWithoutTransition(t *testing.T) {
	t.Parallel()

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober:  stubProber{successRate: 1, avgLatency: 42, jitterMs: 7},
		store:   store,
		cfg:     &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter: NewSubnetLimiter(1),
	}

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(1))
	scheduler.checkTarget(context.Background(), ts, nil)

	if store.updateCalls != 1 {
		t.Fatalf("update calls = %d, want 1", store.updateCalls)
	}
	if store.transitionCalls != 0 {
		t.Fatalf("transition calls = %d, want 0", store.transitionCalls)
	}
	if store.lastUpdate.status != domain.StatusUp {
		t.Fatalf("persisted status = %q, want %q", store.lastUpdate.status, domain.StatusUp)
	}
	if store.lastUpdate.quality != domain.QualityGood {
		t.Fatalf("persisted quality = %q, want %q", store.lastUpdate.quality, domain.QualityGood)
	}
	if store.lastUpdate.latencyMs != 42 || store.lastUpdate.lossPct != 0 || store.lastUpdate.jitterMs != 7 {
		t.Fatalf("persisted sample = %+v, want latency=42 loss=0 jitter=7", store.lastUpdate)
	}
}

func TestCheckTargetPersistsTransitionThroughTransitionPath(t *testing.T) {
	t.Parallel()

	store := &stubSchedulerStore{}
	scheduler := &Scheduler{
		prober:  stubProber{successRate: 0, avgLatency: 0, jitterMs: 0},
		store:   store,
		cfg:     &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter: NewSubnetLimiter(1),
	}

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, testThresholds(1))
	scheduler.checkTarget(context.Background(), ts, nil)

	if store.updateCalls != 1 {
		t.Fatalf("first confirmation update calls = %d, want 1", store.updateCalls)
	}
	if store.transitionCalls != 0 {
		t.Fatalf("first confirmation transition calls = %d, want 0", store.transitionCalls)
	}

	scheduler.checkTarget(context.Background(), ts, nil)

	if store.updateCalls != 1 {
		t.Fatalf("update calls after confirmation = %d, want 1", store.updateCalls)
	}
	if store.transitionCalls != 1 {
		t.Fatalf("transition calls = %d, want 1", store.transitionCalls)
	}
	if store.lastTransition.target.Status != domain.StatusDown {
		t.Fatalf("transition status = %q, want %q", store.lastTransition.target.Status, domain.StatusDown)
	}
	if store.lastTransition.target.Quality != domain.QualityBad {
		t.Fatalf("transition quality = %q, want %q", store.lastTransition.target.Quality, domain.QualityBad)
	}
}

func TestCheckTargetNotifiesCriticalDevicesOnStatusChange(t *testing.T) {
	t.Parallel()

	store := &stubSchedulerStore{
		devices: []domain.Device{
			{ID: 1, Name: "Critical router", Type: "Router", IsCritical: true, TargetID: 10, PanelID: 3, PanelName: "Core", DashboardID: 2, DashboardName: "NOC"},
			{ID: 2, Name: "Normal router", Type: "Router", IsCritical: false, TargetID: 10},
			{ID: 3, Name: "Muted router", Type: "Router", IsCritical: true, NotificationsMuted: true, TargetID: 10},
		},
	}
	notifier := &stubCriticalNotifier{enabled: true}
	scheduler := &Scheduler{
		prober:   stubProber{successRate: 1, avgLatency: 12, jitterMs: 3},
		store:    store,
		notifier: notifier,
		cfg:      &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter:  NewSubnetLimiter(1),
	}

	thresholds := testThresholds(1)
	thresholds.StreakFlickToUp = 1
	ts := NewTargetState(10, "10.0.0.10", domain.StatusFlickering, domain.QualityGood, thresholds)
	scheduler.checkTarget(context.Background(), ts, nil)

	if store.devicesForTargetCalls != 1 {
		t.Fatalf("devices lookup calls = %d, want 1", store.devicesForTargetCalls)
	}
	if len(notifier.events) != 1 {
		t.Fatalf("notified events = %d, want 1", len(notifier.events))
	}
	event := notifier.events[0]
	if event.Device.ID != 1 {
		t.Fatalf("notified device id = %d, want 1", event.Device.ID)
	}
	if event.PrevStatus != domain.StatusFlickering || event.NewStatus != domain.StatusUp {
		t.Fatalf("notified statuses = %s -> %s, want FLICKERING -> UP", event.PrevStatus, event.NewStatus)
	}
}

func TestCheckTargetSkipsCriticalCallbackOnQualityOnlyChange(t *testing.T) {
	t.Parallel()

	store := &stubSchedulerStore{
		devices: []domain.Device{{ID: 1, Name: "Critical router", IsCritical: true, TargetID: 10}},
	}
	notifier := &stubCriticalNotifier{enabled: true}
	scheduler := &Scheduler{
		prober:   stubProber{successRate: 1, avgLatency: 20, jitterMs: 150},
		store:    store,
		notifier: notifier,
		cfg:      &config.Config{Ping: config.PingConfig{TimeoutMs: 1200, Burst: 3}},
		limiter:  NewSubnetLimiter(1),
	}

	ts := NewTargetState(10, "10.0.0.10", domain.StatusUp, domain.QualityGood, Thresholds{
		LossPct:               10,
		BadLossPct:            50,
		JitterMs:              100,
		BadJitterMs:           250,
		SuccessPct:            80,
		LatencyDriftPct:       100,
		BadLatencyDriftPct:    300,
		WindowSize:            1,
		StreakUpToFlick:       3,
		StreakFlickToUp:       3,
		StreakFlickToDown:     1,
		StreakDownToFlick:     1,
		QualityDegradeStreak:  1,
		QualityRecoveryStreak: 3,
	})
	scheduler.checkTarget(context.Background(), ts, nil)

	if store.devicesForTargetCalls != 0 {
		t.Fatalf("devices lookup calls = %d, want 0", store.devicesForTargetCalls)
	}
	if len(notifier.events) != 0 {
		t.Fatalf("notified events = %d, want 0", len(notifier.events))
	}
}

func statusThresholdForTest(s *Scheduler) time.Duration {
	return s.staleAfter()
}

type stubProber struct {
	successRate float64
	avgLatency  int
	jitterMs    int
	// noData simulates a zero-usable-echo burst (mem-reduction-plan.md Step
	// 7's no-data contract) — UsableEchoes/SentEchoes report 0 instead of
	// defaulting to burst. Existing tests all leave this false, so they keep
	// getting a "fully usable" outcome unchanged.
	noData bool
	// beforeReturn, if set, runs just before Probe returns — lets a test
	// mutate scheduler state (e.g. simulate a concurrent target deletion)
	// at the exact point a real in-flight network probe would still be
	// pending.
	beforeReturn func()
}

func (p stubProber) Probe(ctx context.Context, ip string, timeoutMs int, burst int) ping.ProbeOutcome {
	if p.beforeReturn != nil {
		p.beforeReturn()
	}
	if p.noData {
		return ping.ProbeOutcome{}
	}
	return ping.ProbeOutcome{
		SuccessRate:  p.successRate,
		AvgLatencyMs: p.avgLatency,
		JitterMs:     p.jitterMs,
		SentEchoes:   normalizeBurstForTest(burst),
		UsableEchoes: normalizeBurstForTest(burst),
	}
}

func normalizeBurstForTest(burst int) int {
	if burst <= 0 {
		return 1
	}
	return burst
}

type stubSchedulerStore struct {
	updateCalls           int
	transitionCalls       int
	devicesForTargetCalls int
	devices               []domain.Device
	lastUpdate            struct {
		id        int64
		status    string
		quality   domain.QualityLevel
		latencyMs int
		lossPct   float32
		jitterMs  int
	}
	lastTransition struct {
		target    db.TargetTransition
		prev      db.TargetTransition
		oneBefore *domain.OneBefore
	}
}

func (s *stubSchedulerStore) ListTargetsCached(ctx context.Context) []domain.Target {
	return nil
}

func (s *stubSchedulerStore) UpdateTransitionOneBefore(_ context.Context, _ int64, _ *domain.OneBefore) error {
	return nil
}

func (s *stubSchedulerStore) PersistStatusTransition(ctx context.Context, target, prev db.TargetTransition, oneBefore *domain.OneBefore) (int64, error) {
	s.transitionCalls++
	s.lastTransition.target = target
	s.lastTransition.prev = prev
	s.lastTransition.oneBefore = oneBefore
	return 1, nil
}

func (s *stubSchedulerStore) UpdateTargetStatus(ctx context.Context, id int64, status string, quality domain.QualityLevel, latencyMs int, lossPct float32, jitterMs int) error {
	s.updateCalls++
	s.lastUpdate.id = id
	s.lastUpdate.status = status
	s.lastUpdate.quality = quality
	s.lastUpdate.latencyMs = latencyMs
	s.lastUpdate.lossPct = lossPct
	s.lastUpdate.jitterMs = jitterMs
	return nil
}

func (s *stubSchedulerStore) WritePingHistoryBatch(ctx context.Context, rows []db.PingSample) error {
	return nil
}

func (s *stubSchedulerStore) FindTargetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	return nil, nil
}

func (s *stubSchedulerStore) DevicesForTarget(ctx context.Context, targetID int64) ([]domain.Device, error) {
	s.devicesForTargetCalls++
	return s.devices, nil
}

type stubCriticalNotifier struct {
	enabled bool
	events  []alerts.StatusChangeEvent
}

func (n *stubCriticalNotifier) Enabled() bool {
	return n.enabled
}

func (n *stubCriticalNotifier) NotifyCriticalStatusChangeAsync(ctx context.Context, event alerts.StatusChangeEvent) {
	n.events = append(n.events, event)
}
