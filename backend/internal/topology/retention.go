// Package topology purges auto-created correlated-outage topologies once
// they age past the effective ping-history retention window, unless the
// user has explicitly saved them (see internal/db.SetTopologySaved).
package topology

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

const retentionCheckInterval = time.Hour
const retentionBatchSize = 200

// RetentionStore is the db.Store subset the retention worker needs.
type RetentionStore interface {
	// PurgeExpiredAutoTopologies deletes auto-created, unsaved topologies
	// whose created_at is older than olderThan. Returns the deleted IDs.
	// Never deletes manually created or saved topologies.
	PurgeExpiredAutoTopologies(ctx context.Context, olderThan time.Time, maxCount int) ([]int64, error)
}

// EffectiveRetentionDaysFunc reports the current effective raw-history
// retention window in days (rollup.PingHistoryRetentionController.
// RetentionStatus().EffectiveRetentionDays). Auto-created topologies are
// frozen snapshots built from ping-history-derived events, so once that
// underlying history has aged out of retention, the snapshot no longer
// reflects any data the app still keeps - it's read fresh on every purge
// pass since the effective window can shift with disk budget or host
// capacity. A non-positive value disables purging for that pass.
type EffectiveRetentionDaysFunc func() int

// RetentionWorker periodically purges expired auto-created topologies.
type RetentionWorker struct {
	store           RetentionStore
	retentionDaysFn EffectiveRetentionDaysFunc
}

// NewRetentionWorker returns a RetentionWorker.
func NewRetentionWorker(store RetentionStore, retentionDaysFn EffectiveRetentionDaysFunc) *RetentionWorker {
	return &RetentionWorker{store: store, retentionDaysFn: retentionDaysFn}
}

// StartRetentionWorker starts one background goroutine that adds 1 to wg.
func StartRetentionWorker(ctx context.Context, wg *sync.WaitGroup, store RetentionStore, retentionDaysFn EffectiveRetentionDaysFunc) {
	w := NewRetentionWorker(store, retentionDaysFn)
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
	days := w.retentionDaysFn()
	if days <= 0 {
		return
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	ids, err := w.store.PurgeExpiredAutoTopologies(ctx, cutoff, retentionBatchSize)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("topology retention: purge query: %v", err)
		return
	}

	if len(ids) == 0 {
		return
	}

	log.Printf("topology retention: purged %d auto-created topologies older than %d day(s)", len(ids), days)
}
