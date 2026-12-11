// Package logsretention purges the append-only logs table on a rolling
// window (mem-reduction-plan.md Step 6), bounding regrowth after Step 0's
// one-time VACUUM FULL reclaims the existing bloat. Modeled on
// internal/topology's retention worker skeleton (startup pass + hourly
// ticker).
package logsretention

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"pinger/backend/internal/metrics"
)

const retentionCheckInterval = time.Hour

// batchSize is the number of rows removed per DELETE statement.
// batchDelay is a fixed pause between batches to bound WAL and vacuum churn
// on a table other readers (dashboards, status history) query concurrently.
const (
	batchSize  = 1000
	batchDelay = 250 * time.Millisecond
)

// RetentionStore is the db.Store subset the logs retention worker needs.
type RetentionStore interface {
	PurgeStatusChangeLogsBatch(ctx context.Context, cutoff time.Time, batchSize int) (int64, error)
	PurgeAuditLogsBatch(ctx context.Context, cutoff time.Time, batchSize int) (int64, error)
	CountEligibleStatusChangeLogs(ctx context.Context, cutoff time.Time) (int64, error)
	CountEligibleAuditLogs(ctx context.Context, cutoff time.Time) (int64, error)
}

// Config is the subset of config.LogsConfig the worker needs (avoids an
// import of the config package purely for two ints).
type Config struct {
	StatusChangeRetentionDays int
	AuditRetentionDays        int
}

// RetentionWorker periodically purges expired logs rows.
type RetentionWorker struct {
	store RetentionStore
	cfg   Config
	nowFn func() time.Time
}

// NewRetentionWorker returns a RetentionWorker.
func NewRetentionWorker(store RetentionStore, cfg Config) *RetentionWorker {
	return &RetentionWorker{store: store, cfg: cfg, nowFn: time.Now}
}

// StartRetentionWorker starts one background goroutine that adds 1 to wg.
// No-op (does not start a goroutine) when both retention windows are 0
// (keep forever).
func StartRetentionWorker(ctx context.Context, wg *sync.WaitGroup, store RetentionStore, cfg Config) {
	if cfg.StatusChangeRetentionDays <= 0 && cfg.AuditRetentionDays <= 0 {
		log.Printf("logs retention: both status_change and audit retention are 0 (keep forever) — worker not started")
		return
	}
	w := NewRetentionWorker(store, cfg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.run(ctx)
	}()
}

func (w *RetentionWorker) now() time.Time {
	if w.nowFn != nil {
		return w.nowFn()
	}
	return time.Now()
}

func (w *RetentionWorker) run(ctx context.Context) {
	// Run once at startup, then hourly.
	w.purgeOnce(ctx)
	t := time.NewTicker(retentionCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.purgeOnce(ctx)
		}
	}
}

func (w *RetentionWorker) purgeOnce(ctx context.Context) {
	if w.cfg.StatusChangeRetentionDays > 0 {
		cutoff := w.now().UTC().AddDate(0, 0, -w.cfg.StatusChangeRetentionDays)
		w.purgeCategory(ctx, "status_change", cutoff, w.store.PurgeStatusChangeLogsBatch)
		w.refreshLagGauge(ctx, "status_change", cutoff, w.store.CountEligibleStatusChangeLogs)
	}
	if w.cfg.AuditRetentionDays > 0 {
		cutoff := w.now().UTC().AddDate(0, 0, -w.cfg.AuditRetentionDays)
		w.purgeCategory(ctx, "audit", cutoff, w.store.PurgeAuditLogsBatch)
		w.refreshLagGauge(ctx, "audit", cutoff, w.store.CountEligibleAuditLogs)
	}
}

// purgeCategory runs bounded batches until a batch deletes fewer than
// batchSize rows (meaning nothing eligible remains) or ctx is cancelled. A
// batch that errors (e.g. lock/statement timeout) is simply retried on the
// next hourly cycle, not resumed on the spot — the deterministic (timestamp,
// id) ordering means the same oldest rows are eligible first every time.
func (w *RetentionWorker) purgeCategory(ctx context.Context, category string, cutoff time.Time, purgeBatch func(context.Context, time.Time, int) (int64, error)) {
	total := int64(0)
	for {
		if ctx.Err() != nil {
			return
		}
		deleted, err := purgeBatch(ctx, cutoff, batchSize)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Printf("logs retention: %s purge batch failed (will retry next cycle): %v", category, err)
			return
		}
		total += deleted
		if deleted > 0 {
			metrics.LogsPurgedTotal.WithLabelValues(category).Add(float64(deleted))
		}
		if deleted < int64(batchSize) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(batchDelay):
		}
	}
	if total > 0 {
		log.Printf("logs retention: purged %d %s log row(s) older than %s", total, category, cutoff.Format("2006-01-02"))
	}
}

func (w *RetentionWorker) refreshLagGauge(ctx context.Context, category string, cutoff time.Time, countEligible func(context.Context, time.Time) (int64, error)) {
	count, err := countEligible(ctx, cutoff)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("logs retention: failed to refresh %s purge-lag gauge: %v", category, err)
		return
	}
	metrics.LogsPurgeLagRows.WithLabelValues(category).Set(float64(count))
}
