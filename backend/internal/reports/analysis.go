package reports

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

const (
	// ReportsAggregationVersion is incremented when the analysis formula changes
	// in a way that may produce different canonical results.
	ReportsAggregationVersion = 1

	// DefaultAvailabilityTargetPct is the availability goal (percent) each address
	// is judged against when a report does not specify its own target.
	DefaultAvailabilityTargetPct = 99.0

	// DefaultWorkMemMB is the work_mem (MB) used for FetchBulkPingHistory when
	// AnalysisConfig.WorkMemMB is unset (e.g. in tests) — the 16MB floor
	// config.MustLoad enforces as the minimum viable budget.
	DefaultWorkMemMB = 16

	baselineDays             = 30
	baselineMinCoverage      = 0.30
	baselineMinSamples       = 10
	collectionGapMinCoverage = 0.50
	correlationLookahead     = 5 * time.Minute
	maxCorrelationPeers      = 200
)

// ErrPeriodNotElapsed is returned when Partial=false but PeriodEnd is in the future.
var ErrPeriodNotElapsed = errors.New("report period has not yet elapsed; use Partial=true for in-progress periods")

// Store is the subset of db.Store that the reports analysis engine requires.
type Store interface {
	FetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error)
	FetchRollupSummary(ctx context.Context, targetIDs []int64, from, to time.Time) (*db.RollupPreviewSummary, error)
	FetchPerTargetRollup(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64]db.TargetRollupMetrics, error)
	FetchBulkPingHistory(ctx context.Context, targetIDs []int64, from, to time.Time, workMemMB int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error
	// FetchDailyRollupRows returns target_daily_rollup rows used to correct
	// day-level analysis for periods where raw ping_history has since been
	// thinned — see applyDailyRollupOverlay in rollup_overlay.go.
	FetchDailyRollupRows(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64][]db.DailyRollupRow, error)
	// GetTargetIPs maps target IDs to their host/IP string so reports can show
	// human-readable addresses instead of opaque target IDs.
	GetTargetIPs(ctx context.Context, targetIDs []int64) (map[int64]string, error)
	// FetchStatusesAt returns each target's status at the most recent sample at
	// or before at, for the given target IDs (missing/no-data targets are
	// simply absent from the map). Used only for daily reports' snapshot
	// "changed from yesterday" comparison, which needs a point strictly before
	// the report's own period.
	FetchStatusesAt(ctx context.Context, targetIDs []int64, at time.Time) (map[int64]string, error)
}

// AnalysisConfig parameterises a report analysis run.
type AnalysisConfig struct {
	ReportType string

	PeriodStart time.Time
	PeriodEnd   time.Time
	// Location is the IANA timezone used for DST-safe day boundaries.
	// Nil defaults to UTC.
	Location *time.Location
	// Timezone is the IANA name echoed into ReportAnalysis.Timezone for JSON output.
	Timezone string

	// RollupLocation is the server's configured rollup timezone
	// (config.Config.Rollup.Location). When non-nil AND its zone name matches
	// Location's, per-day analysis for historical periods prefers
	// target_daily_rollup data over recomputing from raw ping_history that may
	// have since been thinned by the nightly job (rollup.thinDownHistory /
	// thinAllHistory) — see applyDailyRollupOverlay in rollup_overlay.go.
	//
	// The zone-name match is required because target_daily_rollup.day is a
	// civil date in the rollup job's own timezone; if the report is requested
	// in a different timezone, matching rollup rows to report day-buckets by
	// date alone would silently misattribute data across a timezone-offset
	// boundary. Leaving this nil (the default — e.g. analyzeTarget's
	// single-target path, and any test that doesn't set it) disables the
	// overlay entirely, preserving today's pure-raw-sample computation.
	RollupLocation *time.Location

	// Partial allows PeriodEnd to be in the future. Finalized mode (Partial=false)
	// rejects a PeriodEnd that has not elapsed.
	Partial bool

	Caps analytics.SchedulerCaps

	// Optional enrichment.
	IncludeComparison   bool // previous-period comparison
	IncludeBaseline     bool // 30-day rolling baseline
	IncludeRawSamples   bool // include raw sample records per target
	IncludeCorrelations bool // correlate incidents across targets in scope

	// AvailabilityTargetPct is the availability goal (percent) each address is
	// judged against. Zero falls back to DefaultAvailabilityTargetPct.
	AvailabilityTargetPct float64

	// WorkMemMB is the deployment-budgeted Postgres work_mem (MB) applied via
	// SET LOCAL for the FetchBulkPingHistory transaction (see
	// config.ReportConfig.WorkMemMB / config.WorkMemBudgetMB). Must be
	// positive whenever FetchBulkPingHistory will actually be called.
	WorkMemMB int

	// Scope filters applied after scope resolution.
	CriticalOnly bool // analyse only devices where IsCritical=true
	ExcludeMuted bool // skip devices where IsMuted=true

	// Now overrides time.Now() for testing. Zero uses time.Now().
	Now time.Time
}

// targetMeta aggregates device-level flags across aliases for one target.
type targetMeta struct {
	isCritical bool // any alias is critical
	isMuted    bool // all aliases are muted (effectively muted)
	aliasCount int
}

// RunAnalysis computes the canonical ReportAnalysis for the given scope and config.
// It reuses the analytics engine from Prompts 3, 7, and 8 for every computation
// so that all metric formulas are defined in exactly one place.
func RunAnalysis(ctx context.Context, store Store, scope *db.ResolvedScope, cfg AnalysisConfig) (*ReportAnalysis, error) {
	now := cfg.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.UTC
	}

	// Finalized-mode guard: reject a period that hasn't elapsed yet.
	if !cfg.Partial && now.Before(cfg.PeriodEnd) {
		return nil, ErrPeriodNotElapsed
	}

	// Build per-target aggregated metadata from device aliases.
	targetMetaMap := buildTargetMeta(scope.Devices)

	// Filter targets according to CriticalOnly / ExcludeMuted.
	filteredIDs := filterTargetIDs(scope.TargetIDs, targetMetaMap, cfg)

	// Calendar days whose 08:00/20:00 (report timezone) falls within the period —
	// drive the daily morning/evening-snapshot matrices. Same for every target.
	snapshotDays := computeSnapshotDays(cfg.PeriodStart, cfg.PeriodEnd, loc)
	eveningDays := computeEveningSnapshotDays(cfg.PeriodStart, cfg.PeriodEnd, loc)

	// A daily report's snapshot matrices hold exactly one day, so the
	// "changed" indicator needs yesterday's reading — one point strictly
	// before the period — fetched separately per snapshot hour. Weekly/
	// monthly/custom reports need no extra fetch: they judge "changed" from
	// the multiple in-period days already in snapshotDays/eveningDays (see
	// the assembly loop below).
	var yesterdayMorningByTarget, yesterdayEveningByTarget map[int64]string
	if cfg.ReportType == TypeDaily {
		if len(snapshotDays) == 1 {
			at := time.Date(snapshotDays[0].Year(), snapshotDays[0].Month(), snapshotDays[0].Day(), snapshotHour, 0, 0, 0, loc).Add(-24 * time.Hour)
			yesterdayMorningByTarget, _ = store.FetchStatusesAt(ctx, filteredIDs, at)
		}
		if len(eveningDays) == 1 {
			at := time.Date(eveningDays[0].Year(), eveningDays[0].Month(), eveningDays[0].Day(), eveningSnapshotHour, 0, 0, 0, loc).Add(-24 * time.Hour)
			yesterdayEveningByTarget, _ = store.FetchStatusesAt(ctx, filteredIDs, at)
		}
	}

	// Pre-fetch comparison and baseline metrics from the fast rollup table.
	// This replaces per-target raw-sample fetches for these two enrichments.
	var compByTarget map[int64]db.TargetRollupMetrics
	if cfg.IncludeComparison {
		dur := cfg.PeriodEnd.Sub(cfg.PeriodStart)
		prevFrom := cfg.PeriodStart.Add(-dur)
		compByTarget, _ = store.FetchPerTargetRollup(ctx, filteredIDs, prevFrom, cfg.PeriodStart)
	}

	var baseByTarget map[int64]db.TargetRollupMetrics
	if cfg.IncludeBaseline {
		bFrom := cfg.PeriodStart.Add(-baselineDays * 24 * time.Hour)
		baseByTarget, _ = store.FetchPerTargetRollup(ctx, filteredIDs, bFrom, cfg.PeriodStart)
	}

	// Pre-fetch daily rollup rows for the historical-accuracy overlay (see
	// rollup_overlay.go) — only when the report's timezone matches the rollup
	// job's configured one; see AnalysisConfig.RollupLocation for why a
	// mismatch disables this entirely rather than risk misattributing data
	// across a timezone-offset boundary.
	var dailyRollupsByTarget map[int64][]db.DailyRollupRow
	if cfg.RollupLocation != nil && cfg.RollupLocation.String() == loc.String() {
		dailyRollupsByTarget, _ = store.FetchDailyRollupRows(ctx, filteredIDs, cfg.PeriodStart, cfg.PeriodEnd)
	}

	// Stream all targets' main-period samples in a single sequential scan,
	// computing analytics for each target as its rows arrive.
	visited := make(map[int64]bool, len(filteredIDs))
	targetsMap := make(map[int64]TargetAnalysis, len(filteredIDs))

	workMemMB := cfg.WorkMemMB
	if workMemMB <= 0 {
		workMemMB = DefaultWorkMemMB
	}
	if err := store.FetchBulkPingHistory(ctx, filteredIDs, cfg.PeriodStart, cfg.PeriodEnd, workMemMB,
		func(targetID int64, pre *analytics.Sample, samples []analytics.Sample) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			ta := analyzeFromSamples(targetID, targetMetaMap[targetID], pre, samples, cfg, now, loc, snapshotDays, eveningDays, rollupPtr(compByTarget, targetID), rollupPtr(baseByTarget, targetID), dailyRollupsByTarget[targetID])
			targetsMap[targetID] = *ta
			visited[targetID] = true
			return nil
		},
	); err != nil {
		return nil, fmt.Errorf("bulk ping history: %w", err)
	}

	// Targets with no rows in the period still need an entry (no-data analysis).
	for _, id := range filteredIDs {
		if !visited[id] {
			ta := analyzeFromSamples(id, targetMetaMap[id], nil, nil, cfg, now, loc, snapshotDays, eveningDays, rollupPtr(compByTarget, id), rollupPtr(baseByTarget, id), dailyRollupsByTarget[id])
			targetsMap[id] = *ta
		}
	}

	// Resolve human-readable addresses (host/IP) for every analysed target so
	// reports show addresses instead of opaque target IDs.
	ipMap, _ := store.GetTargetIPs(ctx, filteredIDs) // best-effort; falls back to ID

	targetPct := cfg.AvailabilityTargetPct
	if targetPct <= 0 {
		targetPct = DefaultAvailabilityTargetPct
	}

	// Assemble in filteredIDs order so output is stable.
	targets := make([]TargetAnalysis, 0, len(filteredIDs))
	for _, id := range filteredIDs {
		ta := targetsMap[id]
		if ip := ipMap[id]; ip != "" {
			ta.Address = ip
		}
		ta.MeetsTarget = meetsTarget(ta.Availability, targetPct)

		if cfg.ReportType == TypeDaily {
			if yesterdayMorningByTarget != nil && len(ta.MorningStatuses) == 1 {
				ta.MorningStatusChanged = statusDiffers(ta.MorningStatuses[0], yesterdayMorningByTarget[id])
			}
			if yesterdayEveningByTarget != nil && len(ta.EveningStatuses) == 1 {
				ta.EveningStatusChanged = statusDiffers(ta.EveningStatuses[0], yesterdayEveningByTarget[id])
			}
		} else {
			ta.MorningStatusChanged = anyStatusChanged(ta.MorningStatuses)
			ta.EveningStatusChanged = anyStatusChanged(ta.EveningStatuses)
		}

		targets = append(targets, ta)
	}

	// Optionally compute cross-target incident correlations.
	if cfg.IncludeCorrelations && len(targets) > 1 {
		if err := computeCorrelations(ctx, targets, scope.Devices); err != nil {
			return nil, err
		}
	}

	periodClass := ClassifyPeriod(cfg.PeriodStart, cfg.PeriodEnd, now)
	isPartial := cfg.Partial && periodClass != BucketClassComplete

	// Network-wide aggregate.
	netAgg := computeNetworkAggregate(targets)

	// Coverage summary.
	cov := computeCoverageSummary(targets)

	// Scope-level metadata.
	critCount, mutedCount := 0, 0
	for _, ta := range targets {
		if ta.IsCritical {
			critCount++
		}
		if ta.IsMuted {
			mutedCount++
		}
	}

	ra := &ReportAnalysis{
		ReportType:            cfg.ReportType,
		AggregationVersion:    ReportsAggregationVersion,
		PeriodStart:           cfg.PeriodStart,
		PeriodEnd:             cfg.PeriodEnd,
		Timezone:              cfg.Timezone,
		IsPartial:             isPartial,
		GeneratedAt:           now,
		AvailabilityTargetPct: targetPct,
		TotalTargets:          len(targets),
		CriticalTargets:       critCount,
		MutedTargets:          mutedCount,
		PeriodClass:           periodClass,
		SnapshotDays:          snapshotDays,
		EveningSnapshotDays:   eveningDays,
		NetworkAggregate:      netAgg,
		Targets:               targets,
		CoverageSummary:       cov,
	}
	if cfg.ReportType == TypeWeekly {
		wn := ReportingWeekNumber(cfg.PeriodStart.In(loc))
		ra.WeekNumber = &wn
	}
	return ra, nil
}

// meetsTarget reports whether a fractional availability [0,1] meets the percent
// target. Returns nil when availability is unknown (NO_DATA, availability < 0).
func meetsTarget(availability, targetPct float64) *bool {
	if availability < 0 {
		return nil
	}
	v := availability*100 >= targetPct
	return &v
}

// ---------------------------------------------------------------------------
// Per-target analysis
// ---------------------------------------------------------------------------

// analyzeFromSamples computes a TargetAnalysis from pre-fetched samples.
// comp and base supply pre-fetched rollup metrics for comparison and baseline
// enrichment; pass nil pointers to skip the respective enrichment. dailyRollups
// supplies this target's target_daily_rollup rows for the historical-accuracy
// overlay (see rollup_overlay.go); pass nil to disable it.
func analyzeFromSamples(
	targetID int64,
	meta targetMeta,
	pre *analytics.Sample,
	samples []analytics.Sample,
	cfg AnalysisConfig,
	now time.Time,
	loc *time.Location,
	snapshotDays []time.Time,
	eveningDays []time.Time,
	comp *db.TargetRollupMetrics,
	base *db.TargetRollupMetrics,
	dailyRollups []db.DailyRollupRow,
) *TargetAnalysis {
	caps := cfg.Caps
	agg := analytics.AnalyzeWithPreSample(samples, pre, caps, cfg.PeriodStart, cfg.PeriodEnd)
	// Day reports break down by clock hour; week/month/custom break down by day.
	var dayAggs []analytics.Aggregate
	if cfg.ReportType == TypeDaily {
		dayAggs = analytics.AnalyzeByHourWithPreSample(samples, pre, caps, cfg.PeriodStart, cfg.PeriodEnd, loc)
	} else {
		dayAggs = analytics.AnalyzeByDayWithPreSample(samples, pre, caps, cfg.PeriodStart, cfg.PeriodEnd, loc)

		// Historical-accuracy overlay: raw ping_history for periods older than
		// the thinning cutoffs undercounts DOWN time (see rollup_overlay.go).
		// When rollup data shows better coverage for a day, prefer it — and
		// re-derive the period-level headline totals from the (corrected) days
		// so the target-level numbers stay internally consistent with Days[].
		// Only the summed fields are replaced; latency/loss/jitter percentiles
		// keep coming from the original whole-period raw-sample aggregate,
		// since neither rollups nor a day-sum can reconstruct those correctly.
		var overridden bool
		dayAggs, overridden = applyDailyRollupOverlay(dayAggs, dailyRollups)
		if overridden {
			corrected := sumDayAggregates(dayAggs, cfg.PeriodStart, cfg.PeriodEnd)
			corrected.FirstSample = agg.FirstSample
			corrected.LastSample = agg.LastSample
			corrected.AvgLatencyMs = agg.AvgLatencyMs
			corrected.P50LatencyMs = agg.P50LatencyMs
			corrected.P95LatencyMs = agg.P95LatencyMs
			corrected.MaxLatencyMs = agg.MaxLatencyMs
			corrected.AvgLossPct = agg.AvgLossPct
			corrected.MaxLossPct = agg.MaxLossPct
			corrected.AvgJitterMs = agg.AvgJitterMs
			corrected.MaxJitterMs = agg.MaxJitterMs
			agg = corrected
		}
	}
	incidents := analytics.ExtractIncidents(samples, pre, caps, cfg.PeriodStart, cfg.PeriodEnd)
	stats := analytics.SummarizeIncidents(incidents)
	score := analytics.ScoreInstability(agg, stats, analytics.DefaultWeights())

	ta := &TargetAnalysis{
		TargetID:           targetID,
		AggregationVersion: ReportsAggregationVersion,
		IsCritical:         meta.isCritical,
		IsMuted:            meta.isMuted,

		CoverageRatio:   agg.CoverageRatio(),
		Availability:    agg.Availability(),
		UpSeconds:       agg.UpSeconds,
		DownSeconds:     agg.DownSeconds,
		FlickerSeconds:  agg.FlickerSeconds,
		UnknownSeconds:  agg.UnknownSeconds,
		ObservedSeconds: agg.ObservedSeconds,
		NoDataSeconds:   agg.NoDataSeconds,
		GoodSeconds:     agg.GoodSeconds,
		DegradedSeconds: agg.DegradedSeconds,
		BadSeconds:      agg.BadSeconds,
		SampleCount:     agg.SampleCount,

		AvgLatencyMs: agg.AvgLatencyMs,
		P50LatencyMs: agg.P50LatencyMs,
		P95LatencyMs: agg.P95LatencyMs,
		MaxLatencyMs: agg.MaxLatencyMs,

		AvgLossPct:  agg.AvgLossPct,
		MaxLossPct:  agg.MaxLossPct,
		AvgJitterMs: agg.AvgJitterMs,
		MaxJitterMs: agg.MaxJitterMs,

		BreachCount:   agg.BreachCount,
		BreachSeconds: agg.BreachDuration,

		IncidentCount:       stats.Count,
		ClosedIncidentCount: stats.ClosedCount,
		LongestIncidentSecs: stats.LongestSeconds,
		TotalIncidentSecs:   stats.TotalSeconds,
		MTTR:                stats.MTTR,
		HasOpenIncident:     stats.OpenIncident != nil,

		InstabilityTotal:      score.Total,
		InstabilityTransition: score.TransitionScore,
		InstabilityDown:       score.DownScore,
		InstabilityFlicker:    score.FlickerScore,
		InstabilityDegraded:   score.DegradedScore,
		InstabilityLowCov:     score.LowCovScore,

		BaselineStatus: string(domain.BaselineStatusInsufficient),

		Days:            buildDayResults(dayAggs, incidents, now),
		MorningStatuses: computeMorningStatuses(pre, samples, snapshotDays, snapshotFreshness(caps)),
		EveningStatuses: computeEveningStatuses(pre, samples, eveningDays, snapshotFreshness(caps)),
		Incidents:       toIncidentRecords(incidents),
	}

	if cfg.IncludeRawSamples {
		ta.RawSamples = toRawSamples(samples)
	}

	if cfg.IncludeComparison && comp != nil {
		fillComparisonFromRollup(ta, comp, cfg.PeriodStart, cfg.PeriodEnd, agg.Availability())
	}
	if cfg.IncludeBaseline && base != nil {
		fillBaselineFromRollup(ta, base, agg.Availability())
	}

	return ta
}

// analyzeTarget fetches raw samples for a single target and delegates to analyzeFromSamples.
// Used by code paths that still need per-target fetching (e.g. tests, analytics API).
func analyzeTarget(
	ctx context.Context,
	store Store,
	targetID int64,
	meta targetMeta,
	cfg AnalysisConfig,
	now time.Time,
	loc *time.Location,
) (*TargetAnalysis, error) {
	pre, samples, err := store.FetchPingHistorySamples(ctx, targetID, cfg.PeriodStart, cfg.PeriodEnd)
	if err != nil {
		return nil, err
	}
	snapshotDays := computeSnapshotDays(cfg.PeriodStart, cfg.PeriodEnd, loc)
	eveningDays := computeEveningSnapshotDays(cfg.PeriodStart, cfg.PeriodEnd, loc)
	return analyzeFromSamples(targetID, meta, pre, samples, cfg, now, loc, snapshotDays, eveningDays, nil, nil, nil), nil
}

// ---------------------------------------------------------------------------
// Daily 08:00 / 20:00 snapshots
// ---------------------------------------------------------------------------

// snapshotHour is the local hour (08:00) captured for the daily morning status
// snapshot. eveningSnapshotHour (20:00) mirrors it for the evening snapshot.
const (
	snapshotHour        = 8
	eveningSnapshotHour = 20
)

// computeSnapshotDays returns each calendar day (midnight in loc) whose 08:00
// local time falls within [periodStart, periodEnd]. The returned days drive both
// ReportAnalysis.SnapshotDays and every target's MorningStatuses (aligned by index).
func computeSnapshotDays(periodStart, periodEnd time.Time, loc *time.Location) []time.Time {
	return computeSnapshotDaysAtHour(periodStart, periodEnd, loc, snapshotHour)
}

// computeEveningSnapshotDays mirrors computeSnapshotDays for 20:00. Computed
// separately from computeSnapshotDays (not just reused) because a period that
// starts or ends mid-day can include one hour's day but not the other's.
func computeEveningSnapshotDays(periodStart, periodEnd time.Time, loc *time.Location) []time.Time {
	return computeSnapshotDaysAtHour(periodStart, periodEnd, loc, eveningSnapshotHour)
}

// computeSnapshotDaysAtHour returns each calendar day (midnight in loc) whose
// local clock hour falls within [periodStart, periodEnd].
func computeSnapshotDaysAtHour(periodStart, periodEnd time.Time, loc *time.Location, hour int) []time.Time {
	if loc == nil {
		loc = time.UTC
	}
	startLocal := periodStart.In(loc)
	day := time.Date(startLocal.Year(), startLocal.Month(), startLocal.Day(), 0, 0, 0, 0, loc)
	var days []time.Time
	for i := 0; i < 400; i++ { // safety cap (>1 year of daily buckets)
		snapAt := time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, loc)
		if snapAt.After(periodEnd) {
			break
		}
		if !snapAt.Before(periodStart) {
			days = append(days, day)
		}
		day = day.AddDate(0, 0, 1)
	}
	return days
}

// snapshotFreshness is the maximum age a sample may have, relative to the
// snapshot hour, to be trusted as the status at that hour. Beyond it we treat
// the snapshot as "no data" rather than reporting a stale status. Derived
// from the longest expected probe gap (down-state cap) with a 5-minute floor.
func snapshotFreshness(caps analytics.SchedulerCaps) time.Duration {
	secs := 3 * caps.MaxDownSeconds
	if floor := 300.0; secs < floor {
		secs = floor
	}
	return time.Duration(secs * float64(time.Second))
}

// computeMorningStatuses returns, for each day in days, the target's status at
// 08:00 (the day's snapshot time). computeEveningStatuses mirrors it for 20:00.
// Both use the most recent sample at or before the snapshot time (including
// pre, the sample just before the period). A status older than freshness, or
// no sample at all, yields "" (no data). samples must be ascending by time
// (FetchBulkPingHistory guarantees this).
func computeMorningStatuses(pre *analytics.Sample, samples []analytics.Sample, days []time.Time, freshness time.Duration) []string {
	return computeStatusesAtHour(pre, samples, days, snapshotHour, freshness)
}

func computeEveningStatuses(pre *analytics.Sample, samples []analytics.Sample, days []time.Time, freshness time.Duration) []string {
	return computeStatusesAtHour(pre, samples, days, eveningSnapshotHour, freshness)
}

func computeStatusesAtHour(pre *analytics.Sample, samples []analytics.Sample, days []time.Time, hour int, freshness time.Duration) []string {
	if len(days) == 0 {
		return nil
	}
	out := make([]string, len(days))
	var last *analytics.Sample
	if pre != nil {
		last = pre
	}
	idx := 0
	for i, day := range days {
		target := time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, day.Location())
		for idx < len(samples) && !samples[idx].At.After(target) {
			s := samples[idx]
			last = &s
			idx++
		}
		if last == nil || target.Sub(last.At) > freshness {
			out[i] = "" // no monitoring data near the snapshot hour
			continue
		}
		out[i] = last.Status
	}
	return out
}

// anyStatusChanged reports whether statuses (a snapshot-hour series, "" meaning
// no data) contains at least two distinct non-empty values — i.e. the target's
// status at that hour differed on at least one day vs. another within the
// series. Returns nil when there are fewer than two non-empty readings to
// compare, matching how the rest of the report treats insufficient data.
func anyStatusChanged(statuses []string) *bool {
	nonEmpty := 0
	var first string
	changed := false
	for _, s := range statuses {
		if s == "" {
			continue
		}
		nonEmpty++
		if nonEmpty == 1 {
			first = s
			continue
		}
		if s != first {
			changed = true
		}
	}
	if nonEmpty < 2 {
		return nil
	}
	return &changed
}

// statusDiffers compares two single point-in-time statuses ("" meaning no
// data) and reports whether they differ, or nil if either side is missing.
func statusDiffers(a, b string) *bool {
	if a == "" || b == "" {
		return nil
	}
	v := a != b
	return &v
}

// ---------------------------------------------------------------------------
// Day-result builder
// ---------------------------------------------------------------------------

func buildDayResults(
	dayAggs []analytics.Aggregate,
	incidents []analytics.RawIncident,
	now time.Time,
) []DayResult {
	days := make([]DayResult, 0, len(dayAggs))
	for _, da := range dayAggs {
		base := ClassifyBucket(da.PeriodStart, da.PeriodEnd, now)
		class := UpgradeBucketClass(base, da.SampleCount, da.CoverageRatio(), collectionGapMinCoverage)

		dr := DayResult{
			Day:             da.PeriodStart,
			Class:           class,
			CoverageRatio:   da.CoverageRatio(),
			Availability:    da.Availability(),
			UpSeconds:       da.UpSeconds,
			DownSeconds:     da.DownSeconds,
			FlickerSeconds:  da.FlickerSeconds,
			UnknownSeconds:  da.UnknownSeconds,
			ObservedSeconds: da.ObservedSeconds,
			NoDataSeconds:   da.NoDataSeconds,
			GoodSeconds:     da.GoodSeconds,
			DegradedSeconds: da.DegradedSeconds,
			BadSeconds:      da.BadSeconds,
			BreachCount:     da.BreachCount,
			BreachSeconds:   da.BreachDuration,
		}

		// Attach incidents that started within this day's window.
		for _, inc := range incidents {
			if !inc.StartedAt.Before(da.PeriodStart) && inc.StartedAt.Before(da.PeriodEnd) {
				dr.Incidents = append(dr.Incidents, toIncidentRecord(inc))
			}
		}

		days = append(days, dr)
	}
	return days
}

// ---------------------------------------------------------------------------
// Comparison and baseline — computed from pre-fetched rollup metrics
// ---------------------------------------------------------------------------

func fillComparisonFromRollup(ta *TargetAnalysis, m *db.TargetRollupMetrics, from, to time.Time, curAvail float64) {
	if m == nil || m.Availability < 0 {
		return
	}
	dur := to.Sub(from)
	prevFrom := from.Add(-dur)
	ta.PrevPeriodFrom = &prevFrom
	ta.PrevPeriodTo = &from
	prevAvail := m.Availability
	ta.PrevAvailability = &prevAvail
	if curAvail >= 0 {
		delta := (curAvail - prevAvail) * 100
		ta.AvailDeltaPct = &delta
	}
}

func fillBaselineFromRollup(ta *TargetAnalysis, m *db.TargetRollupMetrics, curAvail float64) {
	if m == nil || m.CoverageRatio < baselineMinCoverage || m.SampleCount < baselineMinSamples {
		ta.BaselineStatus = string(domain.BaselineStatusInsufficient)
		return
	}
	bAvail := m.Availability
	if bAvail < 0 || curAvail < 0 {
		ta.BaselineStatus = string(domain.BaselineStatusInsufficient)
		return
	}
	bPct := bAvail * 100
	cPct := curAvail * 100
	delta := cPct - bPct
	var status domain.BaselineStatus
	switch {
	case delta < -5:
		status = domain.BaselineStatusDegraded
	case delta > 5:
		status = domain.BaselineStatusImproved
	default:
		status = domain.BaselineStatusNormal
	}
	ta.BaselineStatus = string(status)
	ta.BaselineAvailPct = &bPct
	ta.CurrentAvailPct = &cPct
	ta.BaselineDeltaPct = &delta
}

// ---------------------------------------------------------------------------
// Cross-target correlation (Prompt 7) — temporal + panel/dashboard evidence
// ---------------------------------------------------------------------------

type peerIncident struct {
	targetID int64
	panelID  int64
	dashID   int64
	start    time.Time
}

// computeCorrelations populates TargetAnalysis.Correlations for each target
// using concurrent incidents across other visible targets in the scope.
func computeCorrelations(ctx context.Context, targets []TargetAnalysis, devices []db.ScopeDevice) error {
	// Build a lookup: targetID → first device alias (for PanelID/DashboardID).
	devByTarget := map[int64]db.ScopeDevice{}
	for _, d := range devices {
		if _, ok := devByTarget[d.TargetID]; !ok {
			devByTarget[d.TargetID] = d
		}
	}

	// Build all peer incident contexts indexed by target.
	var allPeerIncidents []peerIncident
	for _, ta := range targets {
		dev := devByTarget[ta.TargetID]
		for _, inc := range ta.Incidents {
			allPeerIncidents = append(allPeerIncidents, peerIncident{
				targetID: ta.TargetID,
				panelID:  dev.PanelID,
				dashID:   dev.DashboardID,
				start:    inc.StartedAt,
			})
		}
	}
	sort.Slice(allPeerIncidents, func(i, j int) bool {
		return allPeerIncidents[i].start.Before(allPeerIncidents[j].start)
	})

	for i := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		ta := &targets[i]
		dev := devByTarget[ta.TargetID]

		for _, inc := range ta.Incidents {
			if err := ctx.Err(); err != nil {
				return err
			}
			incidentCtx := analytics.IncidentContext{
				TargetID:    ta.TargetID,
				PanelID:     dev.PanelID,
				DashboardID: dev.DashboardID,
			}

			peers := correlationPeersForIncident(allPeerIncidents, ta.TargetID, inc.StartedAt)

			result := analytics.CorrelateIncident(incidentCtx, inc.StartedAt, peers, nil, 0)
			if result.Confidence <= 0 && len(result.Evidence) == 0 {
				continue
			}

			evs := make([]CorrelationEvidenceRecord, 0, len(result.Evidence))
			for _, ev := range result.Evidence {
				evs = append(evs, CorrelationEvidenceRecord{
					Kind:        string(ev.Kind),
					Description: ev.Description,
					Weight:      ev.Weight,
				})
			}
			ta.Correlations = append(ta.Correlations, IncidentCorrelation{
				IncidentStartedAt: inc.StartedAt,
				RelatedTargetIDs:  result.RelatedTargetIDs,
				Evidence:          evs,
				Confidence:        result.Confidence,
			})
		}
	}
	return nil
}

func correlationPeersForIncident(all []peerIncident, targetID int64, incidentStart time.Time) []analytics.PeerContext {
	if len(all) == 0 {
		return nil
	}

	windowStart := incidentStart.Add(-analytics.CorrelationLookbackDefault)
	windowEnd := incidentStart.Add(correlationLookahead)
	startIdx := sort.Search(len(all), func(i int) bool {
		return !all[i].start.Before(windowStart)
	})
	endIdx := sort.Search(len(all), func(i int) bool {
		return all[i].start.After(windowEnd)
	})
	if startIdx >= endIdx {
		return nil
	}

	center := sort.Search(endIdx-startIdx, func(i int) bool {
		return !all[startIdx+i].start.Before(incidentStart)
	}) + startIdx

	peers := make([]analytics.PeerContext, 0, minInt(maxCorrelationPeers, endIdx-startIdx))
	left, right := center-1, center
	for len(peers) < maxCorrelationPeers && (left >= startIdx || right < endIdx) {
		takeLeft := false
		switch {
		case left < startIdx:
			takeLeft = false
		case right >= endIdx:
			takeLeft = true
		default:
			takeLeft = absDurationReports(incidentStart.Sub(all[left].start)) <= absDurationReports(all[right].start.Sub(incidentStart))
		}

		var pi peerIncident
		if takeLeft {
			pi = all[left]
			left--
		} else {
			pi = all[right]
			right++
		}
		if pi.targetID == targetID {
			continue
		}
		peers = append(peers, analytics.PeerContext{
			TargetID:      pi.targetID,
			IncidentStart: pi.start,
			PanelID:       pi.panelID,
			DashboardID:   pi.dashID,
			IsVisible:     true, // all targets in scope are visible to the requester
		})
	}
	return peers
}

func absDurationReports(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// Network aggregate
// ---------------------------------------------------------------------------

func computeNetworkAggregate(targets []TargetAnalysis) *NetworkAggregate {
	if len(targets) == 0 {
		return nil
	}

	na := &NetworkAggregate{
		TotalTargets:    len(targets),
		MinAvailability: 1.0,
		MaxAvailability: -1.0,
	}

	var sumAvail float64
	validAvail := 0
	for _, ta := range targets {
		na.TotalIncidents += ta.IncidentCount
		na.AvgInstability += ta.InstabilityTotal
		na.TotalDownSeconds += ta.DownSeconds
		if ta.BreachCount != nil {
			na.TotalBreachCount += *ta.BreachCount
		}
		if ta.MeetsTarget != nil {
			if *ta.MeetsTarget {
				na.TargetsMeetingTarget++
			} else {
				na.TargetsBelowTarget++
				if ta.Availability > 0 {
					na.TargetsAvailableBelowTarget++
				}
			}
		}

		av := ta.Availability
		if av >= 0 {
			if av < na.MinAvailability {
				na.MinAvailability = av
			}
			if av > na.MaxAvailability {
				na.MaxAvailability = av
			}
			// Targets at exactly 0% availability (fully down the whole
			// period) are excluded from the average so one dead address
			// doesn't drag "זמינות ממוצעת %" down for the entire fleet.
			if av > 0 {
				sumAvail += av
				validAvail++
			}
		}

		if ta.IsCritical && (ta.Availability < 1.0 && ta.Availability >= 0 || ta.HasOpenIncident) {
			na.CriticalDown++
		}

		// Count dominant end-of-period status from the last day result.
		if len(ta.Days) > 0 {
			lastDay := ta.Days[len(ta.Days)-1]
			avLastDay := lastDay.Availability
			switch {
			case avLastDay == 1.0:
				na.TargetsUp++
			case avLastDay == 0:
				na.TargetsDown++
			case avLastDay > 0:
				na.TargetsFlickering++
			}
		}
	}

	if validAvail > 0 {
		na.AvgAvailability = sumAvail / float64(validAvail)
	} else {
		na.AvgAvailability = -1
		na.MinAvailability = -1
	}
	na.AvgInstability /= float64(len(targets))
	return na
}

// ---------------------------------------------------------------------------
// Coverage summary
// ---------------------------------------------------------------------------

func computeCoverageSummary(targets []TargetAnalysis) CoverageSummary {
	n := len(targets)
	if n == 0 {
		return CoverageSummary{AggregationVersion: ReportsAggregationVersion}
	}
	var sumCov float64
	minCov := 1.0
	insufficientCount := 0
	for _, ta := range targets {
		sumCov += ta.CoverageRatio
		if ta.CoverageRatio < minCov {
			minCov = ta.CoverageRatio
		}
		if ta.CoverageRatio < baselineMinCoverage {
			insufficientCount++
		}
	}
	return CoverageSummary{
		AggregationVersion:  ReportsAggregationVersion,
		TargetsWithData:     n - insufficientCount,
		TargetsInsufficient: insufficientCount,
		AvgCoverageRatio:    sumCov / float64(n),
		MinCoverageRatio:    minCov,
	}
}

// ---------------------------------------------------------------------------
// Scope filtering helpers
// ---------------------------------------------------------------------------

func buildTargetMeta(devices []db.ScopeDevice) map[int64]targetMeta {
	m := map[int64]targetMeta{}
	for _, d := range devices {
		tm := m[d.TargetID]
		tm.aliasCount++
		if d.IsCritical {
			tm.isCritical = true
		}
		// isMuted is true only when ALL aliases are muted; track via aliasCount.
		m[d.TargetID] = tm
	}
	// Second pass: IsMuted = true only when every alias is muted.
	mutedCount := map[int64]int{}
	for _, d := range devices {
		if d.IsMuted {
			mutedCount[d.TargetID]++
		}
	}
	for id, tm := range m {
		tm.isMuted = mutedCount[id] == tm.aliasCount
		m[id] = tm
	}
	return m
}

// rollupPtr returns a pointer to the target's rollup metrics, or nil when the
// target has no rollup rows for the queried window (FetchPerTargetRollup
// leaves such targets absent from the map). Callers must not substitute the
// map's zero value here — TargetRollupMetrics{} has Availability 0, which is
// indistinguishable from "genuinely 0% available" and would fabricate a
// comparison/baseline against fake data instead of skipping it.
func rollupPtr(m map[int64]db.TargetRollupMetrics, id int64) *db.TargetRollupMetrics {
	v, ok := m[id]
	if !ok {
		return nil
	}
	return &v
}

func filterTargetIDs(ids []int64, meta map[int64]targetMeta, cfg AnalysisConfig) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		tm := meta[id]
		if cfg.CriticalOnly && !tm.isCritical {
			continue
		}
		if cfg.ExcludeMuted && tm.isMuted {
			continue
		}
		out = append(out, id)
	}
	return out
}

// ---------------------------------------------------------------------------
// Type conversion helpers
// ---------------------------------------------------------------------------

func toIncidentRecord(r analytics.RawIncident) IncidentRecord {
	return IncidentRecord{
		StartedAt:       r.StartedAt,
		EndedAt:         r.EndedAt,
		Status:          r.Status,
		DurationSeconds: r.DurationSeconds,
		SampleCount:     r.SampleCount,
		IsOpen:          r.IsOpen(),
	}
}

func toIncidentRecords(raw []analytics.RawIncident) []IncidentRecord {
	if len(raw) == 0 {
		return nil
	}
	out := make([]IncidentRecord, 0, len(raw))
	for _, r := range raw {
		out = append(out, toIncidentRecord(r))
	}
	return out
}

func toRawSamples(samples []analytics.Sample) []RawSampleRecord {
	if len(samples) == 0 {
		return nil
	}
	out := make([]RawSampleRecord, 0, len(samples))
	for _, s := range samples {
		q := s.Quality
		if q == "" {
			q = "GOOD"
		}
		r := RawSampleRecord{
			At:      s.At,
			Status:  s.Status,
			Quality: q,
		}
		if s.LatencyMs != nil && *s.LatencyMs > 0 {
			r.LatencyMs = s.LatencyMs
		}
		r.LossPct = s.LossPct
		if s.JitterMs != nil {
			r.JitterMs = s.JitterMs
		}
		out = append(out, r)
	}
	return out
}
