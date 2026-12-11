package rollup

import (
	"context"
	"log"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/metrics"
)

const (
	pingHistoryRetentionCheckInterval = 15 * time.Minute
	pingHistoryStartupRecheckDelay    = 10 * time.Second
	retentionPartitionSlackDays       = 8
	bytesPerGiB                       = int64(1 << 30)
	// pingHistoryResumeMarginPct is the hysteresis gap below the pause threshold
	// at which paused raw-history writes resume.
	pingHistoryResumeMarginPct = 5
)

type pingHistoryRetentionStore interface {
	DropPartitionsOlderThanDays(context.Context, int) error
	GetStorageStats(context.Context) (db.StorageStats, error)
	EnsureCurrentAndNextPartitions(context.Context) error
}

// ProbeRateSnapshot contains the live status mix and intervals needed to
// project how many ping_history rows the scheduler will write per day.
type ProbeRateSnapshot struct {
	TargetCount       int
	UpCount           int
	FlickeringCount   int
	DownCount         int
	UpSeconds         int
	FlickeringSeconds int
	DownMinSeconds    int
	DownMaxSeconds    int
}

type ProbeRateSnapshotFunc func() ProbeRateSnapshot

type RetentionStatus struct {
	Enabled                   bool       `json:"enabled"`
	AppDataBudgetBytes        int64      `json:"app_data_budget_bytes"`
	NonHistoryReserveBytes    int64      `json:"non_history_reserve_bytes"`
	PingHistoryBudgetBytes    int64      `json:"ping_history_budget_bytes"`
	DatabaseBytes             int64      `json:"database_bytes"`
	PingHistoryBytes          int64      `json:"ping_history_bytes"`
	NonHistoryBytes           int64      `json:"non_history_bytes"`
	ProjectedRowsPerDay       float64    `json:"projected_rows_per_day"`
	ProjectedDailyBytes       int64      `json:"projected_daily_bytes"`
	ProjectedPingHistoryBytes int64      `json:"projected_ping_history_bytes"`
	ProjectedAppDataBytes     int64      `json:"projected_app_data_bytes"`
	ConfiguredRetentionDays   int        `json:"configured_retention_days"`
	EffectiveRetentionDays    int        `json:"effective_retention_days"`
	MinimumRetentionDays      int        `json:"minimum_retention_days"`
	AtBudget                  bool       `json:"at_budget"`
	MinimumCannotFit          bool       `json:"minimum_cannot_fit"`
	HistoryWritePaused        bool       `json:"history_write_paused"`
	LastEvaluatedAt           *time.Time `json:"last_evaluated_at"`
	// Thinning policy fields (config-derived, always populated).
	DownThinAfterHours   int `json:"down_thin_after_hours"`
	ThinAfterHours       int `json:"thin_after_hours"`
	ThinBucketMinutes    int `json:"thin_bucket_minutes"`
	// Thinning-adjusted projections: what storage will actually look like after
	// the nightly thinning passes eliminate redundant high-frequency samples.
	ProjectedPingHistoryBytesAfterThinning int64   `json:"projected_ping_history_bytes_after_thinning"`
	ProjectedAppDataBytesAfterThinning     int64   `json:"projected_app_data_bytes_after_thinning"`
	ThinningFactor                         float64 `json:"thinning_factor"`
}

// PingHistoryRetentionController applies configured retention and, when a
// storage budget is enabled, shortens it before projected raw-history growth
// can consume the application's allocated persistent-data budget.
type PingHistoryRetentionController struct {
	store      pingHistoryRetentionStore
	cfg        config.RollupConfig
	snapshotFn ProbeRateSnapshotFunc
	status     atomic.Pointer[RetentionStatus]
	lastDays   atomic.Int64
	paused     atomic.Bool
	// budgetOverride, when > 0, replaces the static app_data_budget_gb with a
	// governor-supplied byte budget derived from live free-disk sensing. 0 means
	// "no override" — the static config is authoritative (default behaviour).
	budgetOverride atomic.Int64
}

// SetAppDataBudgetBytes installs (b > 0) or clears (b <= 0) a dynamic persistent
// -data budget supplied by the resource governor. The static app_data_budget_gb,
// when set, is a hard ceiling: the governor may only lower the budget, never
// raise it past the configured maximum. Safe to call concurrently with evaluate.
func (c *PingHistoryRetentionController) SetAppDataBudgetBytes(b int64) {
	if b < 0 {
		b = 0
	}
	if ceil := int64(c.cfg.AppDataBudgetGB) * bytesPerGiB; ceil > 0 && b > ceil {
		b = ceil
	}
	c.budgetOverride.Store(b)
}

// resolvedAppDataBudgetBytes returns the governor override when set, else the
// static app_data_budget_gb converted to bytes.
func (c *PingHistoryRetentionController) resolvedAppDataBudgetBytes() int64 {
	if override := c.budgetOverride.Load(); override > 0 {
		return override
	}
	return int64(c.cfg.AppDataBudgetGB) * bytesPerGiB
}

// HistoryWritePaused reports whether the storage-budget guard is currently
// pausing raw ping_history inserts. The scheduler consults this before each
// flush; Prometheus metrics and live status updates are unaffected.
func (c *PingHistoryRetentionController) HistoryWritePaused() bool {
	return c.paused.Load()
}

func StartPingHistoryRetention(
	ctx context.Context,
	workers *sync.WaitGroup,
	store pingHistoryRetentionStore,
	cfg config.RollupConfig,
	snapshotFn ProbeRateSnapshotFunc,
) *PingHistoryRetentionController {
	controller := &PingHistoryRetentionController{
		store:      store,
		cfg:        cfg,
		snapshotFn: snapshotFn,
	}
	controller.lastDays.Store(-1)

	if cfg.PingHistoryRetentionDays <= 0 {
		return controller
	}

	workers.Add(1)
	go func() {
		defer workers.Done()
		controller.run(ctx, pingHistoryRetentionCheckInterval)
	}()
	return controller
}

func (c *PingHistoryRetentionController) RetentionStatus() RetentionStatus {
	if current := c.status.Load(); current != nil {
		return *current
	}
	return retentionStatusWithBudget(c.cfg, c.resolvedAppDataBudgetBytes())
}

func (c *PingHistoryRetentionController) run(ctx context.Context, interval time.Duration) {
	c.evaluate(ctx)

	startupTimer := time.NewTimer(pingHistoryStartupRecheckDelay)
	select {
	case <-ctx.Done():
		startupTimer.Stop()
		return
	case <-startupTimer.C:
		c.evaluate(ctx)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.evaluate(ctx)
		}
	}
}

func (c *PingHistoryRetentionController) evaluate(ctx context.Context) {
	// Ensure the current and next weekly partitions exist independently of
	// whether the rollup job (rollup.enable) is running — otherwise, with
	// rollups disabled, this is the only periodic path left that can create
	// partitions past the ones made once at boot, and raw inserts start
	// failing silently once uptime crosses the next Sunday-week boundary
	// (Israel's calendar convention - see domain.StartOfSundayWeek).
	if err := c.store.EnsureCurrentAndNextPartitions(ctx); err != nil {
		if ctx.Err() == nil {
			log.Printf("retention: failed to ensure ping_history partitions: %v", err)
		}
	}

	stats, err := c.store.GetStorageStats(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("retention: failed to inspect storage before cleanup: %v", err)
		}
		return
	}

	snapshot := ProbeRateSnapshot{}
	if c.snapshotFn != nil {
		snapshot = c.snapshotFn()
	}
	status := computeRetentionStatusWithBudget(c.cfg, snapshot, stats, time.Now(), c.resolvedAppDataBudgetBytes())

	if err := c.store.DropPartitionsOlderThanDays(ctx, status.EffectiveRetentionDays); err != nil {
		if ctx.Err() == nil {
			log.Printf("retention: failed to drop old ping_history partitions: %v", err)
		}
		return
	}

	previousDays := int(c.lastDays.Swap(int64(status.EffectiveRetentionDays)))
	if previousDays != status.EffectiveRetentionDays {
		if status.Enabled {
			log.Printf(
				"retention: effective raw-history retention=%d days (configured=%d, projected_daily=%.2f GiB, projected_history=%.2f GiB, history_budget=%.2f GiB)",
				status.EffectiveRetentionDays,
				status.ConfiguredRetentionDays,
				float64(status.ProjectedDailyBytes)/float64(bytesPerGiB),
				float64(status.ProjectedPingHistoryBytes)/float64(bytesPerGiB),
				float64(status.PingHistoryBudgetBytes)/float64(bytesPerGiB),
			)
		} else {
			log.Printf(
				"retention: ping_history partition cleanup complete (retention=%d days, storage budget disabled)",
				status.EffectiveRetentionDays,
			)
		}
	}
	if status.MinimumCannotFit {
		log.Printf(
			"retention: WARNING: minimum %d-day history plus weekly partition slack is projected above the %.2f GiB history budget; dropping to hard floor of %d day(s) and pausing writes as needed — increase app_data_budget_gb or reduce probe write rate",
			status.MinimumRetentionDays,
			float64(status.PingHistoryBudgetBytes)/float64(bytesPerGiB),
			c.cfg.PingHistoryHardFloorDays,
		)
	}

	// Re-measure after reclaiming space, then drive the hard write-pause valve.
	// This is the guarantee weekly-partition granularity cannot provide on its
	// own: when even the un-droppable newest partition fills the budget, raw
	// inserts pause (live status + Prometheus continue) until partitions expire.
	wasPaused := c.paused.Load()
	nowPaused := false
	if status.Enabled && status.PingHistoryBudgetBytes > 0 {
		historyBytes := stats.PingHistoryBytes
		if fresh, ferr := c.store.GetStorageStats(ctx); ferr == nil {
			historyBytes = fresh.PingHistoryBytes
			status.PingHistoryBytes = fresh.PingHistoryBytes
		}
		nowPaused = decideHistoryWritePause(
			wasPaused, historyBytes, status.PingHistoryBudgetBytes, c.cfg.PingHistoryPauseThresholdPct,
		)
	}
	c.paused.Store(nowPaused)
	status.HistoryWritePaused = nowPaused
	if nowPaused != wasPaused {
		if nowPaused {
			log.Printf(
				"retention: WARNING: raw ping_history writes PAUSED — history %.2f GiB reached %d%% of the %.2f GiB budget; inserts resume after old partitions expire (live status and Prometheus unaffected)",
				float64(status.PingHistoryBytes)/float64(bytesPerGiB),
				c.cfg.PingHistoryPauseThresholdPct,
				float64(status.PingHistoryBudgetBytes)/float64(bytesPerGiB),
			)
		} else {
			log.Printf(
				"retention: raw ping_history writes RESUMED — history %.2f GiB back within the %.2f GiB budget",
				float64(status.PingHistoryBytes)/float64(bytesPerGiB),
				float64(status.PingHistoryBudgetBytes)/float64(bytesPerGiB),
			)
		}
	}

	c.status.Store(&status)
	updateRetentionMetrics(status)
}

// decideHistoryWritePause applies hysteresis around the byte budget: pause raw
// inserts at >= pausePct% of the history budget, resume once usage drops a
// margin below it. A pure function for testability.
func decideHistoryWritePause(currentlyPaused bool, historyBytes, budgetBytes int64, pausePct int) bool {
	if budgetBytes <= 0 || pausePct <= 0 {
		return false
	}
	pauseAt := budgetBytes * int64(pausePct) / 100
	if currentlyPaused {
		resumePct := pausePct - pingHistoryResumeMarginPct
		if resumePct < 1 {
			resumePct = 1
		}
		resumeBelow := budgetBytes * int64(resumePct) / 100
		return historyBytes >= resumeBelow
	}
	return historyBytes >= pauseAt
}

// computeRetentionStatus resolves the app-data budget from the static config.
// It is the 4-arg form used throughout the tests; production code that may carry
// a governor override calls computeRetentionStatusWithBudget directly.
func computeRetentionStatus(
	cfg config.RollupConfig,
	snapshot ProbeRateSnapshot,
	stats db.StorageStats,
	now time.Time,
) RetentionStatus {
	return computeRetentionStatusWithBudget(cfg, snapshot, stats, now, int64(cfg.AppDataBudgetGB)*bytesPerGiB)
}

func computeRetentionStatusWithBudget(
	cfg config.RollupConfig,
	snapshot ProbeRateSnapshot,
	stats db.StorageStats,
	now time.Time,
	appDataBudgetBytes int64,
) RetentionStatus {
	status := retentionStatusWithBudget(cfg, appDataBudgetBytes)
	status.DatabaseBytes = stats.DatabaseBytes
	status.PingHistoryBytes = stats.PingHistoryBytes

	// Dynamic reserve: the budget set aside for non-ping_history data is the
	// LARGER of the configured reserve and the actual non-history footprint, so
	// growth in other tables (rollups, logs, WAL) correctly shrinks the raw
	// history budget instead of silently pushing total usage past the app budget.
	nonHistory := stats.DatabaseBytes - stats.PingHistoryBytes
	if nonHistory < 0 {
		nonHistory = 0
	}
	status.NonHistoryBytes = nonHistory
	if status.AppDataBudgetBytes > 0 {
		reserve := status.NonHistoryReserveBytes
		if nonHistory > reserve {
			reserve = nonHistory
		}
		status.NonHistoryReserveBytes = reserve
		historyBudget := status.AppDataBudgetBytes - reserve
		if historyBudget < 0 {
			historyBudget = 0
		}
		status.PingHistoryBudgetBytes = historyBudget
	}

	status.ProjectedRowsPerDay = projectedRowsPerDay(snapshot)
	schedulerProjectedDailyBytes := int64(math.Ceil(
		status.ProjectedRowsPerDay * float64(cfg.PingHistoryEstimatedRowBytes),
	))
	observedDailyBytes := observedHistoryBytesPerDay(stats, now)
	status.ProjectedDailyBytes = maxInt64(schedulerProjectedDailyBytes, observedDailyBytes)
	evaluatedAt := now
	status.LastEvaluatedAt = &evaluatedAt

	// Compute thinning factor once — used in both return paths below.
	thinFactor := thinningReductionFactor(snapshot, cfg.PingHistoryThinBucketMinutes)
	status.ThinningFactor = thinFactor

	budget := status.PingHistoryBudgetBytes

	// Budget disabled, nothing being written, or non-history has already consumed
	// the entire app budget: keep configured retention, but drop straight to the
	// hard floor when no history budget remains at all (writes will pause).
	if !status.Enabled || status.ProjectedDailyBytes <= 0 || budget <= 0 {
		if status.Enabled && budget <= 0 {
			status.EffectiveRetentionDays = cfg.PingHistoryHardFloorDays
			status.MinimumCannotFit = true
		}
		status.ProjectedPingHistoryBytes = projectedRetainedBytes(
			status.ProjectedDailyBytes, status.EffectiveRetentionDays,
		)
		status.ProjectedAppDataBytes = status.NonHistoryReserveBytes + status.ProjectedPingHistoryBytes
		status.AtBudget = budget > 0 &&
			(status.PingHistoryBytes >= budget || status.ProjectedPingHistoryBytes >= budget)
		status.ProjectedPingHistoryBytesAfterThinning = projectedBytesWithThinning(
			status.ProjectedDailyBytes, status.EffectiveRetentionDays,
			cfg.PingHistoryThinAfterHours, thinFactor,
		)
		status.ProjectedAppDataBytesAfterThinning = status.NonHistoryReserveBytes + status.ProjectedPingHistoryBytesAfterThinning
		return status
	}

	daily := status.ProjectedDailyBytes
	maxCoveredDays := int(budget / daily)
	effectiveDays := weeklyFloor(maxCoveredDays - retentionPartitionSlackDays)

	// Prefer the soft minimum only when it actually fits the budget; otherwise
	// the budget is authoritative and retention drops below the soft minimum
	// down to the hard floor (the previous behaviour kept the soft minimum and
	// let on-disk usage exceed the budget).
	if effectiveDays < status.MinimumRetentionDays &&
		projectedRetainedBytes(daily, status.MinimumRetentionDays) <= budget {
		effectiveDays = status.MinimumRetentionDays
	}
	if effectiveDays > status.ConfiguredRetentionDays {
		effectiveDays = status.ConfiguredRetentionDays
	}
	if effectiveDays < cfg.PingHistoryHardFloorDays {
		effectiveDays = cfg.PingHistoryHardFloorDays
	}
	status.EffectiveRetentionDays = effectiveDays

	status.ProjectedPingHistoryBytes = projectedRetainedBytes(daily, effectiveDays)
	status.ProjectedAppDataBytes = status.NonHistoryReserveBytes + status.ProjectedPingHistoryBytes
	status.MinimumCannotFit = projectedRetainedBytes(daily, status.MinimumRetentionDays) > budget
	status.AtBudget =
		status.PingHistoryBytes >= budget || status.ProjectedPingHistoryBytes >= budget
	status.ProjectedPingHistoryBytesAfterThinning = projectedBytesWithThinning(
		daily, effectiveDays, cfg.PingHistoryThinAfterHours, thinFactor,
	)
	status.ProjectedAppDataBytesAfterThinning = status.NonHistoryReserveBytes + status.ProjectedPingHistoryBytesAfterThinning
	return status
}

func retentionStatusWithoutStats(cfg config.RollupConfig) RetentionStatus {
	return retentionStatusWithBudget(cfg, int64(cfg.AppDataBudgetGB)*bytesPerGiB)
}

// retentionStatusWithBudget builds the baseline status from a resolved app-data
// byte budget (governor override or static). appBudget <= 0 disables the guard.
func retentionStatusWithBudget(cfg config.RollupConfig, appBudget int64) RetentionStatus {
	if appBudget < 0 {
		appBudget = 0
	}
	reserve := int64(cfg.NonHistoryReserveGB) * bytesPerGiB
	historyBudget := appBudget - reserve
	if historyBudget < 0 {
		historyBudget = 0
	}
	return RetentionStatus{
		Enabled:                 appBudget > 0,
		AppDataBudgetBytes:      appBudget,
		NonHistoryReserveBytes:  reserve,
		PingHistoryBudgetBytes:  historyBudget,
		ConfiguredRetentionDays: cfg.PingHistoryRetentionDays,
		EffectiveRetentionDays:  cfg.PingHistoryRetentionDays,
		MinimumRetentionDays:    cfg.PingHistoryMinRetentionDays,
		DownThinAfterHours:      cfg.PingHistoryDownThinAfterHours,
		ThinAfterHours:          cfg.PingHistoryThinAfterHours,
		ThinBucketMinutes:       cfg.PingHistoryThinBucketMinutes,
	}
}

func projectedRowsPerDay(snapshot ProbeRateSnapshot) float64 {
	if snapshot.TargetCount <= 0 {
		return 0
	}
	upSeconds := positiveOr(snapshot.UpSeconds, 1)
	flickSeconds := positiveOr(snapshot.FlickeringSeconds, upSeconds)
	downMin := positiveOr(snapshot.DownMinSeconds, upSeconds)
	downMax := positiveOr(snapshot.DownMaxSeconds, downMin)
	downMean := float64(downMin+downMax) / 2
	classified := snapshot.UpCount + snapshot.FlickeringCount + snapshot.DownCount
	unclassified := snapshot.TargetCount - classified
	if unclassified < 0 {
		unclassified = 0
	}

	return float64(snapshot.UpCount+unclassified)*86400/float64(upSeconds) +
		float64(snapshot.FlickeringCount)*86400/float64(flickSeconds) +
		float64(snapshot.DownCount)*86400/downMean
}

func projectedRetainedBytes(dailyBytes int64, retentionDays int) int64 {
	if dailyBytes <= 0 {
		return 0
	}
	return dailyBytes * int64(retentionDays+retentionPartitionSlackDays)
}

func observedHistoryBytesPerDay(stats db.StorageStats, now time.Time) int64 {
	if stats.PingHistoryBytes <= 0 || stats.OldestSampleAt == nil {
		return 0
	}
	ageDays := now.Sub(*stats.OldestSampleAt).Hours() / 24
	if ageDays < 1 {
		ageDays = 1
	}
	return int64(math.Ceil(float64(stats.PingHistoryBytes) / ageDays))
}

func maxInt64(left, right int64) int64 {
	if left > right {
		return left
	}
	return right
}

func weeklyFloor(days int) int {
	if days <= 0 {
		return 0
	}
	return (days / 7) * 7
}

func positiveOr(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

// thinningReductionFactor returns the fraction of rows that survive the
// all-status thinning pass (bucket_minutes resolution) for data older than
// thin_after_hours. By the time the second pass runs, DOWN rows are already
// 1/hour from the first pass, so they are unaffected; only UP and FLICKERING
// rows are collapsed, proportional to interval_seconds / bucket_seconds.
func thinningReductionFactor(snapshot ProbeRateSnapshot, bucketMinutes int) float64 {
	if bucketMinutes <= 0 {
		return 1.0
	}
	upSec := float64(positiveOr(snapshot.UpSeconds, 30))
	flickSec := float64(positiveOr(snapshot.FlickeringSeconds, int(upSec)))
	bucketSec := float64(bucketMinutes * 60)

	unclassified := snapshot.TargetCount - (snapshot.UpCount + snapshot.FlickeringCount + snapshot.DownCount)
	if unclassified < 0 {
		unclassified = 0
	}
	upC := float64(snapshot.UpCount + unclassified)
	flickC := float64(snapshot.FlickeringCount)
	downC := float64(snapshot.DownCount)

	upRowsPerDay := 86400.0 / upSec
	flickRowsPerDay := 86400.0 / flickSec
	// DOWN is already at 1/hour from the first thinning pass; 5-min buckets
	// don't further reduce rows that are already spaced an hour apart.
	downRowsPerDay := 24.0

	rawTotal := upC*upRowsPerDay + flickC*flickRowsPerDay + downC*downRowsPerDay
	if rawTotal <= 0 {
		return 1.0
	}

	upFrac := math.Min(1.0, upSec/bucketSec)
	flickFrac := math.Min(1.0, flickSec/bucketSec)

	thinTotal := upC*upRowsPerDay*upFrac + flickC*flickRowsPerDay*flickFrac + downC*downRowsPerDay
	return thinTotal / rawTotal
}

// projectedBytesWithThinning returns the expected total ping_history bytes
// accounting for the nightly thinning passes. Data up to thinAfterHours old is
// kept at full resolution; older data is stored at the reduced thinFactor rate.
func projectedBytesWithThinning(dailyBytes int64, retentionDays int, thinAfterHours int, thinFactor float64) int64 {
	if dailyBytes <= 0 {
		return 0
	}
	totalDays := int64(retentionDays + retentionPartitionSlackDays)
	thinAfterDays := int64(thinAfterHours) / 24

	if thinAfterHours <= 0 || thinFactor >= 1.0 || thinAfterDays >= totalDays {
		return dailyBytes * totalDays
	}
	fullResBytes := dailyBytes * thinAfterDays
	thinnedDays := totalDays - thinAfterDays
	thinnedBytes := int64(math.Ceil(float64(dailyBytes) * thinFactor * float64(thinnedDays)))
	return fullResBytes + thinnedBytes
}

func updateRetentionMetrics(status RetentionStatus) {
	metrics.EffectiveRetentionDays.Set(float64(status.EffectiveRetentionDays))
	metrics.AppDataBudgetBytes.Set(float64(status.AppDataBudgetBytes))
	metrics.PingHistoryBudgetBytes.Set(float64(status.PingHistoryBudgetBytes))
	metrics.ProjectedPingHistoryBytes.Set(float64(status.ProjectedPingHistoryBytes))
	ratio := 0.0
	if status.PingHistoryBudgetBytes > 0 {
		ratio = float64(status.ProjectedPingHistoryBytes) / float64(status.PingHistoryBudgetBytes)
	}
	metrics.RetentionBudgetRatio.Set(ratio)
	if status.MinimumCannotFit {
		metrics.RetentionAtFloor.Set(1)
	} else {
		metrics.RetentionAtFloor.Set(0)
	}
	metrics.PingHistoryNonHistoryBytes.Set(float64(status.NonHistoryBytes))
	if status.HistoryWritePaused {
		metrics.PingHistoryWritePaused.Set(1)
	} else {
		metrics.PingHistoryWritePaused.Set(0)
	}
}
