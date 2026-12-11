package rollup

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

const (
	rollupOutcomeSuccess = "success"
	rollupOutcomeFailed  = "failed"
)

type RollupJob struct {
	store *db.Store
	cfg   *config.Config
	loc   *time.Location

	listTargetsFn func(context.Context) ([]domain.Target, error)

	// Analytics path — primary data path (legacy biased rollup removed in Prompt 21).
	fetchPingHistorySamplesFn  func(context.Context, int64, time.Time, time.Time) (*analytics.Sample, []analytics.Sample, error)
	upsertHourlyRollupFn       func(context.Context, *domain.HourlyRollup) error
	upsertDailyRollupV2Fn      func(context.Context, *domain.DailyRollupV2) error
	upsertIncidentStartHoursFn func(context.Context, int64, time.Time, map[int]db.HourStatusCounts) error
	nowFn                      func() time.Time
}

func NewRollupJob(store *db.Store, cfg *config.Config) *RollupJob {
	loc := cfg.Rollup.Location
	if loc == nil {
		loc = time.UTC
	}

	job := &RollupJob{
		store: store,
		cfg:   cfg,
		loc:   loc,
	}
	job.listTargetsFn = store.ListTargets
	// Analytics injectable functions default to nil; wrappers fall back to store.
	return job
}

func (j *RollupJob) now() time.Time {
	if j.nowFn != nil {
		return j.nowFn()
	}
	return time.Now()
}

// Start runs the rollup job daily at the configured time.
func (j *RollupJob) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	parts := strings.Split(j.cfg.Rollup.RunAt, ":")
	hour, minute := 2, 10
	if len(parts) == 2 {
		h, err := strconv.Atoi(parts[0])
		if err == nil {
			hour = h
		}
		m, err := strconv.Atoi(parts[1])
		if err == nil {
			minute = m
		}
	}

	log.Printf("rollup: scheduled daily at %02d:%02d (%s)", hour, minute, j.loc)
	j.logCompactionGateConfig()
	defer log.Printf("rollup: stopped")

	for {
		if ctx.Err() != nil {
			return
		}

		now := time.Now().In(j.loc)
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, j.loc)
		if now.After(next) {
			next = next.AddDate(0, 0, 1)
		}
		sleepDur := time.Until(next.UTC())
		log.Printf("rollup: next run in %s", sleepDur.Round(time.Minute))

		timer := time.NewTimer(sleepDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		// Process yesterday (complete day) then today (partial day so intraday
		// panels have fresh hourly rollup data until the next nightly run).
		yesterday := time.Now().In(j.loc).AddDate(0, 0, -1)
		if err := j.RunOnce(ctx, yesterday); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("rollup: failed: %v", err)
		}
		if ctx.Err() == nil {
			if err := j.RunOnce(ctx, time.Now().In(j.loc)); err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Printf("rollup: today intraday failed: %v", err)
			}
		}

		// Ensure partitions for next week
		if err := j.store.EnsureCurrentAndNextPartitions(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("rollup: failed to ensure partitions: %v", err)
		}

		// Collapse sustained-DOWN raw samples now that the day's rollups are
		// persisted — only rows older than the cutoff are touched, so the data the
		// rollups (and the 24h incident view) depend on is left intact.
		downOK := j.thinDownHistory(ctx)
		// Second pass: collapse all statuses beyond the 7-day detail window to
		// N-minute buckets. Hourly rollup tables retain analytic accuracy.
		allOK := j.thinAllHistory(ctx)

		// Partition compaction only runs once both thinning passes have
		// reported success this run — see runPartitionCompaction.
		j.runPartitionCompaction(ctx, downOK && allOK)
	}
}

// thinAllHistory collapses all raw ping_history samples older than the
// configured cutoff to N-minute-bucket resolution, across all statuses. No-op
// (reported as success — nothing to gate compaction on) when rollups are
// disabled. Best-effort: failures are logged and never abort the nightly run.
// Returns true only when the pass ran and completed without error — see
// runPartitionCompaction, which gates on this rather than partition age
// alone.
func (j *RollupJob) thinAllHistory(ctx context.Context) bool {
	if !j.cfg.Rollup.Enable {
		return true
	}
	hours := j.cfg.Rollup.PingHistoryThinAfterHours
	if hours <= 0 {
		return true
	}
	bucket := j.cfg.Rollup.PingHistoryThinBucketMinutes
	if bucket <= 0 {
		bucket = 5
	}
	cutoff := j.now().Add(-time.Duration(hours) * time.Hour)
	deleted, err := j.store.ThinAllHistoryOlderThan(ctx, cutoff, bucket)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("rollup: failed to thin all ping_history to %d-minute buckets: %v", bucket, err)
		}
		return false
	}
	if deleted > 0 {
		log.Printf("rollup: thinned %d ping_history samples older than %dh to %d-minute resolution", deleted, hours, bucket)
	}
	return true
}

// thinDownHistory removes redundant sustained-DOWN raw samples older than the
// configured cutoff, keeping ~one DOWN row per target-hour. No-op (reported
// as success) when rollups are disabled. Best-effort: failures are logged and
// never abort the nightly run. Return value: see thinAllHistory.
func (j *RollupJob) thinDownHistory(ctx context.Context) bool {
	if !j.cfg.Rollup.Enable {
		return true
	}
	hours := j.cfg.Rollup.PingHistoryDownThinAfterHours
	if hours <= 0 {
		return true
	}
	cutoff := j.now().Add(-time.Duration(hours) * time.Hour)
	deleted, err := j.store.ThinDownHistoryOlderThan(ctx, cutoff)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("rollup: failed to thin sustained-DOWN ping_history: %v", err)
		}
		return false
	}
	if deleted > 0 {
		log.Printf("rollup: thinned %d redundant sustained-DOWN ping_history samples older than %dh (kept ~1 per target-hour)", deleted, hours)
	}
	return true
}

// RunOnce computes analytics rollups for a given day from persisted ping_history samples.
// Per-target errors are logged but do not cause RunOnce to return an error.
func (j *RollupJob) RunOnce(ctx context.Context, day time.Time) error {
	dayStart, dayEnd := j.dayBounds(day)
	log.Printf("rollup: computing for %s (%s)", dayStart.Format("2006-01-02"), j.loc)

	targets, err := j.listTargets(ctx)
	if err != nil {
		j.recordRunMetrics(0, 0, rollupOutcomeFailed)
		return fmt.Errorf("list targets: %w", err)
	}

	failedTargets := 0
	if ctx.Err() == nil {
		failedTargets = j.runAnalyticsForDay(ctx, dayStart, dayEnd, targets)
	}

	outcome := rollupOutcomeSuccess
	if failedTargets > 0 {
		outcome = rollupOutcomeFailed
	}
	j.recordRunMetrics(len(targets), failedTargets, outcome)
	return nil
}

func (j *RollupJob) listTargets(ctx context.Context) ([]domain.Target, error) {
	if j.listTargetsFn != nil {
		return j.listTargetsFn(ctx)
	}
	return j.store.ListTargets(ctx)
}

func rollupFailureRatio(totalTargets, failedTargets int) float64 {
	if totalTargets == 0 || failedTargets <= 0 {
		return 0
	}
	return float64(failedTargets) / float64(totalTargets)
}

func (j *RollupJob) recordRunMetrics(totalTargets, failedTargets int, outcome string) {
	metrics.RollupRunsTotal.WithLabelValues(outcome).Inc()
	metrics.RollupLastRunUnix.Set(float64(time.Now().Unix()))
	metrics.RollupLastRunTargets.Set(float64(totalTargets))
	metrics.RollupLastRunFailures.Set(float64(failedTargets))
	metrics.RollupLastRunFailureRatio.Set(rollupFailureRatio(totalTargets, failedTargets))
	if outcome == rollupOutcomeSuccess {
		metrics.RollupLastRunSuccessful.Set(1)
		return
	}
	metrics.RollupLastRunSuccessful.Set(0)
}

func (j *RollupJob) dayBounds(day time.Time) (time.Time, time.Time) {
	localDay := day.In(j.loc)
	dayStart := time.Date(localDay.Year(), localDay.Month(), localDay.Day(), 0, 0, 0, 0, j.loc)
	return dayStart, dayStart.AddDate(0, 0, 1)
}
