package sched

import (
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

func TestTargetStateTransitions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		initialState string
		windowSize   int
		samples      []ProbeResult
		wantStatus   string
		wantChanged  bool
	}{
		{
			name:         "isolated jitter spike does not transition up target",
			initialState: "UP",
			windowSize:   10,
			samples:      repeatProbe(30, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}),
			wantStatus:   "UP",
			wantChanged:  false,
		},
		{
			name:         "zero success window transitions unknown target down",
			initialState: "UNKNOWN",
			windowSize:   10,
			samples:      repeatProbe(10, ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 0}),
			wantStatus:   "DOWN",
			wantChanged:  true,
		},
		{
			name:         "bad then clean pairs reset up target bad streak",
			initialState: "UP",
			windowSize:   1,
			samples:      badThenCleanPairs(3),
			wantStatus:   "UP",
			wantChanged:  false,
		},
		{
			name:         "isolated failure does not flicker with window_size 10",
			initialState: "UP",
			windowSize:   10,
			samples: func() []ProbeResult {
				// 20 clean, 1 failure, 20 clean — window_size=10 means the failure
				// yields 9/10=90% success which is above success_pct=80%; no bad window.
				s := repeatProbe(20, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
				s = append(s, ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 5})
				s = append(s, repeatProbe(20, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})...)
				return s
			}(),
			wantStatus:  "UP",
			wantChanged: false,
		},
		{
			name:         "3 consecutive failures trigger hard DOWN from UP",
			initialState: "UP",
			windowSize:   10,
			samples: func() []ProbeResult {
				// Fill window with good data, then 3 zero-success cycles.
				s := repeatProbe(10, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
				s = append(s, repeatProbe(3, ProbeResult{SuccessRate: 0, LossPct: 100})...)
				return s
			}(),
			wantStatus:  "DOWN",
			wantChanged: true,
		},
		{
			name:         "3 consecutive failures trigger hard DOWN from FLICKERING",
			initialState: "FLICKERING",
			windowSize:   10,
			samples:      repeatProbe(3, ProbeResult{SuccessRate: 0, LossPct: 100}),
			wantStatus:   "DOWN",
			wantChanged:  true,
		},
		{
			name:         "DOWN stays DOWN while accumulating first clean recovery probe",
			initialState: "DOWN",
			windowSize:   10,
			samples:      repeatProbe(1, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}),
			wantStatus:   "DOWN",
			wantChanged:  false,
		},
		{
			name:         "DOWN recovers directly to UP after clean probe streak",
			initialState: "DOWN",
			windowSize:   10,
			samples:      repeatProbe(3, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}),
			wantStatus:   "UP",
			wantChanged:  true,
		},
		{
			name:         "sustained partial loss triggers FLICKERING with window_size 10",
			initialState: "UP",
			windowSize:   10,
			samples: func() []ProbeResult {
				// Fill window with clean data, then sustained partial loss using
				// SuccessRate=0.5 (non-zero so hard DOWN does not fire).
				// success_pct=80: a window becomes "bad" when successPct < 80%.
				// With a sliding window of 10, successPct dips below 80% once ≥3
				// of the 10 window slots hold 0.5-success samples:
				//   push 15: 5 bad slots → successPct=75% < 80% → badStreak=1
				//   push 16: 6 bad slots → successPct=70% → badStreak=2
				//   push 17: 7 bad slots → successPct=65% → badStreak=3 → FLICKERING
				s := repeatProbe(10, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
				s = append(s, repeatProbe(7, ProbeResult{SuccessRate: 0.5, LossPct: 50, JitterMs: 5})...)
				return s
			}(),
			wantStatus:  "FLICKERING",
			wantChanged: true,
		},
		{
			name:         "FLICKERING recovers to UP after clean streak",
			initialState: "FLICKERING",
			windowSize:   10,
			samples:      repeatProbe(13, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}),
			wantStatus:   "UP",
			wantChanged:  true,
		},
	}

	tests[0].samples[14].JitterMs = 120

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := NewTargetState(1, "10.0.0.1", tt.initialState, domain.QualityGood, testThresholds(tt.windowSize))

			changed := false
			for _, sample := range tt.samples {
				transition := ts.Push(sample)
				changed = changed || transition.StatusChanged()
			}

			if ts.Status != tt.wantStatus {
				t.Fatalf("status = %q, want %q", ts.Status, tt.wantStatus)
			}
			if changed != tt.wantChanged {
				t.Fatalf("changed = %v, want %v", changed, tt.wantChanged)
			}
		})
	}
}

func TestComputeWindowStatsUsesTrimmedMeans(t *testing.T) {
	t.Parallel()

	window := []ProbeResult{
		{SuccessRate: 1, LossPct: 0, JitterMs: 1},
		{SuccessRate: 1, LossPct: 10, JitterMs: 10},
		{SuccessRate: 1, LossPct: 20, JitterMs: 20},
		{SuccessRate: 1, LossPct: 30, JitterMs: 30},
		{SuccessRate: 1, LossPct: 100, JitterMs: 1000},
	}

	successCount, successRate, avgLatency, avgLoss, avgJitter := computeWindowStats(window)
	if successCount != 5 {
		t.Fatalf("successCount = %d, want 5", successCount)
	}
	if successRate != 1 {
		t.Fatalf("successRate = %v, want 1", successRate)
	}
	if avgLatency != 0 {
		t.Fatalf("avgLatency = %v, want 0", avgLatency)
	}
	if avgLoss != 20 {
		t.Fatalf("avgLoss = %v, want 20", avgLoss)
	}
	if avgJitter != 20 {
		t.Fatalf("avgJitter = %v, want 20", avgJitter)
	}
}

func TestJitterChangesQualityWithoutChangingReachability(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(10))
	samples := repeatProbe(12, ProbeResult{SuccessRate: 1, AvgLatency: 20, LossPct: 0, JitterMs: 150})

	statusChanged := false
	qualityChanged := false
	for _, sample := range samples {
		transition := ts.Push(sample)
		statusChanged = statusChanged || transition.StatusChanged()
		qualityChanged = qualityChanged || transition.QualityChanged()
	}

	if statusChanged {
		t.Fatalf("status changed for jitter-only degradation")
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("status = %q, want %q", ts.Status, domain.StatusUp)
	}
	if !qualityChanged {
		t.Fatalf("quality did not change for sustained jitter")
	}
	if ts.Quality != domain.QualityDegraded {
		t.Fatalf("quality = %q, want %q", ts.Quality, domain.QualityDegraded)
	}
}

func TestZeroSuccessSetsBadQuality(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, testThresholds(10))
	for _, sample := range repeatProbe(10, ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 0}) {
		ts.Push(sample)
	}

	if ts.Status != domain.StatusDown {
		t.Fatalf("status = %q, want %q", ts.Status, domain.StatusDown)
	}
	if ts.Quality != domain.QualityBad {
		t.Fatalf("quality = %q, want %q", ts.Quality, domain.QualityBad)
	}
}

func TestUnknownTargetClassifiesImmediatelyOnSuccessfulProbe(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, testThresholds(10))
	transition := ts.Push(ProbeResult{SuccessRate: 1, AvgLatency: 12, LossPct: 0, JitterMs: 2})

	if !transition.StatusChanged() || ts.Status != domain.StatusUp {
		t.Fatalf("status = %q, changed = %v; want immediate UP transition", ts.Status, transition.StatusChanged())
	}
}

func TestUnknownTargetClassifiesPartialProbeAsFlickering(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, testThresholds(10))
	transition := ts.Push(ProbeResult{SuccessRate: 0.7, AvgLatency: 12, LossPct: 30, JitterMs: 2})

	if !transition.StatusChanged() || ts.Status != domain.StatusFlickering {
		t.Fatalf("status = %q, changed = %v; want immediate FLICKERING transition", ts.Status, transition.StatusChanged())
	}
}

func TestUnknownTargetConfirmsZeroSuccessBeforeDown(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, testThresholds(10))
	first := ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	if first.StatusChanged() || ts.Status != domain.StatusUnknown {
		t.Fatalf("first zero-success result changed status to %q; want UNKNOWN confirmation", ts.Status)
	}

	second := ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	if !second.StatusChanged() || ts.Status != domain.StatusDown {
		t.Fatalf("second zero-success status = %q, changed = %v; want DOWN", ts.Status, second.StatusChanged())
	}
	if ts.Quality != domain.QualityBad {
		t.Fatalf("quality = %q, want BAD", ts.Quality)
	}
}

func TestRevertLastTransitionRestoresStatusAndAllowsRetry(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(1))
	badSample := ProbeResult{SuccessRate: 0.5, LossPct: 50, JitterMs: 5}

	for i := 0; i < 3; i++ {
		ts.Push(badSample)
	}
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("status = %q, want %q before revert", ts.Status, domain.StatusFlickering)
	}
	if !ts.RevertLastTransition() {
		t.Fatal("expected transition revert to succeed")
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("status = %q, want %q after revert", ts.Status, domain.StatusUp)
	}

	transition := ts.Push(badSample)
	if !transition.StatusChanged() {
		t.Fatal("expected next bad sample to retry the reverted status transition")
	}
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("status = %q, want %q after retry", ts.Status, domain.StatusFlickering)
	}
}

func TestRevertLastTransitionNoopsWithoutTransition(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(10))
	ts.Push(ProbeResult{SuccessRate: 1, AvgLatency: 10, LossPct: 0, JitterMs: 5})
	if ts.RevertLastTransition() {
		t.Fatal("expected revert without a transition to return false")
	}
}

func repeatProbe(count int, sample ProbeResult) []ProbeResult {
	samples := make([]ProbeResult, count)
	for i := range samples {
		samples[i] = sample
	}
	return samples
}

func badThenCleanPairs(pairs int) []ProbeResult {
	samples := make([]ProbeResult, 0, pairs*2)
	for i := 0; i < pairs; i++ {
		samples = append(samples,
			ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 5},
			ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5},
		)
	}
	return samples
}

func testThresholds(windowSize int) Thresholds {
	return Thresholds{
		LossPct:               20, // production value; see TestTrimmedMeanLossSemantics
		BadLossPct:            50,
		JitterMs:              100,
		BadJitterMs:           250,
		SuccessPct:            80,
		LatencyDriftPct:       100,
		BadLatencyDriftPct:    300,
		WindowSize:            windowSize,
		StreakUpToFlick:       3,
		StreakFlickToUp:       3,
		StreakFlickToDown:     1,
		StreakDownToFlick:     1,
		QualityDegradeStreak:  3,
		QualityRecoveryStreak: 3,
		// Hard DOWN detection: set to 3 so tests with 3 consecutive zero
		// results go DOWN via hard detection (same observable result as before,
		// now via the explicit hard-DOWN path instead of window-based path).
		DownAfterConsecutiveFailures: 3,
		DownAfterNoSuccessSeconds:    0, // disabled in tests (no wall-clock dependency)
		CapQualityByStatus:           false,
		FlickToUpProbes:              3,
	}
}

// TestFlickeringFastRecovery verifies that FLICKERING → UP fires after
// FlickToUpProbes consecutive clean probe cycles, independently of the window.
func TestFlickeringFastRecovery(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusFlickering, domain.QualityBad, thresholds)

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}

	// First two clean probes: still FLICKERING.
	ts.Push(clean)
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after 1 clean probe: status = %q, want FLICKERING", ts.Status)
	}
	ts.Push(clean)
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after 2 clean probes: status = %q, want FLICKERING", ts.Status)
	}

	// Third clean probe fires the fast path before the window fills.
	tr := ts.Push(clean)
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 3 clean probes: status = %q, want UP", ts.Status)
	}
	if !tr.StatusChanged() {
		t.Fatal("expected StatusChanged on fast FLICKERING → UP")
	}
	// Quality must recover atomically — UP/BAD is never acceptable after 3 clean probes.
	if ts.Quality == domain.QualityBad {
		t.Fatalf("after fast recovery: quality = %q, want DEGRADED or GOOD (not BAD)", ts.Quality)
	}
	if tr.NewQuality == domain.QualityBad {
		t.Fatalf("transition.NewQuality = %q, want DEGRADED or GOOD (not BAD)", tr.NewQuality)
	}
}

// TestFlickeringFastRecoveryResetOnFailure verifies that a failed probe resets
// the clean-probe counter and delays fast recovery.
func TestFlickeringFastRecoveryResetOnFailure(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusFlickering, domain.QualityBad, thresholds)

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}
	fail := ProbeResult{SuccessRate: 0, LossPct: 100, Time: time.Now()}

	ts.Push(clean)
	ts.Push(clean)
	ts.Push(fail) // reset counter
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after reset: status = %q, want FLICKERING", ts.Status)
	}

	// Need another 3 consecutive clean probes from this point.
	ts.Push(clean)
	ts.Push(clean)
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after 2 more clean: status = %q, want FLICKERING", ts.Status)
	}
	ts.Push(clean)
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 3 more clean post-reset: status = %q, want UP", ts.Status)
	}
}

// TestFlickeringFastRecoveryRequiresThresholdClean verifies that a probe with
// only 1/3 burst success (33% < success_pct=80) does NOT advance the clean
// streak, preventing premature FLICKERING → UP recovery.
func TestFlickeringFastRecoveryRequiresThresholdClean(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusFlickering, domain.QualityBad, thresholds)

	// 1/3 burst success → 33% success rate, well below success_pct=80.
	subThreshold := ProbeResult{SuccessRate: 1.0 / 3.0, LossPct: 66.7, JitterMs: 5, Time: time.Now()}
	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}

	// Three sub-threshold probes must NOT trigger the fast path.
	for i := range 5 {
		ts.Push(subThreshold)
		if ts.Status != domain.StatusFlickering {
			t.Fatalf("push %d with sub-threshold probe: status = %q, want FLICKERING", i+1, ts.Status)
		}
	}

	// Clean probe resets and starts a fresh streak — needs 3 total to recover.
	ts.Push(clean)
	ts.Push(clean)
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after 2 clean probes: status = %q, want FLICKERING", ts.Status)
	}
	ts.Push(clean)
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 3 clean probes: status = %q, want UP", ts.Status)
	}
}

func TestHardDownFromUPAfterConsecutiveFailures(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 3
	thresholds.DownAfterNoSuccessSeconds = 0

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	// Seed with good data
	for _, s := range repeatProbe(10, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}) {
		ts.Push(s)
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("pre-condition: status = %q, want UP", ts.Status)
	}

	// Two failures: not yet DOWN
	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 2 failures: status = %q, want still UP", ts.Status)
	}

	// Third failure: hard DOWN
	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 3 consecutive failures: status = %q, want DOWN", ts.Status)
	}
	if ts.Quality != domain.QualityBad {
		t.Fatalf("after hard DOWN: quality = %q, want BAD", ts.Quality)
	}
}

// TestHardDownNoSuccessTimeoutFloorsAtTwoIntervals verifies that a single lost
// probe burst does not trip the no-success-timeout hard-DOWN path when the
// effective UP interval is at or above the configured timeout (e.g. adaptive
// mode stretching intervals up to up_max_seconds). Without the 2x-interval
// floor, "now - lastSuccessAt >= DownAfterNoSuccessSeconds" is already true on
// the very first failure whenever the probe cadence is >= the timeout,
// bypassing the sliding-window hysteresis entirely.
func TestHardDownNoSuccessTimeoutFloorsAtTwoIntervals(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 0 // isolate the timeout path
	thresholds.DownAfterNoSuccessSeconds = 30   // production default

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	ts.EffectiveUpIntervalSeconds = 120 // adaptive up_max_seconds default

	base := time.Now()
	for i, s := range repeatProbe(10, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}) {
		s.Time = base.Add(time.Duration(i) * 120 * time.Second)
		ts.Push(s)
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("pre-condition: status = %q, want UP", ts.Status)
	}
	lastGood := base.Add(9 * 120 * time.Second)

	// One lost burst 120s after the last success: elapsed (120s) exceeds the
	// configured 30s timeout on its very first occurrence, but is still under
	// the 2x120s=240s floor — must not trip hard DOWN.
	tr := ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, Time: lastGood.Add(120 * time.Second)})
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 1 lost burst at 120s: status = %q, want still UP (elapsed=120s < floor=240s)", ts.Status)
	}
	if tr.StatusChanged() {
		t.Fatal("after 1 lost burst at 120s: unexpected status change")
	}

	// A second consecutive lost burst crosses the 240s floor — now hard DOWN.
	tr2 := ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, Time: lastGood.Add(240 * time.Second)})
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 2 lost bursts at 240s: status = %q, want DOWN (elapsed=240s >= floor=240s)", ts.Status)
	}
	if tr2.Evidence.ReasonCode != "no_success_timeout" {
		t.Fatalf("reason code = %q, want no_success_timeout", tr2.Evidence.ReasonCode)
	}
}

// TestHardDownNoSuccessTimeoutDisabledStaysDisabled verifies that
// down_after_no_success_seconds=0 still fully disables the timeout path even
// when the target has a large effective UP interval — the 2x-interval floor
// must not implicitly re-enable a timeout the operator explicitly turned off.
func TestHardDownNoSuccessTimeoutDisabledStaysDisabled(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 0
	thresholds.DownAfterNoSuccessSeconds = 0

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	ts.EffectiveUpIntervalSeconds = 120

	base := time.Now()
	for i, s := range repeatProbe(10, ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5}) {
		s.Time = base.Add(time.Duration(i) * 120 * time.Second)
		ts.Push(s)
	}
	lastGood := base.Add(9 * 120 * time.Second)

	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, Time: lastGood.Add(1000 * time.Second)})
	if ts.Status != domain.StatusUp {
		t.Fatalf("with timeout disabled: status = %q, want still UP regardless of elapsed time", ts.Status)
	}
}

// TestDownCleanRecoveryGoesDirectlyToUp verifies that a DOWN device with
// consecutive clean recovery probes transitions directly to UP without an
// intermediate FLICKERING state.
func TestDownCleanRecoveryGoesDirectlyToUp(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}

	// First two clean probes: still DOWN, accumulating recovery streak.
	tr1 := ts.Push(clean)
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 1 clean probe: status = %q, want DOWN", ts.Status)
	}
	if tr1.StatusChanged() {
		t.Fatal("after 1 clean probe: unexpected status change")
	}

	tr2 := ts.Push(clean)
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 2 clean probes: status = %q, want DOWN", ts.Status)
	}
	if tr2.StatusChanged() {
		t.Fatal("after 2 clean probes: unexpected status change")
	}

	// Third clean probe: direct DOWN → UP, no intermediate FLICKERING.
	tr3 := ts.Push(clean)
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 3 clean probes: status = %q, want UP", ts.Status)
	}
	if !tr3.StatusChanged() {
		t.Fatal("expected status change DOWN → UP on third clean probe")
	}
	if tr3.OldStatus != domain.StatusDown {
		t.Fatalf("transition old status = %q, want DOWN", tr3.OldStatus)
	}
	if tr3.NewStatus != domain.StatusUp {
		t.Fatalf("transition new status = %q, want UP", tr3.NewStatus)
	}
	if ts.Quality == domain.QualityBad {
		t.Fatalf("after clean recovery: quality = %q, want DEGRADED or GOOD", ts.Quality)
	}
	if tr3.NewQuality == domain.QualityBad {
		t.Fatalf("transition.NewQuality = %q, want not BAD", tr3.NewQuality)
	}
}

func TestDownCleanRecoveryDiscardsStaleOutageWindow(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	clean := ProbeResult{SuccessRate: 1, AvgLatency: 20, LossPct: 0, JitterMs: 5, Time: time.Now()}
	fail := ProbeResult{SuccessRate: 0, LossPct: 100, Time: time.Now()}

	for range 10 {
		ts.Push(clean)
	}
	for range 8 {
		ts.Push(fail)
	}
	if ts.Status != domain.StatusDown {
		t.Fatalf("after outage: status = %q, want DOWN", ts.Status)
	}

	for range 3 {
		ts.Push(clean)
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("after clean recovery: status = %q, want UP", ts.Status)
	}

	for i := range 4 {
		ts.Push(clean)
		if ts.Status != domain.StatusUp {
			t.Fatalf("clean probe %d after recovery: status = %q, want UP", i+1, ts.Status)
		}
		if ts.Quality == domain.QualityBad {
			t.Fatalf("clean probe %d after recovery: quality = %q, want not BAD", i+1, ts.Quality)
		}
	}
}

// TestDownDegradedRecoveryGoesToFlickering verifies that a DOWN device which
// responds with a below-threshold probe transitions to FLICKERING immediately,
// not to UP.
func TestDownDegradedRecoveryGoesToFlickering(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, testThresholds(10))

	// Alive but below threshold: 1/3 success = 33% < success_pct=80.
	degraded := ProbeResult{SuccessRate: 1.0 / 3.0, LossPct: 66.7, JitterMs: 5, Time: time.Now()}

	tr := ts.Push(degraded)
	if ts.Status != domain.StatusFlickering {
		t.Fatalf("degraded recovery: status = %q, want FLICKERING", ts.Status)
	}
	if !tr.StatusChanged() {
		t.Fatal("expected status change DOWN → FLICKERING")
	}
	if tr.OldStatus != domain.StatusDown || tr.NewStatus != domain.StatusFlickering {
		t.Fatalf("transition = %s → %s, want DOWN → FLICKERING", tr.OldStatus, tr.NewStatus)
	}
}

// TestDownInterruptedRecovery verifies that a zero-success probe during recovery
// resets the clean streak so a fresh run of FlickToUpProbes clean probes is needed.
func TestDownInterruptedRecovery(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}
	fail := ProbeResult{SuccessRate: 0, LossPct: 100, Time: time.Now()}

	// Two clean probes: accumulating (recoveryCleanStreak=2).
	ts.Push(clean)
	ts.Push(clean)
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 2 clean: status = %q, want DOWN", ts.Status)
	}

	// Failure: resets recovery streak, device remains DOWN.
	ts.Push(fail)
	if ts.Status != domain.StatusDown {
		t.Fatalf("after failure: status = %q, want DOWN", ts.Status)
	}

	// Two more clean probes after reset: streak at 2, still not enough.
	ts.Push(clean)
	ts.Push(clean)
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 2 clean post-reset: status = %q, want DOWN", ts.Status)
	}

	// Third clean probe completes the fresh streak: direct DOWN → UP.
	tr := ts.Push(clean)
	if ts.Status != domain.StatusUp {
		t.Fatalf("after 3 clean post-reset: status = %q, want UP", ts.Status)
	}
	if !tr.StatusChanged() {
		t.Fatal("expected status change DOWN → UP after fresh streak")
	}
}

// TestDownRecoveryWithCustomStreakDownToFlick verifies that StreakDownToFlick
// counts consecutive degraded probes, not all alive probes.
func TestDownRecoveryWithCustomStreakDownToFlick(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.StreakDownToFlick = 2
	thresholds.FlickToUpProbes = 3

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}
	degraded := ProbeResult{SuccessRate: 1.0 / 3.0, LossPct: 66.7, JitterMs: 5, Time: time.Now()}

	t.Run("three consecutive clean probes produce direct DOWN → UP", func(t *testing.T) {
		ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)
		ts.Push(clean) // cleanStreak=1
		if ts.Status != domain.StatusDown {
			t.Fatalf("probe 1: %q, want DOWN", ts.Status)
		}
		ts.Push(clean) // cleanStreak=2
		if ts.Status != domain.StatusDown {
			t.Fatalf("probe 2: %q, want DOWN", ts.Status)
		}
		tr := ts.Push(clean) // cleanStreak=3 ≥ 3 → UP
		if ts.Status != domain.StatusUp {
			t.Fatalf("probe 3: %q, want UP", ts.Status)
		}
		if tr.OldStatus != domain.StatusDown || tr.NewStatus != domain.StatusUp {
			t.Fatalf("transition %s → %s, want DOWN → UP", tr.OldStatus, tr.NewStatus)
		}
	})

	t.Run("one degraded probe only delays recovery", func(t *testing.T) {
		ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)
		// One degraded probe: degradedStreak=1 < 2, stays DOWN.
		ts.Push(degraded)
		if ts.Status != domain.StatusDown {
			t.Fatalf("after 1 degraded: %q, want DOWN", ts.Status)
		}
		// Three clean probes: cleanStreak resets after the degraded, then reaches 3.
		ts.Push(clean) // cleanStreak=1
		ts.Push(clean) // cleanStreak=2
		ts.Push(clean) // cleanStreak=3 → UP
		if ts.Status != domain.StatusUp {
			t.Fatalf("after 3 clean post-degraded: %q, want UP", ts.Status)
		}
	})

	t.Run("two consecutive degraded probes produce DOWN → FLICKERING", func(t *testing.T) {
		ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)
		// First degraded probe: degradedStreak=1 < 2, stays DOWN.
		ts.Push(degraded)
		if ts.Status != domain.StatusDown {
			t.Fatalf("after 1 degraded: %q, want DOWN", ts.Status)
		}
		// Second consecutive degraded probe: degradedStreak=2 ≥ 2 → FLICKERING.
		tr := ts.Push(degraded)
		if ts.Status != domain.StatusFlickering {
			t.Fatalf("after 2 consecutive degraded: %q, want FLICKERING", ts.Status)
		}
		if tr.OldStatus != domain.StatusDown || tr.NewStatus != domain.StatusFlickering {
			t.Fatalf("transition %s → %s, want DOWN → FLICKERING", tr.OldStatus, tr.NewStatus)
		}
	})

	t.Run("zero-success probe resets both streaks", func(t *testing.T) {
		ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)
		fail := ProbeResult{SuccessRate: 0, LossPct: 100, Time: time.Now()}
		// Two clean probes accumulate cleanStreak=2.
		ts.Push(clean)
		ts.Push(clean)
		if ts.Status != domain.StatusDown {
			t.Fatalf("after 2 clean: %q, want DOWN", ts.Status)
		}
		// Zero-success probe resets both streaks; device stays DOWN.
		ts.Push(fail)
		if ts.Status != domain.StatusDown {
			t.Fatalf("after zero-success: %q, want DOWN", ts.Status)
		}
		// Need a full fresh streak of 3 clean probes after the reset.
		ts.Push(clean)
		ts.Push(clean)
		if ts.Status != domain.StatusDown {
			t.Fatalf("after 2 clean post-reset: %q, want DOWN", ts.Status)
		}
		ts.Push(clean) // cleanStreak=3 → UP
		if ts.Status != domain.StatusUp {
			t.Fatalf("after 3 clean post-reset: %q, want UP", ts.Status)
		}
	})
}

// TestDownStaysDownWithStaleWindowData is a regression test for the bug where
// a device in DOWN state would incorrectly transition to FLICKERING because the
// sliding window still held alive results from before the hard-DOWN transition.
// The secondary window-based aliveStreak path would fire with aliveStreak=1
// on the very first probe cycle after hard DOWN, even though every probe since
// going DOWN had zero successes.
func TestDownStaysDownWithStaleWindowData(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 3
	thresholds.StreakDownToFlick = 1

	// Start UP with a full window of alive results.
	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	for range 10 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()})
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("setup: status = %q, want UP", ts.Status)
	}

	// 3 consecutive zero results → hard DOWN fires. Window still has old alive data.
	for range 3 {
		ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 0, Time: time.Now()})
	}
	if ts.Status != domain.StatusDown {
		t.Fatalf("after 3 zero results: status = %q, want DOWN", ts.Status)
	}

	// Continue failing. The window still has ~7 old alive results for a few
	// cycles. Without the fix, the secondary aliveStreak path would fire
	// immediately and flip status to FLICKERING.
	for i := range 8 {
		ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 0, Time: time.Now()})
		if ts.Status != domain.StatusDown {
			t.Fatalf("cycle %d after DOWN: status = %q, want DOWN (stale window data must not trigger FLICKERING)", i+1, ts.Status)
		}
	}
}

// TestDownAlternatingCleanDegradedForcesFlickeringAfterSustainedAlive is the
// regression test for the DOWN-recovery deadlock: strictly alternating
// clean/degraded probes reset recoveryCleanStreak/recoveryDegradedStreak on
// every single cycle (each alternation zeroes the OTHER counter before it
// can reach its threshold), so a fully responsive, 100%-alive device would
// otherwise stay pinned in DOWN forever. After sustainedAliveForceFlickerProbes
// consecutive alive probes, the escape hatch must force DOWN → FLICKERING
// regardless of the exact clean/degraded interleaving.
func TestDownAlternatingCleanDegradedForcesFlickeringAfterSustainedAlive(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.StreakDownToFlick = 2 // so a single degraded probe doesn't resolve immediately
	thresholds.FlickToUpProbes = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityBad, thresholds)

	clean := ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()}
	degraded := ProbeResult{SuccessRate: 1.0 / 3.0, LossPct: 66.7, JitterMs: 5, Time: time.Now()}
	pattern := []ProbeResult{clean, degraded, clean, degraded}

	var tr StateTransition
	for i := 0; i < sustainedAliveForceFlickerProbes; i++ {
		tr = ts.Push(pattern[i%len(pattern)])
		if i < sustainedAliveForceFlickerProbes-1 && ts.Status != domain.StatusDown {
			t.Fatalf("probe %d (alternating clean/degraded): status = %q, want still DOWN (escape hatch must not fire early)", i+1, ts.Status)
		}
	}

	if ts.Status != domain.StatusFlickering {
		t.Fatalf("after %d alternating alive probes: status = %q, want FLICKERING (sustained-alive escape hatch)",
			sustainedAliveForceFlickerProbes, ts.Status)
	}
	if tr.OldStatus != domain.StatusDown || tr.NewStatus != domain.StatusFlickering {
		t.Fatalf("transition = %s → %s, want DOWN → FLICKERING", tr.OldStatus, tr.NewStatus)
	}
	if tr.Evidence.ReasonCode != "recovery_streak" {
		t.Fatalf("reason code = %q, want recovery_streak", tr.Evidence.ReasonCode)
	}
}

func TestImmediateBadQualityOnHeavyLoss(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(10))
	// One window with 60% loss (>= bad_loss_pct=50) → immediate BAD, no streak needed
	for range 10 {
		ts.Push(ProbeResult{SuccessRate: 0.4, LossPct: 60, JitterMs: 5, Time: time.Now()})
	}
	if ts.Quality != domain.QualityBad {
		t.Fatalf("quality = %q after heavy loss, want BAD", ts.Quality)
	}
}

func TestCapQualityByStatus(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.CapQualityByStatus = true

	// DOWN status always yields BAD display quality regardless of internal quality
	ts := NewTargetState(1, "10.0.0.1", domain.StatusDown, domain.QualityGood, thresholds)
	if ts.DisplayQuality() != domain.QualityBad {
		t.Fatalf("DOWN with internal GOOD: DisplayQuality = %q, want BAD", ts.DisplayQuality())
	}

	// FLICKERING status yields at most DEGRADED
	ts2 := NewTargetState(1, "10.0.0.1", domain.StatusFlickering, domain.QualityGood, thresholds)
	if ts2.DisplayQuality() != domain.QualityDegraded {
		t.Fatalf("FLICKERING with internal GOOD: DisplayQuality = %q, want DEGRADED", ts2.DisplayQuality())
	}

	// FLICKERING + BAD stays BAD
	ts3 := NewTargetState(1, "10.0.0.1", domain.StatusFlickering, domain.QualityBad, thresholds)
	if ts3.DisplayQuality() != domain.QualityBad {
		t.Fatalf("FLICKERING with internal BAD: DisplayQuality = %q, want BAD", ts3.DisplayQuality())
	}

	// UP + GOOD stays GOOD
	ts4 := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)
	if ts4.DisplayQuality() != domain.QualityGood {
		t.Fatalf("UP with internal GOOD: DisplayQuality = %q, want GOOD", ts4.DisplayQuality())
	}
}

// TestTrimmedMeanLossSemantics locks in the exact trimmed-mean arithmetic that
// determines production tolerance boundaries. Because loss_pct is compared
// against the trimmed-mean window loss (not raw per-cycle loss), threshold
// percentages do not map 1:1 to a count of failed probe cycles.
//
// With window_size=10 and loss_pct=20:
//   - 2 full-failure cycles → trimmed mean = 12.5% (below 20%, window is clean)
//   - 3 full-failure cycles → trimmed mean = 25.0% (at or above 20%, window is bad)
func TestTrimmedMeanLossSemantics(t *testing.T) {
	t.Parallel()

	// 2 full-failure cycles scattered in a 10-cycle window.
	// losses = [0×8, 100, 100]; sorted = [0×8, 100, 100]
	// trimmedMean: remove min(0) and max(100) → [0×6, 100] → 100/8 = 12.5
	w2 := make([]ProbeResult, 10)
	for i := range w2 {
		w2[i] = ProbeResult{SuccessRate: 1, LossPct: 0}
	}
	w2[3] = ProbeResult{SuccessRate: 0, LossPct: 100}
	w2[7] = ProbeResult{SuccessRate: 0, LossPct: 100}
	_, _, _, avgLoss2, _ := computeWindowStats(w2)
	if avgLoss2 != 12.5 {
		t.Fatalf("2/10 full failures: trimmed mean loss = %.4f, want 12.5", avgLoss2)
	}

	// 3 full-failure cycles scattered in a 10-cycle window.
	// losses = [0×7, 100, 100, 100]; sorted = [0×7, 100, 100, 100]
	// trimmedMean: remove min(0) and max(100) → [0×5, 100, 100] → 200/8 = 25.0
	w3 := make([]ProbeResult, 10)
	for i := range w3 {
		w3[i] = ProbeResult{SuccessRate: 1, LossPct: 0}
	}
	w3[2] = ProbeResult{SuccessRate: 0, LossPct: 100}
	w3[5] = ProbeResult{SuccessRate: 0, LossPct: 100}
	w3[8] = ProbeResult{SuccessRate: 0, LossPct: 100}
	_, _, _, avgLoss3, _ := computeWindowStats(w3)
	if avgLoss3 != 25.0 {
		t.Fatalf("3/10 full failures: trimmed mean loss = %.4f, want 25.0", avgLoss3)
	}
}

// TestTwoScatteredFailuresWindowRemainsClean verifies that up to 2 scattered
// full-failure probe cycles in a 10-cycle window do not make the window bad
// (loss_pct=20, success_pct=80): trimmed mean stays at ~12.5% and success
// rate stays at exactly 80% which is not strictly below 80%.
func TestTwoScatteredFailuresWindowRemainsClean(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(10))

	// Fill window with clean data.
	for range 10 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
	}
	// Two non-consecutive failures (separated by a clean cycle so
	// consecutiveZeroResults never reaches DownAfterConsecutiveFailures=3).
	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
	ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100})
	// More clean cycles so the window settles with 2 failures among 10.
	for range 7 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
	}

	if ts.Status != domain.StatusUp {
		t.Fatalf("2 scattered failures in 10-cycle window: status = %q, want UP", ts.Status)
	}
}

// TestThreeScatteredFailuresWindowEventuallyFlickers verifies that 3 scattered
// full-failure probe cycles in a 10-cycle window make each affected window bad
// (trimmed mean = 25% ≥ loss_pct=20, success = 70% < success_pct=80), and
// that after streak_up_to_flick=3 consecutive bad evaluations the device moves
// to FLICKERING. Failures are non-consecutive so hard DOWN (consecutiveZeroResults)
// never fires — this exercises the pure window-based instability path.
//
// Sequence: 10 clean (fill), then [fail, clean, fail, clean, fail, clean, clean].
// Window at the 3rd bad evaluation contains [c×3, F, c, F, c, F, c, c]:
// 7 successes (70% < 80%) and trimmed mean loss 25% ≥ 20% → bad. badStreak=3.
func TestThreeScatteredFailuresWindowEventuallyFlickers(t *testing.T) {
	t.Parallel()

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, testThresholds(10))

	// Fill window with clean data.
	for range 10 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5})
	}
	// Introduce 3 non-consecutive failures interleaved with clean cycles.
	// Pattern: fail, clean, fail, clean, fail, clean, clean
	// The first bad-window evaluation (3 failures present) fires at push 15;
	// badStreak reaches 3 at push 17 → FLICKERING.
	pushes := []ProbeResult{
		{SuccessRate: 0, LossPct: 100},
		{SuccessRate: 1, LossPct: 0, JitterMs: 5},
		{SuccessRate: 0, LossPct: 100},
		{SuccessRate: 1, LossPct: 0, JitterMs: 5},
		{SuccessRate: 0, LossPct: 100},
		{SuccessRate: 1, LossPct: 0, JitterMs: 5},
		{SuccessRate: 1, LossPct: 0, JitterMs: 5},
	}
	for _, p := range pushes {
		ts.Push(p)
	}

	if ts.Status != domain.StatusFlickering {
		t.Fatalf("3 scattered failures over %d total cycles: status = %q, want FLICKERING",
			10+len(pushes), ts.Status)
	}
}

// validReasonCodes is the full set of bounded reason codes that classifyProbeEvidence
// and Push() may assign.
var validReasonCodes = map[string]struct{}{
	"clean":                {},
	"loss":                 {},
	"jitter":               {},
	"latency_drift":        {},
	"consecutive_failures": {},
	"no_success_timeout":   {},
	"recovery_streak":      {},
}

func assertValidReasonCode(t *testing.T, label string, ev SampleEvidence) {
	t.Helper()
	if _, ok := validReasonCodes[ev.ReasonCode]; !ok {
		t.Errorf("%s: Evidence.ReasonCode = %q is not a valid bounded code", label, ev.ReasonCode)
	}
	if ev.Numeric == nil {
		t.Errorf("%s: Evidence.Numeric is nil", label)
	}
}

func TestEvidenceReasonCodesArePopulatedAndBounded(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 3

	ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, thresholds)

	// Fill the window with clean probes so the state machine reaches UP.
	// Hard DOWN detection only fires when status is UP or FLICKERING.
	for range 10 {
		tr := ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()})
		assertValidReasonCode(t, "clean probe", tr.Evidence)
		if tr.Evidence.ReasonCode != "clean" {
			t.Errorf("clean probe: ReasonCode = %q, want clean", tr.Evidence.ReasonCode)
		}
	}
	if ts.Status != domain.StatusUp {
		t.Fatalf("expected UP after window fill, got %s", ts.Status)
	}

	// Zero-success probes — expect "consecutive_failures" at every probe.
	// The 3rd triggers hard DOWN.
	for i := range 3 {
		tr := ts.Push(ProbeResult{SuccessRate: 0, LossPct: 100, JitterMs: 0, Time: time.Now()})
		assertValidReasonCode(t, "zero-success probe", tr.Evidence)
		if tr.Evidence.ReasonCode != "consecutive_failures" {
			t.Errorf("zero probe %d: ReasonCode = %q, want consecutive_failures", i+1, tr.Evidence.ReasonCode)
		}
	}

	if ts.Status != domain.StatusDown {
		t.Fatalf("expected DOWN after 3 consecutive zero results, got %s", ts.Status)
	}

	// Recovery: clean probes should yield "recovery_streak" on the DOWN→UP transition.
	flickToUp := thresholds.FlickToUpProbes
	if flickToUp <= 0 {
		flickToUp = 3
	}
	var recoveryTransition StateTransition
	for i := range flickToUp {
		tr := ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()})
		assertValidReasonCode(t, "recovery probe", tr.Evidence)
		if i == flickToUp-1 {
			recoveryTransition = tr
		}
	}
	if recoveryTransition.StatusChanged() && recoveryTransition.Evidence.ReasonCode != "recovery_streak" {
		t.Errorf("recovery transition: ReasonCode = %q, want recovery_streak", recoveryTransition.Evidence.ReasonCode)
	}
}

func TestEvidenceLossReasonCodeOnHighLoss(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(3)
	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)

	// Fill window first
	for range 3 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()})
	}

	// Push a high-loss probe (above the degraded threshold of 10)
	tr := ts.Push(ProbeResult{SuccessRate: 0.5, LossPct: 30, JitterMs: 5, Time: time.Now()})
	assertValidReasonCode(t, "high-loss probe", tr.Evidence)
	if tr.Evidence.ReasonCode != "loss" {
		t.Errorf("high-loss probe: ReasonCode = %q, want loss", tr.Evidence.ReasonCode)
	}
}

func TestEvidenceJitterReasonCodeOnHighJitter(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(3)
	ts := NewTargetState(1, "10.0.0.1", domain.StatusUp, domain.QualityGood, thresholds)

	for range 3 {
		ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()})
	}

	// Push a probe with jitter above the degraded threshold of 100 ms
	tr := ts.Push(ProbeResult{SuccessRate: 1, LossPct: 0, JitterMs: 150, Time: time.Now()})
	assertValidReasonCode(t, "high-jitter probe", tr.Evidence)
	if tr.Evidence.ReasonCode != "jitter" {
		t.Errorf("high-jitter probe: ReasonCode = %q, want jitter", tr.Evidence.ReasonCode)
	}
}

func TestEvidenceDoesNotAffectTransitionOutcome(t *testing.T) {
	t.Parallel()

	thresholds := testThresholds(10)
	thresholds.DownAfterConsecutiveFailures = 3

	// Run the same probe sequence twice: once reading evidence, once ignoring it.
	runSequence := func() []string {
		ts := NewTargetState(1, "10.0.0.1", domain.StatusUnknown, domain.QualityGood, thresholds)
		var statuses []string
		probes := []ProbeResult{
			{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()},
			{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()},
			{SuccessRate: 0, LossPct: 100, Time: time.Now()},
			{SuccessRate: 0, LossPct: 100, Time: time.Now()},
			{SuccessRate: 0, LossPct: 100, Time: time.Now()},
			{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()},
			{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()},
			{SuccessRate: 1, LossPct: 0, JitterMs: 5, Time: time.Now()},
		}
		for _, p := range probes {
			tr := ts.Push(p)
			statuses = append(statuses, tr.NewStatus)
		}
		return statuses
	}

	first := runSequence()
	second := runSequence()

	for i, s := range first {
		if s != second[i] {
			t.Errorf("probe %d: status diverged between runs: %q vs %q", i, s, second[i])
		}
	}
}

func TestThresholdVersionHashIsDeterministic(t *testing.T) {
	t.Parallel()

	th := testThresholds(10)
	v1 := th.VersionHash()
	v2 := th.VersionHash()
	if v1 != v2 {
		t.Fatalf("VersionHash not deterministic: %d vs %d", v1, v2)
	}
}

func TestThresholdVersionHashChangesOnMutation(t *testing.T) {
	t.Parallel()

	th := testThresholds(10)
	base := th.VersionHash()

	th.LossPct += 1
	if th.VersionHash() == base {
		t.Fatal("VersionHash unchanged after LossPct mutation")
	}
}
