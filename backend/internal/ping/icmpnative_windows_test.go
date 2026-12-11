//go:build windows

package ping

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeExecProbe returns a scripted (rtt, ok) pair without shelling out —
// keeps these tests fast and independent of real network conditions.
func fakeExecProbe(rtt int, ok bool) func(context.Context, string, int) (int, bool) {
	return func(ctx context.Context, ip string, timeoutMs int) (int, bool) {
		return rtt, ok
	}
}

func newTestNativeProber(t *testing.T, handleCap int, exec func(context.Context, string, int) (int, bool)) *icmpNativeProber {
	t.Helper()
	// killSwitch=false forces exec-only, bypassing the breaker and any real
	// IcmpSendEcho traffic — the handle pool itself (acquire/release/Close)
	// is still exercised via createHandle/icmpCloseHandle directly in the
	// tests that need it, using the real Windows API (confirmed working in
	// this environment for handle create/close even where echo itself is
	// blocked — see icmpnative_windows.go's package doc).
	p := &icmpNativeProber{
		handles:    make(chan uintptr, handleCap),
		handleCap:  handleCap,
		breaker:    newICMPCircuitBreaker(),
		killSwitch: false,
		execProbe:  exec,
		shutdown:   make(chan struct{}),
	}
	return p
}

func TestHandlePoolNeverExceedsCap(t *testing.T) {
	t.Parallel()
	const poolCap = 4
	p := newTestNativeProber(t, poolCap, fakeExecProbe(5, true))
	t.Cleanup(func() { p.Close() })

	var handles []uintptr
	for i := 0; i < poolCap; i++ {
		h, ok := p.acquireHandle(context.Background())
		if !ok {
			t.Fatalf("acquireHandle #%d failed", i)
		}
		handles = append(handles, h)
	}
	if p.created != poolCap {
		t.Errorf("created = %d, want %d", p.created, poolCap)
	}

	// A further acquire must block (no more capacity, none released yet) —
	// verify via a short-timeout context rather than actually blocking forever.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, ok := p.acquireHandle(ctx)
	if ok {
		t.Error("acquireHandle succeeded beyond handleCap with nothing released — pool cap not enforced")
	}

	for _, h := range handles {
		p.releaseHandle(h)
	}
	if len(p.handles) != poolCap {
		t.Errorf("pool length after releasing all = %d, want %d", len(p.handles), poolCap)
	}
}

func TestAcquireHandleWakesOnShutdown(t *testing.T) {
	t.Parallel()
	p := newTestNativeProber(t, 1, fakeExecProbe(5, true))

	h, ok := p.acquireHandle(context.Background())
	if !ok {
		t.Fatal("initial acquireHandle failed")
	}
	_ = h // deliberately not released — forces the next acquire to block

	done := make(chan struct{})
	var blockedOK bool
	go func() {
		defer close(done)
		_, blockedOK = p.acquireHandle(context.Background())
	}()

	// Give the goroutine a moment to actually reach the blocking select.
	time.Sleep(50 * time.Millisecond)
	close(p.shutdown)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("acquireHandle did not wake up within 2s of shutdown being closed")
	}
	if blockedOK {
		t.Error("acquireHandle returned ok=true after shutdown fired — expected the shutdown path")
	}
	icmpCloseHandle(h)
}

// TestCloseWaitsForActiveProbes drives the exact race Close's doc comment
// describes: a Probe() call in flight when Close is invoked must be allowed
// to finish (and its released handle must land in the drain, not leak) —
// Close must not return until that happens.
func TestCloseWaitsForActiveProbes(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	blockingExec := func(ctx context.Context, ip string, timeoutMs int) (int, bool) {
		<-release
		return 3, true
	}
	p := newTestNativeProber(t, 2, blockingExec)

	probeDone := make(chan struct{})
	go func() {
		defer close(probeDone)
		p.Probe(context.Background(), "203.0.113.5", 1000, 1)
	}()

	// Let Probe enter and register with activeWG before Close is called.
	time.Sleep(50 * time.Millisecond)

	closeDone := make(chan struct{})
	go func() {
		defer close(closeDone)
		p.Close()
	}()

	// Close must NOT complete while the probe is still blocked in exec.
	select {
	case <-closeDone:
		t.Fatal("Close returned before the in-flight Probe call finished")
	case <-time.After(150 * time.Millisecond):
	}

	close(release) // let the blocked exec call finish

	select {
	case <-probeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Probe did not finish after its exec call was unblocked")
	}
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the in-flight Probe finished")
	}
}

func TestProbeAfterCloseReturnsEmptyOutcomeImmediately(t *testing.T) {
	t.Parallel()
	p := newTestNativeProber(t, 2, fakeExecProbe(5, true))
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	start := time.Now()
	outcome := p.Probe(context.Background(), "203.0.113.6", 1000, 3)
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Errorf("Probe after Close took %s, want near-instant fail-fast", elapsed)
	}
	if outcome.SentEchoes != 0 || outcome.UsableEchoes != 0 {
		t.Errorf("Probe after Close = %+v, want a zero-value outcome", outcome)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	t.Parallel()
	p := newTestNativeProber(t, 2, fakeExecProbe(5, true))
	if err := p.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

// TestConcurrentAcquireReleaseUnderLoad drives many goroutines acquiring and
// releasing handles concurrently — the handle-pool concurrency test called
// for by mem-reduction-plan.md Step 7. Uses real IcmpCreateFile/
// IcmpCloseHandle (confirmed working in this environment) via
// execOnlyBurst's IPv4 path is not exercised here; this targets the pool
// primitives directly for speed and determinism.
func TestConcurrentAcquireReleaseUnderLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping under -short")
	}
	t.Parallel()

	const poolCap = 8
	const goroutines = 40
	const iterations = 25

	p := newTestNativeProber(t, poolCap, fakeExecProbe(5, true))
	t.Cleanup(func() { p.Close() })

	var successCount atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				h, ok := p.acquireHandle(ctx)
				cancel()
				if !ok {
					continue
				}
				successCount.Add(1)
				p.releaseHandle(h)
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("concurrent acquire/release did not complete within 30s — possible deadlock")
	}

	if got := successCount.Load(); got != goroutines*iterations {
		t.Errorf("successful acquire/release cycles = %d, want %d", got, goroutines*iterations)
	}
	if p.created > poolCap {
		t.Errorf("created = %d, exceeds handleCap = %d", p.created, poolCap)
	}
	if len(p.handles) != p.created {
		t.Errorf("pool length = %d after all releases, want %d (== created, none leaked/lost)", len(p.handles), p.created)
	}
}

// TestSelfTestTripsBreakerOnFailure covers NewICMPNativeProber's startup
// self-test path indirectly via the breaker it drives: a prober constructed
// with a self-test that cannot succeed (simulated by directly invoking
// TripNow, since this environment's IcmpSendEcho returns IP_GENERAL_FAILURE
// even for reachable targets — see icmpnative_windows.go's package doc)
// must end up in exec-only mode.
func TestBreakerTripNowForcesExecOnlyProbing(t *testing.T) {
	t.Parallel()
	var execCalls atomic.Int64
	exec := func(ctx context.Context, ip string, timeoutMs int) (int, bool) {
		execCalls.Add(1)
		return 4, true
	}
	p := newTestNativeProber(t, 2, exec)
	p.killSwitch = true // enable breaker-gated native attempts
	p.breaker.TripNow()
	t.Cleanup(func() { p.Close() })

	outcome := p.Probe(context.Background(), "203.0.113.7", 1000, 3)
	if outcome.UsableEchoes != 3 || outcome.SentEchoes != 3 {
		t.Fatalf("outcome = %+v, want all 3 echoes usable via exec fallback", outcome)
	}
	if got := execCalls.Load(); got != 3 {
		t.Errorf("exec calls = %d, want 3 (every echo should have gone through exec once the breaker was tripped)", got)
	}
}
