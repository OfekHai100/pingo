package db

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

func TestListTargetsCachedCoalescesConcurrentRefreshes(t *testing.T) {
	store := &Store{}

	var fetchCalls atomic.Int32
	expected := []domain.Target{{ID: 1, IP: "10.0.0.1"}}
	start := make(chan struct{})

	fetch := func(ctx context.Context) ([]domain.Target, error) {
		fetchCalls.Add(1)
		<-start
		time.Sleep(25 * time.Millisecond)
		return expected, nil
	}

	const callers = 8
	results := make([][]domain.Target, callers)
	var wg sync.WaitGroup
	wg.Add(callers)

	for i := 0; i < callers; i++ {
		go func(index int) {
			defer wg.Done()
			results[index] = store.listTargetsCached(context.Background(), fetch)
		}(i)
	}

	time.Sleep(25 * time.Millisecond)
	close(start)
	wg.Wait()

	if got := fetchCalls.Load(); got != 1 {
		t.Fatalf("fetch called %d times, want 1", got)
	}

	for i, result := range results {
		if len(result) != len(expected) || result[0].ID != expected[0].ID || result[0].IP != expected[0].IP {
			t.Fatalf("result %d = %+v, want %+v", i, result, expected)
		}
	}

	cached := store.listTargetsCached(context.Background(), fetch)
	if got := fetchCalls.Load(); got != 1 {
		t.Fatalf("cached fetch called %d times after warm read, want 1", got)
	}
	if len(cached) != len(expected) || cached[0].ID != expected[0].ID || cached[0].IP != expected[0].IP {
		t.Fatalf("cached result = %+v, want %+v", cached, expected)
	}
}

func TestListTargetsCachedSkipsStaleRefreshAfterInvalidation(t *testing.T) {
	store := &Store{}

	var fetchCalls atomic.Int32
	firstFetchStarted := make(chan struct{})
	allowFirstFetch := make(chan struct{})

	fetch := func(ctx context.Context) ([]domain.Target, error) {
		call := fetchCalls.Add(1)
		if call == 1 {
			close(firstFetchStarted)
			<-allowFirstFetch
			return []domain.Target{{ID: 1, IP: "10.0.0.1"}}, nil
		}
		return []domain.Target{{ID: 2, IP: "10.0.0.2"}}, nil
	}

	resultCh := make(chan []domain.Target, 1)
	go func() {
		resultCh <- store.listTargetsCached(context.Background(), fetch)
	}()

	select {
	case <-firstFetchStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first fetch to start")
	}

	store.InvalidateTargetCache()
	close(allowFirstFetch)

	var result []domain.Target
	select {
	case result = <-resultCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for cache refresh")
	}

	if got := fetchCalls.Load(); got != 2 {
		t.Fatalf("fetch called %d times, want 2", got)
	}
	if len(result) != 1 || result[0].ID != 2 {
		t.Fatalf("result = %+v, want refreshed target 2", result)
	}

	cached := store.snapshotTargetCache()
	if len(cached) != 1 || cached[0].ID != 2 {
		t.Fatalf("cached result = %+v, want target 2", cached)
	}
}

// TestTargetCacheIsPerStoreNotShared is the regression test for the
// package-global cache: two independent *Store instances (as would exist for
// two pools, or across parallel tests) must never observe each other's
// cached target list. Before the fix, warming store A's cache would make
// store B (a distinct pool/DB) instantly return A's stale data.
func TestTargetCacheIsPerStoreNotShared(t *testing.T) {
	storeA := &Store{}
	storeB := &Store{}

	fetchA := func(context.Context) ([]domain.Target, error) {
		return []domain.Target{{ID: 1, IP: "10.0.0.1"}}, nil
	}
	fetchB := func(context.Context) ([]domain.Target, error) {
		return []domain.Target{{ID: 2, IP: "10.0.0.2"}}, nil
	}

	gotA := storeA.listTargetsCached(context.Background(), fetchA)
	if len(gotA) != 1 || gotA[0].ID != 1 {
		t.Fatalf("storeA result = %+v, want target 1", gotA)
	}

	// storeB has never fetched; its cache must be empty, not storeA's data.
	if cached := storeB.snapshotTargetCache(); cached != nil {
		t.Fatalf("storeB cache = %+v, want nil (must not see storeA's cached data)", cached)
	}

	gotB := storeB.listTargetsCached(context.Background(), fetchB)
	if len(gotB) != 1 || gotB[0].ID != 2 {
		t.Fatalf("storeB result = %+v, want target 2", gotB)
	}

	// Invalidating storeA must not affect storeB's independently-warmed cache.
	storeA.InvalidateTargetCache()
	if cached := storeB.snapshotTargetCache(); len(cached) != 1 || cached[0].ID != 2 {
		t.Fatalf("storeB cache after storeA invalidation = %+v, want unchanged target 2", cached)
	}
}
