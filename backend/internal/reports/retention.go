package reports

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

const retentionCheckInterval = time.Hour
const retentionBatchSize = 100

// RetentionStore is the db.Store subset the retention worker needs.
type RetentionStore interface {
	// PurgeExpiredJobs deletes terminal jobs past their retain_until deadline.
	// Returns the IDs of deleted jobs so artifact files can be cleaned up.
	// Never deletes queued or running jobs.
	PurgeExpiredJobs(ctx context.Context, now time.Time, maxCount int) ([]string, error)
}

// RetentionWorker periodically purges expired report jobs and their artifacts.
// It only deletes jobs that are in a terminal state (complete, partial, failed,
// cancelled) and whose retain_until is in the past.
//
// Deletion order:
//  1. DB rows removed first (atomic status guard) — Grafana remote-read bridge
//     immediately stops serving data for deleted job IDs.
//  2. Artifact files removed from storage afterwards (best-effort).
//
// If artifact deletion fails the DB row is already gone; files are orphaned but
// do not leak data. The worker will not retry them (no retry table).
type RetentionWorker struct {
	store   RetentionStore
	storage *Storage
}

// NewRetentionWorker returns a RetentionWorker.
func NewRetentionWorker(store RetentionStore, storage *Storage) *RetentionWorker {
	return &RetentionWorker{store: store, storage: storage}
}

// StartRetentionWorker starts one background goroutine that adds 1 to wg.
func StartRetentionWorker(ctx context.Context, wg *sync.WaitGroup, store RetentionStore, storage *Storage) {
	w := NewRetentionWorker(store, storage)
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.run(ctx)
	}()
}

func (w *RetentionWorker) run(ctx context.Context) {
	// Run once at startup, then hourly.
	w.purge(ctx)
	t := time.NewTicker(retentionCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.purge(ctx)
		}
	}
}

func (w *RetentionWorker) purge(ctx context.Context) {
	now := time.Now().UTC()
	ids, err := w.store.PurgeExpiredJobs(ctx, now, retentionBatchSize)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("retention: purge query: %v", err)
		return
	}

	if len(ids) == 0 {
		return
	}

	log.Printf("retention: purged %d expired job(s) from DB", len(ids))

	// DB rows are gone — Grafana bridge will no longer serve data for these IDs.
	// Now remove artifact files from storage (best-effort; orphans are acceptable).
	for _, id := range ids {
		if w.storage != nil {
			w.storage.RemoveAll(id)
		}
	}
}
