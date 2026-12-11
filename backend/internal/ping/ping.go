package ping

import (
	"context"
	"time"
)

type Result struct {
	Success   bool
	LatencyMs int
}

// ProbeOutcome is the result of one probe burst. mem-reduction-plan.md Step 7:
// the scheduler cannot tell "0% success" from "no usable evidence at all"
// from a bare successRate float — UsableEchoes/SentEchoes cross that gap
// explicitly. For the exec-based probers (TCPProbe, and ICMPProbe's exec
// fallback), every attempted echo produces real evidence (success or a
// definite failure) — there is no "infrastructure error" concept off the
// native ICMP path — so UsableEchoes always equals SentEchoes there.
type ProbeOutcome struct {
	// SuccessRate is successes / UsableEchoes; 0 when UsableEchoes == 0.
	SuccessRate  float64
	AvgLatencyMs int
	JitterMs     int
	// SentEchoes is how many echoes were actually attempted this burst — may
	// be less than the configured burst if ctx was cancelled partway through.
	SentEchoes int
	// UsableEchoes is, of SentEchoes, how many produced real evidence
	// (success or a definite target failure). Echoes discarded as
	// infrastructure/unknown errors (native path only) are excluded. When
	// UsableEchoes == 0 the caller has no evidence at all this burst — see
	// the scheduler's no-data contract (sched.go).
	UsableEchoes int
}

type Prober interface {
	Probe(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome
}

func normalizeBurst(burst int) int {
	if burst <= 0 {
		return 1
	}
	return burst
}

func probeAttemptTimeout(timeoutMs int) time.Duration {
	if timeoutMs <= 0 {
		timeoutMs = 1000
	}
	return time.Duration(timeoutMs) * time.Millisecond
}
