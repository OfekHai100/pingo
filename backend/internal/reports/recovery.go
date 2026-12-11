package reports

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

const (
	staleRecoveryInterval = time.Minute
	staleRunningJobAge    = reportJobTimeout + 5*time.Minute
)

// StaleJobStore is the db.Store subset needed by the report job recovery loop.
type StaleJobStore interface {
	RecoverStaleJobs(ctx context.Context, cutoff time.Time) (int, error)
}

// StartStaleJobRecovery periodically requeues stale running report jobs that
// were interrupted in an idempotent analysis stage.
func StartStaleJobRecovery(ctx context.Context, wg *sync.WaitGroup, store StaleJobStore) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		runStaleJobRecovery(ctx, store)
	}()
}

func runStaleJobRecovery(ctx context.Context, store StaleJobStore) {
	recoverStaleJobs(ctx, store, time.Now().UTC()) //nolint:errcheck

	t := time.NewTicker(staleRecoveryInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			recoverStaleJobs(ctx, store, now.UTC()) //nolint:errcheck
		}
	}
}

func recoverStaleJobs(ctx context.Context, store StaleJobStore, now time.Time) (int, error) {
	cutoff := now.Add(-staleRunningJobAge)
	n, err := store.RecoverStaleJobs(ctx, cutoff)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return 0, err
		}
		log.Printf("report recovery: stale job scan: %v", err)
		return 0, err
	}
	if n > 0 {
		log.Printf("report recovery: requeued %d stale running job(s)", n)
	}
	return n, nil
}
