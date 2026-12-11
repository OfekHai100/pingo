package ping

import (
	"sync"
	"time"
)

// icmpBreakerConsecutiveThreshold and icmpBreakerRateThreshold: trip
// thresholds for the native→exec circuit breaker (mem-reduction-plan.md
// Step 7). This is a prober-level breaker — one shared instance observing
// native infrastructure failures across all concurrent calls, distinct from
// the per-target no-data scheduling backoff in sched.go (see
// icmpNativeProber's doc comment for why the two must never be conflated).
const (
	icmpBreakerConsecutiveThreshold = 20
	icmpBreakerRateThreshold        = 0.5
	icmpBreakerRateWindow           = time.Minute
	icmpBreakerHalfOpenInterval     = 10 * time.Minute
	// icmpBreakerRateMinSamples guards the rate condition against tiny
	// sample sizes: without it, a single infra event is trivially a 100%
	// "rate" and would trip the breaker on one unlucky call. Below this
	// many observations in the window, only the consecutive-error
	// condition can trip.
	icmpBreakerRateMinSamples = 10
)

// icmpCircuitBreaker tracks native ICMP infrastructure-error health across
// all concurrent callers of one prober and decides whether native calls
// should currently be attempted. Thread-safe.
//
// Trip conditions (either): icmpBreakerConsecutiveThreshold consecutive
// native infra errors, or more than icmpBreakerRateThreshold of native calls
// infra-failing within the trailing icmpBreakerRateWindow. Both are recorded
// on every native attempt — including attempts whose per-echo exec retry
// then succeeded, since the native API was still broken for that call even
// though the burst ended up with usable data (driving the breaker off the
// no-data streak would keep paying failed native calls indefinitely).
type icmpCircuitBreaker struct {
	mu sync.Mutex

	tripped        bool
	consecutiveErr int
	window         []breakerEvent // pruned to icmpBreakerRateWindow on each record

	halfOpenAt time.Time // next time a half-open probe is allowed while tripped

	nowFn func() time.Time // injectable for tests
}

type breakerEvent struct {
	at    time.Time
	infra bool
}

func newICMPCircuitBreaker() *icmpCircuitBreaker {
	return &icmpCircuitBreaker{nowFn: time.Now}
}

func (b *icmpCircuitBreaker) now() time.Time {
	if b.nowFn != nil {
		return b.nowFn()
	}
	return time.Now()
}

// RecordNativeAttempt records the outcome of one native IcmpSendEcho call
// (infra=true for a classInfra result, false for classSuccess/
// classTargetFailure — both of the latter prove the native call itself
// worked) and re-evaluates the trip condition.
func (b *icmpCircuitBreaker) RecordNativeAttempt(infra bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.now()
	if infra {
		b.consecutiveErr++
	} else {
		b.consecutiveErr = 0
	}
	b.window = append(b.window, breakerEvent{at: now, infra: infra})
	b.window = pruneBreakerWindow(b.window, now)

	if b.tripped {
		return
	}
	if b.consecutiveErr >= icmpBreakerConsecutiveThreshold || breakerRateExceeded(b.window) {
		b.trip(now)
	}
}

// TripNow trips the breaker immediately regardless of thresholds — for
// DLL/proc load failure or IcmpCreateFile returning INVALID_HANDLE_VALUE,
// checked once at startup via a self-test echo.
func (b *icmpCircuitBreaker) TripNow() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trip(b.now())
}

func (b *icmpCircuitBreaker) trip(now time.Time) {
	b.tripped = true
	b.halfOpenAt = now.Add(icmpBreakerHalfOpenInterval)
}

// ShouldAttemptNative reports whether the caller should try native ICMP
// right now. While tripped, allows exactly one half-open attempt per
// icmpBreakerHalfOpenInterval (the caller is expected to run a self-test
// echo and call RecordHalfOpenResult with the outcome) and refuses all
// other calls in between.
func (b *icmpCircuitBreaker) ShouldAttemptNative() (attempt bool, isHalfOpenProbe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.tripped {
		return true, false
	}
	now := b.now()
	if !now.Before(b.halfOpenAt) {
		// Claim this half-open slot immediately (not after the result comes
		// back) so concurrent callers don't all attempt a half-open probe at
		// once; a failed probe reschedules the next slot in
		// RecordHalfOpenResult.
		b.halfOpenAt = now.Add(icmpBreakerHalfOpenInterval)
		return true, true
	}
	return false, false
}

// RecordHalfOpenResult reports the outcome of a half-open self-test probe.
// On success, resets and re-enables native calls; on failure, the breaker
// stays tripped (the next half-open slot was already scheduled by
// ShouldAttemptNative).
func (b *icmpCircuitBreaker) RecordHalfOpenResult(success bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if success {
		b.tripped = false
		b.consecutiveErr = 0
		b.window = nil
	}
}

// Tripped reports the current breaker state, for the
// pinger_icmp_native_active gauge.
func (b *icmpCircuitBreaker) Tripped() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tripped
}

func pruneBreakerWindow(events []breakerEvent, now time.Time) []breakerEvent {
	cutoff := now.Add(-icmpBreakerRateWindow)
	i := 0
	for i < len(events) && events[i].at.Before(cutoff) {
		i++
	}
	if i == 0 {
		return events
	}
	return append([]breakerEvent(nil), events[i:]...)
}

func breakerRateExceeded(events []breakerEvent) bool {
	if len(events) < icmpBreakerRateMinSamples {
		return false
	}
	infra := 0
	for _, e := range events {
		if e.infra {
			infra++
		}
	}
	return float64(infra)/float64(len(events)) > icmpBreakerRateThreshold
}
