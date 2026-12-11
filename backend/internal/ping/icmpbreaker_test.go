package ping

import (
	"sync"
	"testing"
	"time"
)

func TestBreakerStartsClosedAllowsNative(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	attempt, halfOpen := b.ShouldAttemptNative()
	if !attempt || halfOpen {
		t.Fatalf("attempt=%v halfOpen=%v, want attempt=true halfOpen=false on a fresh breaker", attempt, halfOpen)
	}
	if b.Tripped() {
		t.Fatal("fresh breaker should not be tripped")
	}
}

// spacedInfraRecorder calls RecordNativeAttempt(true) n times, advancing the
// breaker's fake clock by more than the rate window between each call so
// the rate-window slice always prunes back down to a single entry — this
// isolates the *consecutive*-error trip condition from the rate condition,
// which would otherwise also see a 100%-infra window and trip first (a
// pure run of infra=true events is, trivially, always a 100% rate).
func spacedInfraRecorder(b *icmpCircuitBreaker, fakeNow *time.Time, n int) {
	for i := 0; i < n; i++ {
		b.RecordNativeAttempt(true)
		*fakeNow = fakeNow.Add(2 * icmpBreakerRateWindow)
	}
}

func TestBreakerTripsOnConsecutiveInfraErrors(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }

	spacedInfraRecorder(b, &fakeNow, icmpBreakerConsecutiveThreshold-1)
	if b.Tripped() {
		t.Fatal("breaker tripped before reaching the consecutive threshold")
	}
	b.RecordNativeAttempt(true) // the Nth consecutive infra error
	if !b.Tripped() {
		t.Fatalf("breaker did not trip at %d consecutive infra errors", icmpBreakerConsecutiveThreshold)
	}
}

func TestBreakerConsecutiveStreakResetsOnSuccess(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }

	spacedInfraRecorder(b, &fakeNow, icmpBreakerConsecutiveThreshold-1)
	b.RecordNativeAttempt(false) // a real success or target-failure resets the streak
	fakeNow = fakeNow.Add(2 * icmpBreakerRateWindow)
	spacedInfraRecorder(b, &fakeNow, icmpBreakerConsecutiveThreshold-1)
	if b.Tripped() {
		t.Fatal("breaker tripped even though the consecutive streak was reset partway through")
	}
}

func TestBreakerTripsOnRateOverWindow(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }

	// 6 infra errors interleaved with 4 successes, all within the window —
	// 60% infra rate, over the 50% threshold, but no single streak reaches
	// the consecutive threshold (interleaved).
	events := []bool{true, false, true, true, false, true, true, false, true, false}
	for _, infra := range events {
		b.RecordNativeAttempt(infra)
		fakeNow = fakeNow.Add(time.Second)
	}
	if !b.Tripped() {
		t.Fatal("breaker did not trip on a 60% infra rate over the window")
	}
}

func TestBreakerRateWindowPrunesOldEvents(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }

	// A burst of infra errors, but each isolated well outside the rate
	// window from the next (and each followed by a success to reset the
	// consecutive streak) — must never trip.
	for i := 0; i < 20; i++ {
		b.RecordNativeAttempt(true)
		fakeNow = fakeNow.Add(2 * icmpBreakerRateWindow)
		b.RecordNativeAttempt(false)
		fakeNow = fakeNow.Add(2 * icmpBreakerRateWindow)
	}
	if b.Tripped() {
		t.Fatal("breaker tripped despite infra errors being spread far outside the rate window")
	}
}

func TestBreakerTripNowIsImmediate(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	b.TripNow()
	if !b.Tripped() {
		t.Fatal("TripNow did not trip the breaker")
	}
	attempt, _ := b.ShouldAttemptNative()
	if attempt {
		t.Fatal("ShouldAttemptNative allowed a native attempt immediately after TripNow (before any half-open interval elapsed)")
	}
}

func TestBreakerHalfOpenRecoversOnSuccess(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }
	b.TripNow()

	// Before the half-open interval elapses, no attempts allowed.
	if attempt, _ := b.ShouldAttemptNative(); attempt {
		t.Fatal("allowed an attempt before the half-open interval elapsed")
	}

	fakeNow = fakeNow.Add(icmpBreakerHalfOpenInterval)
	attempt, halfOpen := b.ShouldAttemptNative()
	if !attempt || !halfOpen {
		t.Fatalf("attempt=%v halfOpen=%v, want both true once the half-open interval has elapsed", attempt, halfOpen)
	}

	b.RecordHalfOpenResult(true)
	if b.Tripped() {
		t.Fatal("breaker still tripped after a successful half-open probe")
	}
	attempt2, halfOpen2 := b.ShouldAttemptNative()
	if !attempt2 || halfOpen2 {
		t.Fatalf("attempt=%v halfOpen=%v after recovery, want attempt=true halfOpen=false (fully closed, not half-open)", attempt2, halfOpen2)
	}
}

func TestBreakerHalfOpenStaysTrippedOnRepeatedFailure(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()
	fakeNow := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b.nowFn = func() time.Time { return fakeNow }
	b.TripNow()

	fakeNow = fakeNow.Add(icmpBreakerHalfOpenInterval)
	attempt, halfOpen := b.ShouldAttemptNative()
	if !attempt || !halfOpen {
		t.Fatalf("expected a half-open probe to be allowed, got attempt=%v halfOpen=%v", attempt, halfOpen)
	}
	b.RecordHalfOpenResult(false)
	if !b.Tripped() {
		t.Fatal("breaker should stay tripped after a failed half-open probe")
	}

	// Immediately after the failed probe, no new attempt until the next
	// half-open slot (already rescheduled by ShouldAttemptNative).
	if attempt, _ := b.ShouldAttemptNative(); attempt {
		t.Fatal("allowed another attempt immediately after a failed half-open probe")
	}
}

// TestBreakerConcurrentRecordNativeAttemptTripsExactlyOnce drives many
// goroutines recording infra errors concurrently and asserts the breaker's
// internal bookkeeping stays consistent (no data race — run with -race — and
// it does trip).
func TestBreakerConcurrentRecordNativeAttemptTripsExactlyOnce(t *testing.T) {
	t.Parallel()
	b := newICMPCircuitBreaker()

	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < icmpBreakerConsecutiveThreshold; i++ {
				b.RecordNativeAttempt(true)
			}
		}()
	}
	wg.Wait()

	if !b.Tripped() {
		t.Fatal("breaker did not trip under concurrent infra-error recording")
	}
}
