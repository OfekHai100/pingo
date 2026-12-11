package sched

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"sort"
	"time"

	"pinger/backend/internal/domain"
)

// sustainedAliveForceFlickerProbes is the DOWN-recovery escape hatch: after
// this many consecutive alive probes (clean or degraded — any SuccessRate >
// 0) without either recovery streak resolving, force DOWN → FLICKERING. See
// its use in Push for why this must be based on consecutiveAliveResults
// (reset only on a genuine zero-success probe) rather than the sliding
// window, which can hold stale pre-DOWN data (see
// TestDownStaysDownWithStaleWindowData).
const sustainedAliveForceFlickerProbes = 5

// ProbeResult represents one probe cycle result.
// Each cycle probes the target with a burst of pings (cfg.Ping.Burst) and
// aggregates the results into a single sample.
type ProbeResult struct {
	SuccessRate float64   // fraction of pings in the burst that succeeded (0–1)
	AvgLatency  int       // trimmed-mean round-trip latency in ms; 0 if no successes
	JitterMs    int       // inter-ping jitter in ms
	LossPct     float64   // packet-loss percentage (0–100)
	Time        time.Time // wall-clock time of this probe cycle
}

type Thresholds struct {
	// Window-based instability detection.
	//
	// LossPct and BadLossPct are compared against the TRIMMED-MEAN packet loss
	// across the window, not raw per-cycle loss. The trimmed mean drops the
	// single lowest and highest loss values when the window has more than two
	// samples, which smooths out outliers. Because of this, threshold
	// percentages do not map directly to a count of failed probe cycles:
	//
	//   window_size=10, 2 full failures: trimmed mean ≈ 12.5%
	//   window_size=10, 3 full failures: trimmed mean = 25.0%
	//
	// With loss_pct=20, a 10-cycle window tolerates 0–2 full-failure cycles
	// (trimmed mean stays below 20%) and considers 3+ full-failure cycles bad
	// (trimmed mean ≥ 20%). The success-rate check (successPct < SuccessPct,
	// strict less-than) fires independently: exactly 80% success is NOT bad.
	LossPct            float64
	BadLossPct         float64
	JitterMs           float64
	BadJitterMs        float64
	SuccessPct         float64
	LatencyDriftPct    float64
	BadLatencyDriftPct float64
	WindowSize         int

	// Streak counts (each unit = one full-window evaluation, not one probe cycle)
	StreakUpToFlick   int // consecutive bad windows before UP → FLICKERING
	StreakFlickToUp   int // consecutive clean windows before FLICKERING → UP
	StreakFlickToDown int // consecutive zero windows before FLICKERING → DOWN (secondary; hard DOWN takes priority)
	StreakDownToFlick int // consecutive degraded recovery probes required before DOWN → FLICKERING; 0 → default 2

	// Hard DOWN detection — independent of the sliding window.
	// Either criterion triggers an immediate DOWN from UP or FLICKERING.
	// Set both to 0 to disable hard DOWN detection (not recommended).
	DownAfterConsecutiveFailures int // N consecutive zero-success probe cycles → DOWN
	DownAfterNoSuccessSeconds    int // no successful ping for N seconds → DOWN

	// Fast recovery — independent of the sliding window.
	FlickToUpProbes int // consecutive clean probe cycles before FLICKERING → UP (0 → default 3)

	// Quality hysteresis
	QualityDegradeStreak  int
	QualityRecoveryStreak int

	// CapQualityByStatus: when true, quality sent to clients is capped by status
	// (DOWN → BAD, FLICKERING → at most DEGRADED). Internal/DB quality is unchanged.
	CapQualityByStatus bool
}

// TargetState tracks the sliding window and hysteresis state for a single target.
type TargetState struct {
	ID         int64
	IP         string
	Status     string // current status: UP, DOWN, FLICKERING, UNKNOWN
	Quality    domain.QualityLevel
	Thresholds Thresholds
	Window     []ProbeResult

	// Window-based streak counters (one unit = one full-window evaluation)
	badStreak   int // consecutive bad windows (UP → FLICKERING)
	zeroStreak  int // consecutive zero-success windows (FLICKERING → DOWN secondary path)
	aliveStreak int // consecutive alive windows (kept for compatibility)
	cleanStreak int // consecutive clean windows (FLICKERING → UP)

	qualityBadStreak      int
	qualityDegradedStreak int
	qualityGoodStreak     int

	// Push-level counters — updated on every probe cycle regardless of window state.
	// These power hard DOWN detection and fast DOWN recovery without waiting for
	// a full window to accumulate.
	consecutiveZeroResults  int       // consecutive probe cycles with SuccessRate == 0
	consecutiveAliveResults int       // consecutive probe cycles with SuccessRate > 0
	consecutiveCleanProbes  int       // consecutive probe cycles with SuccessRate > 0 (powers fast FLICKERING→UP)
	recoveryCleanStreak     int       // consecutive threshold-clean cycles while DOWN; reaches FlickToUpProbes → direct UP
	recoveryDegradedStreak  int       // consecutive threshold-degraded cycles while DOWN; reaches StreakDownToFlick → FLICKERING
	lastSuccessAt           time.Time // wall-clock time of the last probe cycle that had SuccessRate > 0
	hasHadResult            bool      // true once at least one probe cycle has been processed

	// Scheduling fields — managed by the Scheduler, not the state machine.
	NextProbeAt time.Time
	LastProbeAt time.Time
	// EffectiveUpIntervalSeconds is the current UP probe interval (static or
	// adaptive), refreshed by the Scheduler before every Push. It floors the
	// no-success-timeout hard-DOWN check below so a single lost burst cannot
	// look identical to a genuinely silent device — see Push for details.
	EffectiveUpIntervalSeconds int
	// LastHistoryAt is the most recent raw sample selected for persistence.
	// Probing remains unchanged; this only suppresses redundant stable-DOWN
	// archive rows while preserving the analytics coverage cap.
	LastHistoryAt time.Time
	// NoDataStreak counts consecutive probe cycles with UsableEchoes == 0
	// (mem-reduction-plan.md Step 7) — drives NextProbeAt backoff on
	// zero-evidence bursts so a broken native ICMP path (or any prober
	// producing no usable evidence) cannot hammer the target every sweep.
	// Reset to 0 on the first usable probe. Scheduling backoff only — never
	// touches health state (Push is not called on a no-data cycle).
	NoDataStreak int

	lastTransitionSnapshot *targetStateSnapshot
}

// SampleEvidence carries the primary reason for the quality classification
// produced by a single probe evaluation. It is set by Push() and has no effect
// on transitions or hysteresis.
type SampleEvidence struct {
	// ReasonCode is a bounded token identifying the primary quality driver.
	// Valid values: "clean", "loss", "jitter", "latency_drift",
	// "consecutive_failures", "no_success_timeout", "recovery_streak".
	ReasonCode string
	// Numeric holds measured values relevant to the decision. Never use as
	// Prometheus label values (unbounded cardinality risk).
	Numeric map[string]float64
}

type StateTransition struct {
	OldStatus  string
	NewStatus  string
	OldQuality domain.QualityLevel
	NewQuality domain.QualityLevel
	Evidence   SampleEvidence
}

func (t StateTransition) Changed() bool {
	return t.StatusChanged() || t.QualityChanged()
}

func (t StateTransition) StatusChanged() bool {
	return t.OldStatus != t.NewStatus
}

func (t StateTransition) QualityChanged() bool {
	return t.OldQuality != t.NewQuality
}

type targetStateSnapshot struct {
	status                string
	quality               domain.QualityLevel
	badStreak             int
	zeroStreak            int
	aliveStreak           int
	cleanStreak           int
	qualityBadStreak      int
	qualityDegradedStreak int
	qualityGoodStreak     int
	// Push-level counters are also snapshotted so revert restores full state.
	consecutiveZeroResults  int
	consecutiveAliveResults int
	consecutiveCleanProbes  int
	recoveryCleanStreak     int
	recoveryDegradedStreak  int
	lastSuccessAt           time.Time
	hasHadResult            bool
}

func NewTargetState(id int64, ip string, initialStatus string, initialQuality domain.QualityLevel, thresholds Thresholds) *TargetState {
	return &TargetState{
		ID:         id,
		IP:         ip,
		Status:     initialStatus,
		Quality:    domain.NormalizeQuality(initialQuality),
		Thresholds: thresholds,
		Window:     make([]ProbeResult, 0, thresholds.WindowSize),
	}
}

func (ts *TargetState) RevertLastTransition() bool {
	if ts.lastTransitionSnapshot == nil {
		return false
	}

	ts.restoreSnapshot(*ts.lastTransitionSnapshot)
	ts.lastTransitionSnapshot = nil
	return true
}

// IsInRecovery reports whether this DOWN device is in the recovery-accumulation
// phase: it has received at least one alive probe since going DOWN. The scheduler
// uses this to select the normal burst instead of BurstDown so recovery probes
// carry enough statistical weight for quality classification.
func (ts *TargetState) IsInRecovery() bool {
	return ts.consecutiveAliveResults > 0
}

// DisplayQuality returns the quality to present to clients, optionally capped
// by status when ts.Thresholds.CapQualityByStatus is true.
func (ts *TargetState) DisplayQuality() domain.QualityLevel {
	if ts.Thresholds.CapQualityByStatus {
		return domain.CapQualityByStatus(ts.Status, ts.Quality)
	}
	return ts.Quality
}

// Push adds a probe result to the sliding window and evaluates the state machine.
//
// # Sliding window semantics
//
// The window holds the last WindowSize probe cycles. After each push the window
// is re-evaluated as a whole. Because the window slides by one sample per push,
// adjacent evaluations share WindowSize-1 samples. A single bad probe cycle
// therefore appears in up to WindowSize consecutive evaluations, which means it
// can satisfy a streak condition on its own when WindowSize is small.
//
// With WindowSize=10 and success_pct=80, one failed cycle yields 90% success —
// still a good window — so isolated failures do not trigger FLICKERING.
// With WindowSize=3 and success_pct=80, one failed cycle yields 67% — a bad
// window — and that failure contaminates 3 consecutive evaluations, satisfying
// a streak of 3 immediately. Use WindowSize ≥ 10 for production.
//
// # Production tolerance boundary (window_size=10, loss_pct=20, success_pct=80)
//
// Window badness is tested on the TRIMMED-MEAN loss (drops the single min and
// max values) alongside a strict success-rate check (< 80, not ≤):
//
//	0–2 full-failure cycles in the window: trimmed mean ≈ 0–12.5%, success
//	rate ≥ 80% → window is CLEAN. Up to 2 scattered failures are tolerated.
//
//	3+ full-failure cycles in the window: trimmed mean ≥ 25%, success rate
//	≤ 70% → window is BAD. Three consecutive bad-window evaluations trigger
//	FLICKERING (streak_up_to_flick=3).
//
//	3 consecutive zero-success probe cycles (regardless of window size):
//	hard DOWN fires immediately via consecutiveZeroResults, before any
//	window evaluation. This is the primary outage-detection path.
//
// These boundaries are locked in by TestTrimmedMeanLossSemantics,
// TestTwoScatteredFailuresWindowRemainsClean, and
// TestThreeScatteredFailuresWindowEventuallyFlickers.
//
// # Hard DOWN detection
//
// Independent of the sliding window, the state machine tracks consecutive
// zero-success probe cycles (consecutiveZeroResults) and the elapsed time since
// the last successful probe. If either DownAfterConsecutiveFailures or
// DownAfterNoSuccessSeconds is exceeded while the device is UP or FLICKERING,
// it moves directly to DOWN without waiting for a window streak. This ensures
// a device that goes silent is detected quickly even with a large window.
//
// # Recovery
//
// DOWN → UP (direct): recoveryCleanStreak reaches FlickToUpProbes (default 3)
// consecutive threshold-clean probe cycles. The window is trimmed to the clean
// probes so quality reflects the actual recovery state.
//
// DOWN → FLICKERING: recoveryDegradedStreak reaches StreakDownToFlick (default 2)
// consecutive threshold-degraded probe cycles. Requires repeated imperfect
// results — a single bad burst only delays recovery rather than declaring
// instability. The window is cleared so FLICKERING starts with fresh data.
//
// FLICKERING → UP: window-based cleanStreak ≥ StreakFlickToUp, confirming
// sustained stability before declaring the device fully up.
func (ts *TargetState) Push(r ProbeResult) StateTransition {
	transition := StateTransition{
		OldStatus:  ts.Status,
		NewStatus:  ts.Status,
		OldQuality: ts.Quality,
		NewQuality: ts.Quality,
	}

	// ── 1. Update push-level counters (always, before window logic) ────────────
	if r.SuccessRate > 0 {
		ts.consecutiveZeroResults = 0
		ts.consecutiveAliveResults++
		ts.lastSuccessAt = r.Time
	} else {
		ts.consecutiveZeroResults++
		ts.consecutiveAliveResults = 0
		ts.consecutiveCleanProbes = 0
		ts.recoveryCleanStreak = 0
		ts.recoveryDegradedStreak = 0
	}
	// consecutiveCleanProbes uses the same threshold gate as windowIsClean so
	// a burst-3 probe with only 1/3 success (33% < success_pct) does not count.
	if probeIsThresholdClean(r, ts.Thresholds) {
		ts.consecutiveCleanProbes++
	} else {
		ts.consecutiveCleanProbes = 0
	}
	if !ts.hasHadResult {
		ts.hasHadResult = true
		if r.SuccessRate > 0 {
			ts.lastSuccessAt = r.Time
		}
	}

	// ── 2. Fast initial classification ───────────────────────────────────────
	// New targets should not wait for a full sliding window. A successful first
	// probe is enough to establish availability. A zero-success result is
	// confirmed once more because Windows "General failure" can be transient.
	if ts.Status == domain.StatusUnknown {
		snapshot := ts.snapshot()
		if len(ts.Window) >= ts.Thresholds.WindowSize {
			ts.Window = ts.Window[1:]
		}
		ts.Window = append(ts.Window, r)
		transition.Evidence = classifyProbeEvidence(r, ts.Thresholds, ts.Window)

		switch {
		case r.SuccessRate <= 0 && ts.consecutiveZeroResults < 2:
			ts.lastTransitionSnapshot = nil
			return transition
		case r.SuccessRate <= 0:
			ts.Status = domain.StatusDown
			ts.Quality = domain.QualityBad
		case probeIsThresholdClean(r, ts.Thresholds):
			ts.Status = domain.StatusUp
			candidate, immediateBad := ts.classifyWindowQuality(
				1, r.SuccessRate*100, float64(r.AvgLatency), r.LossPct, float64(r.JitterMs),
			)
			if immediateBad {
				ts.Quality = domain.QualityBad
			} else {
				ts.Quality = candidate
			}
		default:
			ts.Status = domain.StatusFlickering
			candidate, immediateBad := ts.classifyWindowQuality(
				1, r.SuccessRate*100, float64(r.AvgLatency), r.LossPct, float64(r.JitterMs),
			)
			if immediateBad {
				ts.Quality = domain.QualityBad
			} else {
				ts.Quality = candidate
			}
		}

		transition.NewStatus = ts.Status
		transition.NewQuality = ts.Quality
		ts.lastTransitionSnapshot = &snapshot
		return transition
	}

	// ── 3. Hard DOWN detection (runs before window gate) ─────────────────────
	if ts.Status == domain.StatusUp || ts.Status == domain.StatusFlickering {
		hardDown := false
		hardDownReason := "consecutive_failures"

		if ts.Thresholds.DownAfterConsecutiveFailures > 0 &&
			ts.consecutiveZeroResults >= ts.Thresholds.DownAfterConsecutiveFailures {
			hardDown = true
		}
		// down_after_no_success_seconds=0 explicitly disables this path (per the
		// Thresholds doc comment) — that must stay disabled regardless of the
		// interval floor below, so the zero-check stays its own gate.
		if !hardDown && ts.Thresholds.DownAfterNoSuccessSeconds > 0 {
			// The configured timeout is floored at 2x the effective UP interval:
			// with a probe cadence at or above the configured seconds (e.g.
			// adaptive mode stretching UP intervals up to up_max_seconds), a
			// single lost burst already satisfies "no success for >=
			// DownAfterNoSuccessSeconds" on its very first occurrence, bypassing
			// the sliding-window hysteresis this timeout is meant to back up, not
			// replace. Requiring two full intervals means at least one more probe
			// must also fail before this path can fire.
			noSuccessFloor := ts.Thresholds.DownAfterNoSuccessSeconds
			if twoIntervals := 2 * ts.EffectiveUpIntervalSeconds; twoIntervals > noSuccessFloor {
				noSuccessFloor = twoIntervals
			}
			if ts.hasHadResult && ts.consecutiveZeroResults > 0 &&
				r.Time.Sub(ts.lastSuccessAt).Seconds() >= float64(noSuccessFloor) {
				hardDown = true
				hardDownReason = "no_success_timeout"
			}
		}

		if hardDown {
			snapshot := ts.snapshot()
			ts.Status = domain.StatusDown
			ts.Quality = domain.QualityBad // immediate BAD on hard DOWN
			ts.badStreak = 0
			ts.cleanStreak = 0
			ts.aliveStreak = 0
			ts.zeroStreak = 0
			transition.NewStatus = ts.Status
			transition.NewQuality = ts.Quality
			ts.lastTransitionSnapshot = &snapshot
			// Maintain sliding window even on hard DOWN so recovery data accumulates.
			if len(ts.Window) >= ts.Thresholds.WindowSize {
				ts.Window = ts.Window[1:]
			}
			ts.Window = append(ts.Window, r)
			transition.Evidence = SampleEvidence{
				ReasonCode: hardDownReason,
				Numeric:    map[string]float64{"consecutive_zero_results": float64(ts.consecutiveZeroResults)},
			}
			return transition
		}
	}

	// ── 4. DOWN recovery: quality-aware path to UP or FLICKERING ─────────────
	// The scheduler switches to the normal burst via IsInRecovery() once any
	// alive probe arrives, giving recovery probes enough statistical weight.
	//
	//   recoveryCleanStreak ≥ FlickToUpProbes (def 3)    → DOWN → UP
	//   recoveryDegradedStreak ≥ StreakDownToFlick (def 2) → DOWN → FLICKERING
	//   neither threshold reached                          → remain DOWN, accumulate
	//   zero-success probe                                 → reset both streaks, remain DOWN
	downToFlickStreak := ts.Thresholds.StreakDownToFlick
	if downToFlickStreak <= 0 {
		downToFlickStreak = 2
	}
	if ts.Status == domain.StatusDown && ts.consecutiveAliveResults > 0 {
		flickToUpProbes := ts.Thresholds.FlickToUpProbes
		if flickToUpProbes <= 0 {
			flickToUpProbes = 3
		}

		// Update recovery streaks based on probe quality.
		if probeIsThresholdClean(r, ts.Thresholds) {
			ts.recoveryCleanStreak++
			ts.recoveryDegradedStreak = 0
		} else {
			ts.recoveryCleanStreak = 0
			ts.recoveryDegradedStreak++
		}

		// Enough consecutive clean probes — transition directly DOWN → UP.
		if ts.recoveryCleanStreak >= flickToUpProbes {
			snapshot := ts.snapshot()
			ts.Status = domain.StatusUp
			ts.recoveryCleanStreak = 0
			ts.recoveryDegradedStreak = 0
			ts.badStreak = 0
			ts.zeroStreak = 0
			ts.cleanStreak = 0
			ts.consecutiveCleanProbes = 0

			if len(ts.Window) >= ts.Thresholds.WindowSize {
				ts.Window = ts.Window[1:]
			}
			ts.Window = append(ts.Window, r)

			// Compute quality from the clean recovery probes only.
			freshN := flickToUpProbes
			if freshN > len(ts.Window) {
				freshN = len(ts.Window)
			}
			ts.Window = append([]ProbeResult(nil), ts.Window[len(ts.Window)-freshN:]...)
			count, rate, avgLat, avgLoss, avgJit := computeWindowStats(ts.Window)
			freshCandidate, immediateBad := ts.classifyWindowQuality(count, rate*100, avgLat, avgLoss, avgJit)
			if immediateBad {
				ts.Quality = domain.QualityBad
			} else {
				ts.Quality = freshCandidate
			}
			ts.qualityBadStreak = 0
			ts.qualityDegradedStreak = 0
			ts.qualityGoodStreak = 0

			transition.NewStatus = ts.Status
			transition.NewQuality = ts.Quality
			ts.lastTransitionSnapshot = &snapshot
			transition.Evidence = SampleEvidence{
				ReasonCode: "recovery_streak",
				Numeric:    map[string]float64{"recovery_clean_streak": float64(flickToUpProbes), "loss_pct": r.LossPct},
			}
			return transition
		}

		// Enough consecutive degraded probes → DOWN → FLICKERING.
		if ts.recoveryDegradedStreak >= downToFlickStreak {
			snapshot := ts.snapshot()
			ts.Status = domain.StatusFlickering
			ts.recoveryCleanStreak = 0
			ts.recoveryDegradedStreak = 0
			ts.consecutiveZeroResults = 0
			ts.consecutiveCleanProbes = 0
			ts.Window = ts.Window[:0]
			ts.badStreak = 0
			ts.zeroStreak = 0
			ts.aliveStreak = 0
			ts.cleanStreak = 0
			transition.NewStatus = ts.Status
			ts.lastTransitionSnapshot = &snapshot
			transition.Evidence = SampleEvidence{
				ReasonCode: "recovery_streak",
				Numeric:    map[string]float64{"recovery_degraded_streak": float64(downToFlickStreak), "loss_pct": r.LossPct},
			}
			return transition
		}

		// Escape hatch: strictly alternating clean/degraded probes reset
		// recoveryCleanStreak and recoveryDegradedStreak on every cycle, so
		// neither ever reaches its threshold — a fully responsive, alive
		// device would otherwise stay pinned in DOWN forever. consecutiveAliveResults
		// counts every alive probe (clean or degraded) since the last failure,
		// unaffected by that alternation, so sustained aliveness here reliably
		// means "this device is not actually down" regardless of the exact
		// clean/degraded interleaving pattern. Force DOWN → FLICKERING so the
		// normal FLICKERING hysteresis takes over from here.
		if ts.consecutiveAliveResults >= sustainedAliveForceFlickerProbes {
			snapshot := ts.snapshot()
			ts.Status = domain.StatusFlickering
			ts.recoveryCleanStreak = 0
			ts.recoveryDegradedStreak = 0
			ts.consecutiveZeroResults = 0
			ts.consecutiveCleanProbes = 0
			ts.Window = ts.Window[:0]
			ts.badStreak = 0
			ts.zeroStreak = 0
			ts.aliveStreak = 0
			ts.cleanStreak = 0
			transition.NewStatus = ts.Status
			ts.lastTransitionSnapshot = &snapshot
			transition.Evidence = SampleEvidence{
				ReasonCode: "recovery_streak",
				Numeric:    map[string]float64{"consecutive_alive_results": float64(ts.consecutiveAliveResults), "loss_pct": r.LossPct},
			}
			return transition
		}

		// Neither threshold reached — remain DOWN, accumulate window data.
		if len(ts.Window) >= ts.Thresholds.WindowSize {
			ts.Window = ts.Window[1:]
		}
		ts.Window = append(ts.Window, r)
		transition.Evidence = classifyProbeEvidence(r, ts.Thresholds, ts.Window)
		return transition
	}

	// ── 5. Fast FLICKERING → UP (probe-based, before window gate) ────────────
	// Requires FlickToUpProbes consecutive clean probe cycles. This fires
	// independently of the window so recovery is not gated on refilling 10 samples.
	flickToUpProbes := ts.Thresholds.FlickToUpProbes
	if flickToUpProbes <= 0 {
		flickToUpProbes = 3
	}
	if ts.Status == domain.StatusFlickering && ts.consecutiveCleanProbes >= flickToUpProbes {
		snapshot := ts.snapshot()
		ts.Status = domain.StatusUp
		ts.badStreak = 0
		ts.zeroStreak = 0
		ts.cleanStreak = 0
		ts.consecutiveCleanProbes = 0

		// Add current probe first so quality uses the freshest data.
		if len(ts.Window) >= ts.Thresholds.WindowSize {
			ts.Window = ts.Window[1:]
		}
		ts.Window = append(ts.Window, r)

		// Compute quality from the recovery probes only — the window still contains
		// stale FLICKERING/DOWN data that would inflate badness.  Use only the last
		// flickToUpProbes entries (the clean recovery set) for an immediate and
		// accurate quality classification without waiting for the window to refill.
		freshN := flickToUpProbes
		if freshN > len(ts.Window) {
			freshN = len(ts.Window)
		}
		freshWindow := ts.Window[len(ts.Window)-freshN:]
		count, rate, avgLat, avgLoss, avgJit := computeWindowStats(freshWindow)
		freshCandidate, immediateBad := ts.classifyWindowQuality(count, rate*100, avgLat, avgLoss, avgJit)
		if immediateBad {
			ts.Quality = domain.QualityBad
		} else {
			ts.Quality = freshCandidate
		}
		// Reset quality streaks so subsequent window evaluations start from a clean slate.
		ts.qualityBadStreak = 0
		ts.qualityDegradedStreak = 0
		ts.qualityGoodStreak = 0

		transition.NewStatus = ts.Status
		transition.NewQuality = ts.Quality
		ts.lastTransitionSnapshot = &snapshot
		transition.Evidence = SampleEvidence{
			ReasonCode: "recovery_streak",
			Numeric:    map[string]float64{"consecutive_clean_probes": float64(flickToUpProbes), "loss_pct": r.LossPct},
		}
		return transition
	}

	// ── 6. Maintain sliding window ────────────────────────────────────────────
	if len(ts.Window) >= ts.Thresholds.WindowSize {
		ts.Window = ts.Window[1:]
	}
	ts.Window = append(ts.Window, r)

	// ── 7. Gate: wait for a full window before streak evaluation ─────────────
	if len(ts.Window) < ts.Thresholds.WindowSize {
		transition.Evidence = classifyProbeEvidence(r, ts.Thresholds, ts.Window)
		return transition
	}

	// ── 8. Compute window statistics ─────────────────────────────────────────
	successCount, successRate, avgLatency, avgLoss, avgJitter := computeWindowStats(ts.Window)
	successPct := successRate * 100

	windowIsBad := successPct < ts.Thresholds.SuccessPct || avgLoss >= ts.Thresholds.LossPct
	windowIsZero := successCount == 0
	windowIsAlive := successCount > 0
	windowIsClean := successPct >= ts.Thresholds.SuccessPct && avgLoss < ts.Thresholds.LossPct
	qualityCandidate, immediateBadQuality := ts.classifyWindowQuality(successCount, successPct, avgLatency, avgLoss, avgJitter)

	// ── 9. Update window-based streak counters ────────────────────────────────
	if windowIsBad {
		ts.badStreak++
	} else {
		ts.badStreak = 0
	}
	if windowIsZero {
		ts.zeroStreak++
	} else {
		ts.zeroStreak = 0
	}
	if windowIsAlive {
		ts.aliveStreak++
	} else {
		ts.aliveStreak = 0
	}
	if windowIsClean {
		ts.cleanStreak++
	} else {
		ts.cleanStreak = 0
	}

	ts.updateQualityStreaks(qualityCandidate)
	snapshot := ts.snapshot()

	// ── 10. Evaluate window-based status transitions ──────────────────────────
	switch ts.Status {
	case domain.StatusUnknown:
		if windowIsZero {
			ts.Status = domain.StatusDown
		} else if windowIsClean {
			ts.Status = domain.StatusUp
		} else {
			ts.Status = domain.StatusFlickering
		}

	case domain.StatusUp:
		if ts.badStreak >= ts.Thresholds.StreakUpToFlick {
			ts.Status = domain.StatusFlickering
			ts.cleanStreak = 0
			ts.zeroStreak = 0
		}

	case domain.StatusFlickering:
		if ts.zeroStreak >= ts.Thresholds.StreakFlickToDown {
			ts.Status = domain.StatusDown
			ts.badStreak = 0
			ts.aliveStreak = 0
		} else if ts.cleanStreak >= ts.Thresholds.StreakFlickToUp {
			ts.Status = domain.StatusUp
			ts.badStreak = 0
			ts.zeroStreak = 0
		}

	}

	// ── 11. Apply quality transition ──────────────────────────────────────────
	ts.applyQualityTransition(qualityCandidate, immediateBadQuality)

	transition.NewStatus = ts.Status
	transition.NewQuality = ts.Quality
	if transition.Changed() {
		ts.lastTransitionSnapshot = &snapshot
	} else {
		ts.lastTransitionSnapshot = nil
	}
	transition.Evidence = classifyProbeEvidence(r, ts.Thresholds, ts.Window)
	return transition
}

func (ts *TargetState) snapshot() targetStateSnapshot {
	return targetStateSnapshot{
		status:                  ts.Status,
		quality:                 ts.Quality,
		badStreak:               ts.badStreak,
		zeroStreak:              ts.zeroStreak,
		aliveStreak:             ts.aliveStreak,
		cleanStreak:             ts.cleanStreak,
		qualityBadStreak:        ts.qualityBadStreak,
		qualityDegradedStreak:   ts.qualityDegradedStreak,
		qualityGoodStreak:       ts.qualityGoodStreak,
		consecutiveZeroResults:  ts.consecutiveZeroResults,
		consecutiveAliveResults: ts.consecutiveAliveResults,
		consecutiveCleanProbes:  ts.consecutiveCleanProbes,
		recoveryCleanStreak:     ts.recoveryCleanStreak,
		recoveryDegradedStreak:  ts.recoveryDegradedStreak,
		lastSuccessAt:           ts.lastSuccessAt,
		hasHadResult:            ts.hasHadResult,
	}
}

func (ts *TargetState) restoreSnapshot(s targetStateSnapshot) {
	ts.Status = s.status
	ts.Quality = s.quality
	ts.badStreak = s.badStreak
	ts.zeroStreak = s.zeroStreak
	ts.aliveStreak = s.aliveStreak
	ts.cleanStreak = s.cleanStreak
	ts.qualityBadStreak = s.qualityBadStreak
	ts.qualityDegradedStreak = s.qualityDegradedStreak
	ts.qualityGoodStreak = s.qualityGoodStreak
	ts.consecutiveZeroResults = s.consecutiveZeroResults
	ts.consecutiveAliveResults = s.consecutiveAliveResults
	ts.consecutiveCleanProbes = s.consecutiveCleanProbes
	ts.recoveryCleanStreak = s.recoveryCleanStreak
	ts.recoveryDegradedStreak = s.recoveryDegradedStreak
	ts.lastSuccessAt = s.lastSuccessAt
	ts.hasHadResult = s.hasHadResult
}

func (ts *TargetState) updateQualityStreaks(candidate domain.QualityLevel) {
	switch candidate {
	case domain.QualityBad:
		ts.qualityBadStreak++
		ts.qualityDegradedStreak = 0
		ts.qualityGoodStreak = 0
	case domain.QualityDegraded:
		ts.qualityBadStreak = 0
		ts.qualityDegradedStreak++
		ts.qualityGoodStreak = 0
	case domain.QualityGood:
		ts.qualityBadStreak = 0
		ts.qualityDegradedStreak = 0
		ts.qualityGoodStreak++
	}
}

func (ts *TargetState) applyQualityTransition(candidate domain.QualityLevel, immediateBad bool) {
	if immediateBad {
		ts.Quality = domain.QualityBad
		return
	}

	switch ts.Quality {
	case domain.QualityGood:
		if ts.qualityBadStreak >= ts.Thresholds.QualityDegradeStreak {
			ts.Quality = domain.QualityBad
		} else if ts.qualityDegradedStreak >= ts.Thresholds.QualityDegradeStreak {
			ts.Quality = domain.QualityDegraded
		}
	case domain.QualityDegraded:
		if ts.qualityBadStreak >= ts.Thresholds.QualityDegradeStreak {
			ts.Quality = domain.QualityBad
		} else if ts.qualityGoodStreak >= ts.Thresholds.QualityRecoveryStreak {
			ts.Quality = domain.QualityGood
		}
	case domain.QualityBad:
		if ts.qualityGoodStreak >= ts.Thresholds.QualityRecoveryStreak {
			ts.Quality = domain.QualityGood
		} else if ts.qualityDegradedStreak >= ts.Thresholds.QualityRecoveryStreak {
			ts.Quality = domain.QualityDegraded
		}
	default:
		ts.Quality = domain.NormalizeQuality(candidate)
	}
}

func (ts *TargetState) classifyWindowQuality(successCount int, successPct, avgLatency, avgLoss, avgJitter float64) (domain.QualityLevel, bool) {
	if successCount == 0 || avgLoss >= ts.Thresholds.BadLossPct {
		return domain.QualityBad, true
	}

	driftPct := latestLatencyDriftPct(ts.Window, avgLatency)
	if avgJitter >= ts.Thresholds.BadJitterMs || driftPct >= ts.Thresholds.BadLatencyDriftPct {
		return domain.QualityBad, false
	}
	if successPct < ts.Thresholds.SuccessPct ||
		avgLoss >= ts.Thresholds.LossPct ||
		avgJitter >= ts.Thresholds.JitterMs ||
		driftPct >= ts.Thresholds.LatencyDriftPct {
		return domain.QualityDegraded, false
	}
	return domain.QualityGood, false
}

func latestLatencyDriftPct(window []ProbeResult, avgLatency float64) float64 {
	if avgLatency <= 0 {
		return 0
	}

	for i := len(window) - 1; i >= 0; i-- {
		if window[i].SuccessRate <= 0 || window[i].AvgLatency <= 0 {
			continue
		}
		return math.Abs(float64(window[i].AvgLatency)-avgLatency) / avgLatency * 100
	}
	return 0
}

// probeIsThresholdClean returns true when a single probe result meets the same
// clean criteria as windowIsClean: success rate at or above success_pct and
// packet loss below loss_pct. This ensures that a burst-3 probe with e.g.
// 1/3 success (33%) does not count toward the fast FLICKERING→UP streak.
func probeIsThresholdClean(r ProbeResult, t Thresholds) bool {
	return r.SuccessRate*100 >= t.SuccessPct && r.LossPct < t.LossPct
}

func computeWindowStats(window []ProbeResult) (successCount int, successRate, avgLatency, avgLoss, avgJitter float64) {
	if len(window) == 0 {
		return 0, 0, 0, 0, 0
	}

	latencies := make([]float64, 0, len(window))
	losses := make([]float64, 0, len(window))
	jitters := make([]float64, 0, len(window))
	for _, p := range window {
		if p.SuccessRate > 0 {
			successCount++
			if p.AvgLatency > 0 {
				latencies = append(latencies, float64(p.AvgLatency))
			}
		}
		losses = append(losses, p.LossPct)
		jitters = append(jitters, float64(p.JitterMs))
	}

	successRate = float64(successCount) / float64(len(window))
	avgLatency = trimmedMean(latencies)
	avgLoss = trimmedMean(losses)
	avgJitter = trimmedMean(jitters)
	return successCount, successRate, avgLatency, avgLoss, avgJitter
}

func trimmedMean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if len(sorted) > 2 {
		sorted = sorted[1 : len(sorted)-1]
	}

	total := 0.0
	for _, value := range sorted {
		total += value
	}
	return total / float64(len(sorted))
}

// VersionHash returns a deterministic int32 fingerprint of the threshold
// configuration. It changes whenever any threshold value changes, allowing
// analytics queries to group samples collected under identical thresholds.
func (t Thresholds) VersionHash() int32 {
	h := fnv.New32a()
	var buf [8]byte
	for _, f := range []float64{
		t.LossPct, t.BadLossPct, t.JitterMs, t.BadJitterMs, t.SuccessPct,
		t.LatencyDriftPct, t.BadLatencyDriftPct,
	} {
		binary.LittleEndian.PutUint64(buf[:], math.Float64bits(f))
		_, _ = h.Write(buf[:])
	}
	for _, i := range []int{
		t.WindowSize, t.StreakUpToFlick, t.StreakFlickToUp, t.StreakFlickToDown,
		t.StreakDownToFlick, t.FlickToUpProbes, t.DownAfterConsecutiveFailures,
		t.DownAfterNoSuccessSeconds, t.QualityDegradeStreak, t.QualityRecoveryStreak,
	} {
		binary.LittleEndian.PutUint64(buf[:], uint64(int64(i)))
		_, _ = h.Write(buf[:])
	}
	return int32(h.Sum32())
}

// classifyProbeEvidence returns a SampleEvidence describing the dominant quality
// driver for a single probe result evaluated against the given thresholds.
// The window is used only for latency-drift detection; nil is safe and disables
// drift evidence.
func classifyProbeEvidence(r ProbeResult, t Thresholds, window []ProbeResult) SampleEvidence {
	if r.SuccessRate == 0 {
		return SampleEvidence{
			ReasonCode: "consecutive_failures",
			Numeric:    map[string]float64{"loss_pct": 100},
		}
	}
	loss := r.LossPct
	jitter := float64(r.JitterMs)

	var driftPct float64
	if len(window) > 0 {
		_, _, avgLat, _, _ := computeWindowStats(window)
		driftPct = latestLatencyDriftPct(window, avgLat)
	}

	switch {
	case loss >= t.BadLossPct:
		return SampleEvidence{ReasonCode: "loss", Numeric: map[string]float64{"loss_pct": loss, "threshold": t.BadLossPct}}
	case jitter >= t.BadJitterMs:
		return SampleEvidence{ReasonCode: "jitter", Numeric: map[string]float64{"jitter_ms": jitter, "threshold": t.BadJitterMs}}
	case driftPct >= t.BadLatencyDriftPct:
		return SampleEvidence{ReasonCode: "latency_drift", Numeric: map[string]float64{"drift_pct": driftPct, "threshold": t.BadLatencyDriftPct}}
	case loss >= t.LossPct:
		return SampleEvidence{ReasonCode: "loss", Numeric: map[string]float64{"loss_pct": loss, "threshold": t.LossPct}}
	case jitter >= t.JitterMs:
		return SampleEvidence{ReasonCode: "jitter", Numeric: map[string]float64{"jitter_ms": jitter, "threshold": t.JitterMs}}
	case driftPct >= t.LatencyDriftPct:
		return SampleEvidence{ReasonCode: "latency_drift", Numeric: map[string]float64{"drift_pct": driftPct, "threshold": t.LatencyDriftPct}}
	default:
		return SampleEvidence{ReasonCode: "clean", Numeric: map[string]float64{"loss_pct": loss, "jitter_ms": jitter}}
	}
}
