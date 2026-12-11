package rollup

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

const (
	analyticsAggregationVersion = 1
	analyticsMinCoverageRatio   = 0.5
)

// analyticsEnabled returns true when the analytics path is wired to a store or
// injectable fetch function. Existing tests that set only legacy Fn fields will
// get false here and the analytics path is silently skipped.
func (j *RollupJob) analyticsEnabled() bool {
	return j.store != nil || j.fetchPingHistorySamplesFn != nil
}

// runAnalyticsForDay computes versioned hourly and daily rollups for every
// target on [dayStart, dayEnd). Errors are logged per-target; none bubble up
// so RunOnce always returns nil on analytics failures. Returns the number of
// targets that had at least one fetch/upsert error, so the caller can surface
// it in the rollup health metrics instead of always reporting success.
func (j *RollupJob) runAnalyticsForDay(
	ctx context.Context,
	dayStart, dayEnd time.Time,
	targets []domain.Target,
) int {
	if !j.analyticsEnabled() {
		return 0
	}
	caps := j.schedulerCaps()
	failedTargets := 0
	for _, t := range targets {
		if ctx.Err() != nil {
			return failedTargets
		}
		if j.computeAndUpsertAnalytics(ctx, t.ID, t.IP, dayStart, dayEnd, caps) {
			failedTargets++
		}
	}
	return failedTargets
}

// computeAndUpsertAnalytics fetches samples, runs the analytics engine, and
// upserts hourly + daily v2 rollups for one target/day. Low-coverage targets
// are skipped (not a failure — expected for sparse data); fetch/upsert errors
// are logged, counted per-stage in RollupTargetFailuresTotal, and reported via
// the returned bool so the caller can count this target as failed.
func (j *RollupJob) computeAndUpsertAnalytics(
	ctx context.Context,
	targetID int64,
	ip string,
	dayStart, dayEnd time.Time,
	caps analytics.SchedulerCaps,
) (failed bool) {
	analysisEnd := dayEnd
	intraday := false
	now := j.now().In(j.loc)
	if dayEnd.After(now) {
		analysisEnd = now
		intraday = true
	}
	if !analysisEnd.After(dayStart) {
		return false
	}

	pre, samples, err := j.fetchPingHistorySamples(ctx, targetID, dayStart, analysisEnd)
	if err != nil {
		log.Printf("analytics rollup: fetch target=%d day=%s: %v",
			targetID, dayStart.Format("2006-01-02"), err)
		metrics.RollupTargetFailuresTotal.WithLabelValues("fetch").Inc()
		return true
	}

	dailyAgg := analytics.AnalyzeWithPreSample(samples, pre, caps, dayStart, analysisEnd)

	idStr := strconv.FormatInt(targetID, 10)

	// Hourly rollups. For intraday runs, analysisEnd is "now", so only elapsed
	// hours and the current partial hour are considered. Low-coverage buckets are
	// skipped so sparse data does not appear as authoritative zeros.
	hourlyAggs := analytics.AnalyzeByHourWithPreSample(samples, pre, caps, dayStart, analysisEnd, j.loc)
	for _, ha := range hourlyAggs {
		if ctx.Err() != nil {
			return failed
		}
		if ha.CoverageRatio() < analyticsMinCoverageRatio {
			continue
		}
		hr := aggregateToHourlyRollup(targetID, ha.PeriodStart.UTC(), analyticsAggregationVersion, ha)
		if err := j.upsertHourlyRollup(ctx, hr); err != nil {
			log.Printf("analytics rollup: upsert hourly target=%d hour=%s: %v",
				targetID, ha.PeriodStart.Format(time.RFC3339), err)
			metrics.RollupTargetFailuresTotal.WithLabelValues("upsert_hourly").Inc()
			failed = true
		}
	}

	// Intraday runs are only for current-hour Grafana data. Do not write a daily
	// row or update "last completed day" gauges from an incomplete day.
	if intraday {
		return failed
	}

	if dailyAgg.CoverageRatio() < analyticsMinCoverageRatio {
		log.Printf("analytics rollup: target=%d day=%s coverage=%.3f < %.3f; skipping daily",
			targetID, dayStart.Format("2006-01-02"),
			dailyAgg.CoverageRatio(), analyticsMinCoverageRatio)
		metrics.TargetNoData.WithLabelValues(idStr, ip).Set(1)
		return failed
	}

	// Incidents and instability are computed here so they can be stored in the
	// daily rollup AND used to update the Prometheus analytics gauges.
	incidents := analytics.ExtractIncidents(samples, pre, caps, dayStart, dayEnd)
	incidentStats := analytics.SummarizeIncidents(incidents)
	instability := analytics.ScoreInstability(dailyAgg, incidentStats, analytics.DefaultWeights())

	// Daily v2 — includes incident and instability fields.
	dr := aggregateToDailyRollupV2(targetID, dayStart, analyticsAggregationVersion, dailyAgg)
	dr.IncidentCount = &incidentStats.Count
	ls := incidentStats.LongestSeconds
	dr.LongestIncidentSeconds = &ls
	it := instability.Total
	dr.InstabilityScore = &it
	cc := incidentStats.ClosedCount
	dr.ClosedIncidentCount = &cc
	cd := incidentStats.ClosedDurationSeconds
	dr.ClosedIncidentDurationSeconds = &cd
	var longestClosed float64
	for _, inc := range incidents {
		if !inc.IsOpen() && inc.DurationSeconds > longestClosed {
			longestClosed = inc.DurationSeconds
		}
	}
	dr.LongestClosedIncidentSeconds = &longestClosed
	buckets := analytics.BucketClosedDurations(incidents)
	dr.IncidentBucketUnder1m = &buckets.Under1m
	dr.IncidentBucket1To5m = &buckets.From1To5m
	dr.IncidentBucket5To15m = &buckets.From5To15m
	dr.IncidentBucket15To60m = &buckets.From15To60m
	dr.IncidentBucket60To120m = &buckets.From60To120m
	dr.IncidentBucket120To180m = &buckets.From120To180m
	dr.IncidentBucketOver180m = &buckets.Over180m
	sfu := incidentStats.StartedFromUpCount
	dr.IncidentStartCount = &sfu
	sfuDown := incidentStats.StartedFromUpDownCount
	dr.IncidentStartCountDown = &sfuDown
	sfuFlicker := incidentStats.StartedFromUpFlickeringCount
	dr.IncidentStartCountFlickering = &sfuFlicker
	if err := j.upsertDailyRollupV2(ctx, dr); err != nil {
		log.Printf("analytics rollup: upsert daily v2 target=%d day=%s: %v",
			targetID, dayStart.Format("2006-01-02"), err)
		metrics.RollupTargetFailuresTotal.WithLabelValues("upsert_daily").Inc()
		failed = true
	}

	// Hour-of-day breakdown of genuine incident starts, split by status, for
	// the outage heatmap and day/night shift comparison. Only incidents with
	// a real UP→DOWN/FLICKERING transition count; StartedAt is converted to
	// the rollup's configured timezone so hour_of_day matches the same civil
	// day/hour convention as dayStart.
	hourCounts := make(map[int]db.HourStatusCounts)
	for _, inc := range incidents {
		if !inc.StartedFromUp {
			continue
		}
		hour := inc.StartedAt.In(j.loc).Hour()
		c := hourCounts[hour]
		if inc.Status == "DOWN" {
			c.Down++
		} else {
			c.Flickering++
		}
		hourCounts[hour] = c
	}
	if err := j.upsertIncidentStartHours(ctx, targetID, dayStart, hourCounts); err != nil {
		log.Printf("analytics rollup: upsert incident start hours target=%d day=%s: %v",
			targetID, dayStart.Format("2006-01-02"), err)
		metrics.RollupTargetFailuresTotal.WithLabelValues("upsert_incident_hours").Inc()
		failed = true
	}

	// Update Prometheus analytics gauges for this target.
	// These reflect the most recently completed rollup day; they are cleared by
	// DeleteTargetMetrics when a target is removed.
	metrics.TargetNoData.WithLabelValues(idStr, ip).Set(0)
	if dailyAgg.BreachCount != nil {
		metrics.TargetLastBreachCount.WithLabelValues(idStr).Set(float64(*dailyAgg.BreachCount))
	}
	if dailyAgg.BreachDuration != nil {
		metrics.TargetLastBreachSeconds.WithLabelValues(idStr).Set(*dailyAgg.BreachDuration)
	}
	metrics.TargetLastIncidentCount.WithLabelValues(idStr).Set(float64(incidentStats.Count))
	metrics.TargetLastInstabilityScore.WithLabelValues(idStr).Set(instability.Total)
	return failed
}

// BackfillAnalytics computes versioned rollups for every day in [from, to]
// (inclusive, in the rollup location's calendar). Each target/day is an
// independent upsert — no transaction spans the whole range. Cancel ctx to
// stop; resume by restarting with a later from value.
func (j *RollupJob) BackfillAnalytics(ctx context.Context, from, to time.Time) error {
	if !j.analyticsEnabled() {
		return errors.New("analytics rollup: no store or fetch function configured")
	}
	fromStart, _ := j.dayBounds(from)
	_, toEnd := j.dayBounds(to)

	caps := j.schedulerCaps()
	for d := fromStart; d.Before(toEnd); d = d.AddDate(0, 0, 1) {
		if ctx.Err() != nil {
			return fmt.Errorf("analytics backfill cancelled at day=%s: %w",
				d.Format("2006-01-02"), ctx.Err())
		}
		dayStart, dayEnd := j.dayBounds(d)

		targets, err := j.listTargets(ctx)
		if err != nil {
			return fmt.Errorf("analytics backfill day=%s: list targets: %w",
				dayStart.Format("2006-01-02"), err)
		}

		for _, t := range targets {
			if ctx.Err() != nil {
				return fmt.Errorf("analytics backfill cancelled at day=%s target=%d: %w",
					dayStart.Format("2006-01-02"), t.ID, ctx.Err())
			}
			j.computeAndUpsertAnalytics(ctx, t.ID, t.IP, dayStart, dayEnd, caps)
		}
		log.Printf("analytics backfill: day=%s done (%d targets)", dayStart.Format("2006-01-02"), len(targets))
	}
	return nil
}

// ---------------------------------------------------------------------------
// Injectable wrappers
// ---------------------------------------------------------------------------

func (j *RollupJob) fetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error) {
	if j.fetchPingHistorySamplesFn != nil {
		return j.fetchPingHistorySamplesFn(ctx, targetID, from, to)
	}
	return j.store.FetchPingHistorySamples(ctx, targetID, from, to)
}

func (j *RollupJob) upsertHourlyRollup(ctx context.Context, r *domain.HourlyRollup) error {
	if j.upsertHourlyRollupFn != nil {
		return j.upsertHourlyRollupFn(ctx, r)
	}
	return j.store.UpsertHourlyRollup(ctx, r)
}

func (j *RollupJob) upsertDailyRollupV2(ctx context.Context, r *domain.DailyRollupV2) error {
	if j.upsertDailyRollupV2Fn != nil {
		return j.upsertDailyRollupV2Fn(ctx, r)
	}
	return j.store.UpsertDailyRollupV2(ctx, r)
}

func (j *RollupJob) upsertIncidentStartHours(ctx context.Context, targetID int64, day time.Time, hourCounts map[int]db.HourStatusCounts) error {
	if j.upsertIncidentStartHoursFn != nil {
		return j.upsertIncidentStartHoursFn(ctx, targetID, day, hourCounts)
	}
	return j.store.UpsertIncidentStartHours(ctx, targetID, day, hourCounts)
}

// schedulerCaps derives SchedulerCaps from the rollup config.
func (j *RollupJob) schedulerCaps() analytics.SchedulerCaps {
	if j.cfg == nil {
		return analytics.CapsFromConfig(0, 0, 0)
	}
	return analytics.CapsFromConfig(
		j.cfg.Ping.IntervalUpSeconds,
		j.cfg.Ping.IntervalFlickeringSeconds,
		j.cfg.Ping.IntervalDownMaxSeconds,
	)
}

// ---------------------------------------------------------------------------
// Aggregate → domain conversion
// ---------------------------------------------------------------------------

func aggregateToHourlyRollup(targetID int64, hour time.Time, version int, agg analytics.Aggregate) *domain.HourlyRollup {
	cr := agg.CoverageRatio()
	upS := agg.UpSeconds
	flickS := agg.FlickerSeconds
	downS := agg.DownSeconds
	unkS := agg.UnknownSeconds
	goodS := agg.GoodSeconds
	degS := agg.DegradedSeconds
	badS := agg.BadSeconds
	obsS := agg.ObservedSeconds
	ndS := agg.NoDataSeconds
	sc := agg.SampleCount
	return &domain.HourlyRollup{
		TargetID:                targetID,
		Hour:                    hour,
		AggregationVersion:      version,
		StatusUpSeconds:         &upS,
		StatusFlickeringSeconds: &flickS,
		StatusDownSeconds:       &downS,
		StatusUnknownSeconds:    &unkS,
		QualityGoodSeconds:      &goodS,
		QualityDegradedSeconds:  &degS,
		QualityBadSeconds:       &badS,
		ObservedSeconds:         &obsS,
		NoDataSeconds:           &ndS,
		CoverageRatio:           &cr,
		SampleCount:             &sc,
		FirstSampleAt:           agg.FirstSample,
		LastSampleAt:            agg.LastSample,
		AvgLatencyMs:            agg.AvgLatencyMs,
		P50LatencyMs:            agg.P50LatencyMs,
		P95LatencyMs:            agg.P95LatencyMs,
		MaxLatencyMs:            agg.MaxLatencyMs,
		AvgLossPct:              agg.AvgLossPct,
		MaxLossPct:              agg.MaxLossPct,
		AvgJitterMs:             agg.AvgJitterMs,
		MaxJitterMs:             agg.MaxJitterMs,
		BreachCount:             agg.BreachCount,
		BreachSeconds:           agg.BreachDuration,
	}
}

func aggregateToDailyRollupV2(targetID int64, day time.Time, version int, agg analytics.Aggregate) *domain.DailyRollupV2 {
	cr := agg.CoverageRatio()
	upS := agg.UpSeconds
	flickS := agg.FlickerSeconds
	downS := agg.DownSeconds
	unkS := agg.UnknownSeconds
	goodS := agg.GoodSeconds
	degS := agg.DegradedSeconds
	badS := agg.BadSeconds
	obsS := agg.ObservedSeconds
	ndS := agg.NoDataSeconds
	sc := agg.SampleCount
	return &domain.DailyRollupV2{
		TargetID:                targetID,
		Day:                     day,
		AggregationVersion:      &version,
		StatusUpSeconds:         &upS,
		StatusFlickeringSeconds: &flickS,
		StatusDownSeconds:       &downS,
		StatusUnknownSeconds:    &unkS,
		QualityGoodSeconds:      &goodS,
		QualityDegradedSeconds:  &degS,
		QualityBadSeconds:       &badS,
		ObservedSeconds:         &obsS,
		NoDataSeconds:           &ndS,
		CoverageRatio:           &cr,
		SampleCount:             &sc,
		FirstSampleAt:           agg.FirstSample,
		LastSampleAt:            agg.LastSample,
		P50LatencyMs:            agg.P50LatencyMs,
		P95LatencyMs:            agg.P95LatencyMs,
		MaxLatencyMs:            agg.MaxLatencyMs,
		AvgLossPct:              agg.AvgLossPct,
		MaxLossPct:              agg.MaxLossPct,
		AvgJitterMs:             agg.AvgJitterMs,
		MaxJitterMs:             agg.MaxJitterMs,
		BreachCount:             agg.BreachCount,
		BreachSeconds:           agg.BreachDuration,
	}
}
