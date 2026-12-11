package sched

import (
	"testing"
	"time"
)

func TestSubnetLimiterPrunesIdleSubnetsAfterCleanupCycle(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	limiter := NewSubnetLimiter(2)
	limiter.cleanupEvery = time.Second
	limiter.now = func() time.Time { return now }

	limiter.Acquire("10.0.1.10")
	now = now.Add(100 * time.Millisecond)
	limiter.Release("10.0.1.10")

	now = now.Add(2 * time.Second)
	limiter.Acquire("10.0.2.10")
	limiter.Release("10.0.2.10")

	limiter.mu.Lock()
	if _, ok := limiter.limiters["10.0.1"]; !ok {
		t.Fatal("idle subnet was pruned before it stayed unused for a full cleanup cycle")
	}
	limiter.mu.Unlock()

	now = now.Add(2 * time.Second)
	limiter.Acquire("10.0.3.10")
	limiter.Release("10.0.3.10")

	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if _, ok := limiter.limiters["10.0.1"]; ok {
		t.Fatal("idle subnet was not pruned after staying unused across a cleanup cycle")
	}
}

func TestSubnetLimiterDoesNotPruneBlockedAcquirer(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	limiter := NewSubnetLimiter(1)
	limiter.cleanupEvery = time.Second
	limiter.now = func() time.Time { return now }

	limiter.Acquire("10.0.1.10")

	acquired := make(chan struct{})
	go func() {
		limiter.Acquire("10.0.1.20")
		close(acquired)
	}()

	waitForRefs(t, limiter, "10.0.1", 2)

	now = now.Add(2 * time.Second)
	limiter.Acquire("10.0.2.10")
	limiter.Release("10.0.2.10")

	limiter.mu.Lock()
	if _, ok := limiter.limiters["10.0.1"]; !ok {
		limiter.mu.Unlock()
		t.Fatal("subnet with a blocked acquirer was pruned")
	}
	limiter.mu.Unlock()

	limiter.Release("10.0.1.10")
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("blocked acquirer did not proceed after a permit was released")
	}
	limiter.Release("10.0.1.20")
}

func waitForRefs(t *testing.T, limiter *SubnetLimiter, key string, refs int) {
	t.Helper()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		limiter.mu.Lock()
		entry := limiter.limiters[key]
		got := 0
		if entry != nil {
			got = entry.refs
		}
		limiter.mu.Unlock()
		if got == refs {
			return
		}
		time.Sleep(time.Millisecond)
	}

	t.Fatalf("timed out waiting for subnet %s refs to reach %d", key, refs)
}
