package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

// sampleScanRow holds nullable scan destinations for one ping_history row.
// eff_* columns come from a LEFT JOIN threshold_versions (migration 054/055
// normalized them out of ping_history itself) — see pingHistorySelectCols.
type sampleScanRow struct {
	status           string
	quality          string
	latencyMs        sql.NullInt32
	lossPct          sql.NullFloat64
	jitterMs         sql.NullInt32
	checkedAt        time.Time
	thresholdVersion sql.NullInt32
	effLoss          sql.NullFloat64
	effBadLoss       sql.NullFloat64
	effJitter        sql.NullFloat64
	effBadJitter     sql.NullFloat64
	effSuccess       sql.NullFloat64
}

// toSample converts the scanned row to an analytics.Sample. A NULL
// threshold_version yields Thresholds=nil, matching the pre-normalization
// behavior. A non-NULL threshold_version whose LEFT JOIN found no matching
// threshold_versions row is a data-integrity error (a version referenced by
// ping_history with no lookup row) — surfaced as an error rather than
// silently degrading to nil, per mem-reduction-plan.md Step 4.
func (r *sampleScanRow) toSample() (analytics.Sample, error) {
	s := analytics.Sample{
		At:      r.checkedAt,
		Status:  r.status,
		Quality: r.quality,
	}
	if r.latencyMs.Valid && r.latencyMs.Int32 > 0 {
		v := int(r.latencyMs.Int32)
		s.LatencyMs = &v
	}
	if r.lossPct.Valid {
		v := r.lossPct.Float64
		s.LossPct = &v
	}
	if r.jitterMs.Valid && r.jitterMs.Int32 >= 0 {
		v := float64(r.jitterMs.Int32)
		s.JitterMs = &v
	}
	if r.thresholdVersion.Valid {
		if !r.effLoss.Valid {
			metrics.ThresholdVersionIntegrityErrorsTotal.Inc()
			return s, fmt.Errorf("ping_history integrity error: threshold_version %d has no matching threshold_versions row", r.thresholdVersion.Int32)
		}
		s.Thresholds = &analytics.Thresholds{
			LossPct:     r.effLoss.Float64,
			BadLossPct:  r.effBadLoss.Float64,
			JitterMs:    r.effJitter.Float64,
			BadJitterMs: r.effBadJitter.Float64,
			SuccessPct:  r.effSuccess.Float64,
		}
	}
	return s, nil
}

const pingHistorySelectCols = `
	ph.status,
	COALESCE(ph.quality, ''),
	ph.latency_ms,
	ph.packet_loss_pct::FLOAT8,
	ph.jitter_ms,
	ph.checked_at,
	ph.threshold_version,
	tv.eff_loss_pct::FLOAT8,
	tv.eff_bad_loss_pct::FLOAT8,
	tv.eff_jitter_ms::FLOAT8,
	tv.eff_bad_jitter_ms::FLOAT8,
	tv.eff_success_pct::FLOAT8`

const pingHistoryFromJoin = `ping_history ph LEFT JOIN threshold_versions tv ON tv.version = ph.threshold_version`

// FetchPingHistorySamples returns the sample immediately before from (for
// first-interval clipping) and all samples in [from, to) for targetID,
// ordered ascending by checked_at.
func (s *Store) FetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error) {
	pre, err := s.fetchPreRangeSample(ctx, targetID, from)
	if err != nil {
		return nil, nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT `+pingHistorySelectCols+`
		FROM `+pingHistoryFromJoin+`
		WHERE ph.target_id = $1 AND ph.checked_at >= $2 AND ph.checked_at < $3
		ORDER BY ph.checked_at ASC`,
		targetID, from, to)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch ping_history samples: %w", err)
	}
	defer rows.Close()

	var samples []analytics.Sample
	var r sampleScanRow
	for rows.Next() {
		if err := rows.Scan(
			&r.status, &r.quality, &r.latencyMs, &r.lossPct, &r.jitterMs, &r.checkedAt, &r.thresholdVersion,
			&r.effLoss, &r.effBadLoss, &r.effJitter, &r.effBadJitter, &r.effSuccess,
		); err != nil {
			return nil, nil, fmt.Errorf("scan ping_history row: %w", err)
		}
		sample, err := r.toSample()
		if err != nil {
			return nil, nil, err
		}
		samples = append(samples, sample)
	}
	return pre, samples, rows.Err()
}

func (s *Store) fetchPreRangeSample(ctx context.Context, targetID int64, before time.Time) (*analytics.Sample, error) {
	var r sampleScanRow
	err := s.pool.QueryRow(ctx, `
		SELECT `+pingHistorySelectCols+`
		FROM `+pingHistoryFromJoin+`
		WHERE ph.target_id = $1 AND ph.checked_at < $2
		ORDER BY ph.checked_at DESC
		LIMIT 1`,
		targetID, before,
	).Scan(
		&r.status, &r.quality, &r.latencyMs, &r.lossPct, &r.jitterMs, &r.checkedAt, &r.thresholdVersion,
		&r.effLoss, &r.effBadLoss, &r.effJitter, &r.effBadJitter, &r.effSuccess,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetch pre-range sample: %w", err)
	}
	sr, err := r.toSample()
	if err != nil {
		return nil, err
	}
	return &sr, nil
}

// TargetRollupMetrics holds per-target aggregated metrics from the hourly rollup,
// used as fast substitutes for raw-sample fetches in comparison/baseline computation.
type TargetRollupMetrics struct {
	Availability  float64 // fraction [0,1] or -1 if no data
	CoverageRatio float64
	SampleCount   int
}

// FetchPerTargetRollup returns aggregated availability, coverage and sample count
// per target from target_hourly_rollup for the given [from, to) window.
// Targets with no rollup rows are absent from the returned map.
func (s *Store) FetchPerTargetRollup(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64]TargetRollupMetrics, error) {
	if len(targetIDs) == 0 {
		return map[int64]TargetRollupMetrics{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT
			target_id,
			CASE WHEN sum(observed_seconds) > 0
			     THEN sum(status_up_seconds) / sum(observed_seconds)
			     ELSE -1 END,
			CASE WHEN sum(observed_seconds) + sum(no_data_seconds) > 0
			     THEN sum(observed_seconds) /
			          (sum(observed_seconds) + sum(no_data_seconds))
			     ELSE 0 END,
			COALESCE(sum(sample_count), 0)::int
		FROM target_hourly_rollup
		WHERE target_id = ANY($1) AND hour >= $2 AND hour < $3
		GROUP BY target_id`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch per-target rollup: %w", err)
	}
	defer rows.Close()

	result := make(map[int64]TargetRollupMetrics, len(targetIDs))
	for rows.Next() {
		var tid int64
		var m TargetRollupMetrics
		if err := rows.Scan(&tid, &m.Availability, &m.CoverageRatio, &m.SampleCount); err != nil {
			return nil, fmt.Errorf("scan per-target rollup: %w", err)
		}
		result[tid] = m
	}
	return result, rows.Err()
}

// DailyRollupRow is one target's target_daily_rollup row, used by report
// generation to prefer rollup-derived data over raw ping_history for
// historical periods where raw samples have since been thinned by the
// nightly job (see rollup.thinDownHistory / thinAllHistory). Rollups are
// protected from ever regressing below their best-seen coverage (see
// UpsertDailyRollupV2's coverage guard above), so they stay a reliable,
// higher-fidelity source once raw data degrades.
//
// Day is decoded from a DATE column: pgx always returns it as UTC-labeled
// midnight, but the Year/Month/Day values faithfully reflect the civil date
// originally written (in the rollup job's configured timezone) — callers
// must compare using Year()/Month()/Day(), not the wall-clock instant.
type DailyRollupRow struct {
	Day                     time.Time
	CoverageRatio           float64
	StatusUpSeconds         float64
	StatusFlickeringSeconds float64
	StatusDownSeconds       float64
	StatusUnknownSeconds    float64
	QualityGoodSeconds      float64
	QualityDegradedSeconds  float64
	QualityBadSeconds       float64
	ObservedSeconds         float64
	NoDataSeconds           float64
	SampleCount             int
	BreachCount             *int
	BreachSeconds           *float64
}

// FetchDailyRollupRows returns target_daily_rollup rows for targetIDs whose
// day falls within [from, to] plus a 1-day buffer on each side — the buffer
// lets callers correctly match rows across a timezone difference between the
// report's requested Location and the rollup job's configured Location (see
// reports.applyDailyRollupOverlay, which does the precise civil-date match).
// Targets/days with no rollup row are simply absent from the result.
func (s *Store) FetchDailyRollupRows(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64][]DailyRollupRow, error) {
	if len(targetIDs) == 0 {
		return map[int64][]DailyRollupRow{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT target_id, day,
		       COALESCE(coverage_ratio, 0),
		       COALESCE(status_up_seconds, 0), COALESCE(status_flickering_seconds, 0),
		       COALESCE(status_down_seconds, 0), COALESCE(status_unknown_seconds, 0),
		       COALESCE(quality_good_seconds, 0), COALESCE(quality_degraded_seconds, 0),
		       COALESCE(quality_bad_seconds, 0),
		       COALESCE(observed_seconds, 0), COALESCE(no_data_seconds, 0),
		       COALESCE(sample_count, 0)::int,
		       breach_count, breach_seconds
		FROM target_daily_rollup
		WHERE target_id = ANY($1)
		  AND day >= ($2::date - INTERVAL '1 day')
		  AND day <= ($3::date + INTERVAL '1 day')`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch daily rollup rows: %w", err)
	}
	defer rows.Close()

	result := make(map[int64][]DailyRollupRow)
	for rows.Next() {
		var tid int64
		var r DailyRollupRow
		if err := rows.Scan(&tid, &r.Day, &r.CoverageRatio,
			&r.StatusUpSeconds, &r.StatusFlickeringSeconds, &r.StatusDownSeconds, &r.StatusUnknownSeconds,
			&r.QualityGoodSeconds, &r.QualityDegradedSeconds, &r.QualityBadSeconds,
			&r.ObservedSeconds, &r.NoDataSeconds, &r.SampleCount,
			&r.BreachCount, &r.BreachSeconds,
		); err != nil {
			return nil, fmt.Errorf("scan daily rollup row: %w", err)
		}
		result[tid] = append(result[tid], r)
	}
	return result, rows.Err()
}

// DailyRecoveryPoint is one day's network-wide recovery-time aggregate,
// summed across targets from target_daily_rollup's closed-incident columns.
type DailyRecoveryPoint struct {
	Day                 time.Time
	ClosedIncidentCount int
	AvgRecoverySeconds  float64 // 0 when ClosedIncidentCount == 0
}

// FetchDailyRecoveryTrend returns one aggregate point per day in [from, to]
// for targetIDs, giving the network-wide average time incidents (DOWN or
// FLICKERING) took to resolve back to UP. AvgRecoverySeconds is computed as
// sum(duration)/sum(count) per day rather than averaging per-target averages,
// so it isn't skewed by targets with few incidents.
func (s *Store) FetchDailyRecoveryTrend(ctx context.Context, targetIDs []int64, from, to time.Time) ([]DailyRecoveryPoint, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT day,
		       COALESCE(sum(closed_incident_count), 0)::int,
		       COALESCE(sum(closed_incident_duration_seconds), 0)
		FROM target_daily_rollup
		WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
		GROUP BY day
		ORDER BY day`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch daily recovery trend: %w", err)
	}
	defer rows.Close()

	var out []DailyRecoveryPoint
	for rows.Next() {
		var p DailyRecoveryPoint
		var cnt int
		var dur float64
		if err := rows.Scan(&p.Day, &cnt, &dur); err != nil {
			return nil, fmt.Errorf("scan daily recovery trend: %w", err)
		}
		p.ClosedIncidentCount = cnt
		if cnt > 0 {
			p.AvgRecoverySeconds = dur / float64(cnt)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DailyStatusCounts is one day's network-wide count of genuine incident
// starts, split by status (DOWN vs FLICKERING), plus how many distinct
// targets recovered (closed at least one incident) that day. See migration
// 042 for the start columns; RecoveredCount reuses closed_incident_count
// (migration 026) — a recovery is a real DOWN/FLICKERING→UP transition
// regardless of how the incident began, so it doesn't need the
// StartedFromUp filter the start counts use.
type DailyStatusCounts struct {
	Day             time.Time
	DownCount       int
	FlickeringCount int
	RecoveredCount  int
}

// FetchDailyStatusCounts returns one point per day in [from, to] for
// targetIDs: the count of distinct targets (unique IPs) that had at least
// one genuine UP→DOWN transition that day, the same for FLICKERING, and the
// count that recovered — for a daily "השבתות / ריצודים / התאוששויות" trend.
// Uses COUNT(DISTINCT target_id) FILTER, not SUM, so a single flapping
// device that restarted several times in one day still counts once, not
// once per restart.
func (s *Store) FetchDailyStatusCounts(ctx context.Context, targetIDs []int64, from, to time.Time) ([]DailyStatusCounts, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT day,
		       COUNT(DISTINCT target_id) FILTER (WHERE incident_start_count_down > 0)::int,
		       COUNT(DISTINCT target_id) FILTER (WHERE incident_start_count_flickering > 0)::int,
		       COUNT(DISTINCT target_id) FILTER (WHERE closed_incident_count > 0)::int
		FROM target_daily_rollup
		WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
		GROUP BY day
		ORDER BY day`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch daily status counts: %w", err)
	}
	defer rows.Close()

	var out []DailyStatusCounts
	for rows.Next() {
		var d DailyStatusCounts
		if err := rows.Scan(&d.Day, &d.DownCount, &d.FlickeringCount, &d.RecoveredCount); err != nil {
			return nil, fmt.Errorf("scan daily status counts: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// OutageHeatmapCell is one (weekday, hour-of-day) bucket's count of distinct
// targets (unique IPs) that had an incident start that hour, summed across
// the matching days in [from, to] — from target_daily_incident_start_hours.
// Weekday follows Postgres EXTRACT(DOW ...): 0=Sunday .. 6=Saturday.
// hour_of_day is already the local hour in the rollup job's configured
// timezone (see migration 041), so no further timezone conversion is needed
// here — day is a plain DATE, and Postgres computes its weekday directly
// from the stored civil date.
type OutageHeatmapCell struct {
	Weekday    int
	HourOfDay  int
	StartCount int
}

// FetchOutageHeatmap buckets target_daily_incident_start_hours by (weekday,
// hour-of-day), counting each (target, day, hour) row once — one row means
// that target (unique IP) had at least one genuine UP→DOWN/FLICKERING
// transition that hour on that day. Counting rows rather than summing their
// stored start_count means a device that flapped several times within the
// same hour still counts once. A device with a recurring problem at the
// same hour on multiple days in range is counted once per day, so it
// correctly weights that cell more heavily — that's the point of a heatmap.
func (s *Store) FetchOutageHeatmap(ctx context.Context, targetIDs []int64, from, to time.Time) ([]OutageHeatmapCell, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT
			EXTRACT(DOW FROM day)::int,
			hour_of_day,
			COUNT(*)::int
		FROM target_daily_incident_start_hours
		WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
		GROUP BY 1, 2`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch outage heatmap: %w", err)
	}
	defer rows.Close()

	var out []OutageHeatmapCell
	for rows.Next() {
		var c OutageHeatmapCell
		if err := rows.Scan(&c.Weekday, &c.HourOfDay, &c.StartCount); err != nil {
			return nil, fmt.Errorf("scan outage heatmap cell: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DailyShiftTypePoint is one shift instance's (a specific day-shift or the
// night-shift starting that date) incident count.
type DailyShiftTypePoint struct {
	ShiftDate time.Time
	IsDay     bool
	Count     int
}

// FetchDailyShiftTypeComparison returns one point per shift instance (day
// and night) for each date in [from, to] — the same day/night boundaries as
// currentShiftWindow() on the frontend (day 09:00-20:59, night 21:00-08:59).
// A night shift's post-midnight hours (00:00-08:59) are attributed back to
// the date the shift *started* (21:00 the previous evening), not the
// calendar day they technically fall on — otherwise one logical night shift
// would be split across two dates.
//
// Uses COUNT(DISTINCT target_id), not COUNT(*): unlike the outage heatmap
// (where each cell is a single hour, so one row already is one target's one
// qualifying hour), a shift bucket spans 12 hours, so a device with
// incidents in several different hours of the same shift would otherwise be
// counted once per hour touched instead of once per shift.
func (s *Store) FetchDailyShiftTypeComparison(ctx context.Context, targetIDs []int64, from, to time.Time) ([]DailyShiftTypePoint, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		WITH shifted AS (
			SELECT
				target_id,
				CASE WHEN hour_of_day < 9 THEN (day - INTERVAL '1 day')::date ELSE day END AS shift_date,
				(hour_of_day >= 9 AND hour_of_day < 21) AS is_day
			FROM target_daily_incident_start_hours
			WHERE target_id = ANY($1) AND day >= $2::date AND day <= ($3::date + 1)
		)
		SELECT shift_date, is_day, COUNT(DISTINCT target_id)::int
		FROM shifted
		WHERE shift_date >= $2::date AND shift_date <= $3::date
		GROUP BY shift_date, is_day
		ORDER BY shift_date, is_day`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch daily shift type comparison: %w", err)
	}
	defer rows.Close()

	var out []DailyShiftTypePoint
	for rows.Next() {
		var p DailyShiftTypePoint
		if err := rows.Scan(&p.ShiftDate, &p.IsDay, &p.Count); err != nil {
			return nil, fmt.Errorf("scan daily shift type comparison: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpsertIncidentStartHours replaces the per-hour incident-start counts for
// one target/day. Only hours with at least one genuine UP→DOWN/FLICKERING
// transition are stored — hourCounts should omit zero entries.
// HourStatusCounts is one hour's incident-start counts, split by status.
type HourStatusCounts struct {
	Down       int
	Flickering int
}

func (s *Store) UpsertIncidentStartHours(ctx context.Context, targetID int64, day time.Time, hourCounts map[int]HourStatusCounts) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin incident start hours tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx,
		`DELETE FROM target_daily_incident_start_hours WHERE target_id = $1 AND day = $2::date`,
		targetID, day,
	); err != nil {
		return fmt.Errorf("clear incident start hours: %w", err)
	}

	for hour, c := range hourCounts {
		total := c.Down + c.Flickering
		if total <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO target_daily_incident_start_hours
			 (target_id, day, hour_of_day, start_count, start_count_down, start_count_flickering)
			 VALUES ($1, $2::date, $3, $4, $5, $6)`,
			targetID, day, hour, total, c.Down, c.Flickering,
		); err != nil {
			return fmt.Errorf("insert incident start hour: %w", err)
		}
	}

	return tx.Commit(ctx)
}

// DurationDistribution is the network-wide count of closed incidents per
// duration bucket, summed across targets and days. See migrations 038, 039.
type DurationDistribution struct {
	Under1m       int
	From1To5m     int
	From5To15m    int
	From15To60m   int
	From60To120m  int
	From120To180m int
	Over180m      int
}

// FetchDurationDistribution sums target_daily_rollup's incident duration
// buckets for targetIDs over [from, to].
func (s *Store) FetchDurationDistribution(ctx context.Context, targetIDs []int64, from, to time.Time) (DurationDistribution, error) {
	var d DurationDistribution
	if len(targetIDs) == 0 {
		return d, nil
	}
	err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(incident_bucket_under_1m), 0),
			COALESCE(SUM(incident_bucket_1_5m), 0),
			COALESCE(SUM(incident_bucket_5_15m), 0),
			COALESCE(SUM(incident_bucket_15_60m), 0),
			COALESCE(SUM(incident_bucket_60_120m), 0),
			COALESCE(SUM(incident_bucket_120_180m), 0),
			COALESCE(SUM(incident_bucket_over_180m), 0)
		FROM target_daily_rollup
		WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date`,
		targetIDs, from, to,
	).Scan(&d.Under1m, &d.From1To5m, &d.From5To15m, &d.From15To60m,
		&d.From60To120m, &d.From120To180m, &d.Over180m)
	if err != nil {
		return d, fmt.Errorf("fetch duration distribution: %w", err)
	}
	return d, nil
}

// SlowRecoveryDevice is one target's longest single recovery (the longest
// DOWN/FLICKERING period that actually closed back to UP) over a date range,
// for the "slowest to recover" leaderboard. Identified by IP — the unique
// key on targets — rather than device name, since the same target can be
// referenced by differently-named device entries across panels.
type SlowRecoveryDevice struct {
	TargetID               int64
	IP                     string
	ClosedIncidentCount    int
	LongestRecoverySeconds float64
}

// FetchSlowestRecoveryDevices ranks targetIDs by their single longest closed
// incident (target_daily_rollup's longest_closed_incident_seconds, maxed
// over [from, to]), descending — i.e. the longest a device was ever
// DOWN/FLICKERING before coming back UP in range, not an average. Targets
// with fewer than minIncidents closed incidents in the range are excluded.
func (s *Store) FetchSlowestRecoveryDevices(ctx context.Context, targetIDs []int64, from, to time.Time, minIncidents, limit int) ([]SlowRecoveryDevice, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		WITH agg AS (
			SELECT target_id,
			       SUM(closed_incident_count) AS cnt,
			       MAX(longest_closed_incident_seconds) AS longest
			FROM target_daily_rollup
			WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
			GROUP BY target_id
			HAVING SUM(closed_incident_count) >= $4
		)
		SELECT a.target_id, host(t.ip), a.cnt::int, a.longest
		FROM agg a
		JOIN targets t ON t.id = a.target_id
		ORDER BY a.longest DESC
		LIMIT $5`,
		targetIDs, from, to, minIncidents, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch slowest recovery devices: %w", err)
	}
	defer rows.Close()

	var out []SlowRecoveryDevice
	for rows.Next() {
		var d SlowRecoveryDevice
		if err := rows.Scan(&d.TargetID, &d.IP, &d.ClosedIncidentCount, &d.LongestRecoverySeconds); err != nil {
			return nil, fmt.Errorf("scan slowest recovery device: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// FetchSlowestRecoveryOverallAvgSeconds averages each qualifying target's own
// average closed-incident recovery time (not weighted by incident count, and
// not limited to a top-N leaderboard) — the mean of every target's mean
// recovery time, across every target with at least minIncidents closed
// incidents in [from, to]. Same target population and filter as
// FetchSlowestRecoveryDevices, just unlimited, for a "how does the
// leaderboard compare to everyone" reference figure.
func (s *Store) FetchSlowestRecoveryOverallAvgSeconds(ctx context.Context, targetIDs []int64, from, to time.Time, minIncidents int) (float64, error) {
	if len(targetIDs) == 0 {
		return 0, nil
	}
	var avg sql.NullFloat64
	err := s.pool.QueryRow(ctx, `
		WITH agg AS (
			SELECT target_id,
			       SUM(closed_incident_duration_seconds) / NULLIF(SUM(closed_incident_count), 0) AS avg_seconds
			FROM target_daily_rollup
			WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
			GROUP BY target_id
			HAVING SUM(closed_incident_count) >= $4
		)
		SELECT AVG(avg_seconds) FROM agg`,
		targetIDs, from, to, minIncidents,
	).Scan(&avg)
	if err != nil {
		return 0, fmt.Errorf("fetch slowest recovery overall avg: %w", err)
	}
	if !avg.Valid {
		return 0, nil
	}
	return avg.Float64, nil
}

// DashboardIncidentCount is one dashboard's incident-start count over a date
// range, for the "incidents by dashboard" breakdown.
type DashboardIncidentCount struct {
	DashboardID   int64
	DashboardName string
	IncidentCount int
}

// FetchIncidentsByDashboard counts, per dashboard, how many distinct targets
// (unique IPs) had at least one genuine UP→DOWN/FLICKERING transition over
// [from, to] — not the total number of such transitions. A target shared
// across multiple dashboards contributes to each; per-target totals are
// computed once (a CTE) before the devices→panels→dashboards join, so a
// target with multiple devices in the same dashboard isn't double-counted,
// and COUNT(DISTINCT ...) rather than SUM means a device that flapped
// several times in the window still counts once, not once per flap.
//
// Uses incident_start_count, not incident_count or closed_incident_count, so
// a "תקלה" is counted exactly when a device that was UP transitions to
// DOWN/FLICKERING:
//   - incident_count also includes incidents still open at day's end, and
//     since each day's rollup independently re-detects an ongoing outage via
//     the pre-range sample, a target that's continuously/permanently down
//     would otherwise contribute one extra "incident" per day it stays down.
//   - closed_incident_count fixes that over-counting but requires the
//     incident to have already recovered, so a device that went down and
//     simply hasn't recovered yet would contribute zero even though a real
//     up→down "תקלה" did happen.
func (s *Store) FetchIncidentsByDashboard(ctx context.Context, targetIDs []int64, from, to time.Time) ([]DashboardIncidentCount, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		WITH target_incidents AS (
			SELECT target_id, COALESCE(SUM(incident_start_count), 0) AS cnt
			FROM target_daily_rollup
			WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
			GROUP BY target_id
		),
		dashboard_targets AS (
			SELECT DISTINCT dbx.id AS dashboard_id, dbx.name AS dashboard_name, dx.target_id
			FROM devices dx
			JOIN panels px ON px.id = dx.panel_id
			JOIN dashboards dbx ON dbx.id = px.dashboard_id
			WHERE dx.target_id = ANY($1)
		)
		SELECT dt.dashboard_id, dt.dashboard_name,
		       COUNT(DISTINCT dt.target_id) FILTER (WHERE COALESCE(ti.cnt, 0) > 0)::int
		FROM dashboard_targets dt
		LEFT JOIN target_incidents ti ON ti.target_id = dt.target_id
		GROUP BY dt.dashboard_id, dt.dashboard_name
		ORDER BY 3 DESC`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch incidents by dashboard: %w", err)
	}
	defer rows.Close()

	var out []DashboardIncidentCount
	for rows.Next() {
		var d DashboardIncidentCount
		if err := rows.Scan(&d.DashboardID, &d.DashboardName, &d.IncidentCount); err != nil {
			return nil, fmt.Errorf("scan dashboard incident count: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// CriticalityStabilityGroup is one criticality group's (critical or regular)
// aggregated incident-start stats over a date range, for the "critical vs
// regular" stability comparison.
type CriticalityStabilityGroup struct {
	IsCritical            bool
	DeviceCount           int
	TotalIncidents        int
	AvgIncidentsPerDevice float64
}

// FetchStabilityByCriticality splits targetIDs into critical (at least one
// linked device has is_critical=true) and regular groups, and reports each
// group's total and per-device-average incident_start_count over [from, to].
// Per-device average is the meaningful comparison here — the two groups are
// usually very different sizes, so raw totals would just reflect group size
// rather than actual stability.
func (s *Store) FetchStabilityByCriticality(ctx context.Context, targetIDs []int64, from, to time.Time) ([]CriticalityStabilityGroup, error) {
	if len(targetIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		WITH target_criticality AS (
			SELECT target_id, bool_or(is_critical) AS is_critical
			FROM devices
			WHERE target_id = ANY($1)
			GROUP BY target_id
		),
		target_totals AS (
			SELECT target_id, COALESCE(SUM(incident_start_count), 0) AS cnt
			FROM target_daily_rollup
			WHERE target_id = ANY($1) AND day >= $2::date AND day <= $3::date
			GROUP BY target_id
		)
		SELECT
			COALESCE(tc.is_critical, false),
			COUNT(*)::int,
			COALESCE(SUM(tt.cnt), 0)::int,
			COALESCE(AVG(tt.cnt), 0)
		FROM (SELECT DISTINCT unnest($1::bigint[]) AS target_id) all_targets
		LEFT JOIN target_criticality tc ON tc.target_id = all_targets.target_id
		LEFT JOIN target_totals tt ON tt.target_id = all_targets.target_id
		GROUP BY COALESCE(tc.is_critical, false)
		ORDER BY 1 DESC`,
		targetIDs, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("fetch stability by criticality: %w", err)
	}
	defer rows.Close()

	var out []CriticalityStabilityGroup
	for rows.Next() {
		var g CriticalityStabilityGroup
		if err := rows.Scan(&g.IsCritical, &g.DeviceCount, &g.TotalIncidents, &g.AvgIncidentsPerDevice); err != nil {
			return nil, fmt.Errorf("scan stability by criticality: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// FetchBulkPingHistory performs a single sequential scan of ping_history for all
// targetIDs in [from, to), grouped in ascending target_id order.  onTarget is
// called once per target_id with its pre-range sample and all in-range samples in
// chronological order.  Targets with no rows in [from, to) are not visited.
//
// workMemMB (must be positive; callers pass the deployment-budgeted
// report.work_mem_mb — see config.WorkMemBudgetMB) is applied via SET LOCAL
// inside a transaction wrapping the whole fetch, enabling an in-memory sort
// for the ORDER BY target_id, checked_at without a connection-level setting
// that could leak back into the pool. max_parallel_workers_per_gather is also
// set to 0 in the same transaction so the work_mem budget's parallel-worker
// multiplier stays honest.
func (s *Store) FetchBulkPingHistory(
	ctx context.Context,
	targetIDs []int64,
	from, to time.Time,
	workMemMB int,
	onTarget func(targetID int64, pre *analytics.Sample, samples []analytics.Sample) error,
) error {
	if len(targetIDs) == 0 {
		return nil
	}
	if workMemMB <= 0 {
		return fmt.Errorf("bulk ping history: workMemMB must be positive, got %d", workMemMB)
	}

	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn for bulk fetch: %w", err)
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bulk fetch tx: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL work_mem = '%dMB'", workMemMB)); err != nil {
		return fmt.Errorf("set local work_mem: %w", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL max_parallel_workers_per_gather = 0"); err != nil {
		return fmt.Errorf("set local max_parallel_workers_per_gather: %w", err)
	}

	// Batch pre-range samples: one row per target (most recent before from).
	// Limit lookback to 2 weeks so partition pruning stays effective.
	preFrom := from.Add(-14 * 24 * time.Hour)
	preByTarget := make(map[int64]*analytics.Sample, len(targetIDs))
	preRows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (ph.target_id) ph.target_id, `+pingHistorySelectCols+`
		FROM `+pingHistoryFromJoin+`
		WHERE ph.target_id = ANY($1)
		  AND ph.checked_at >= $2
		  AND ph.checked_at <  $3
		ORDER BY ph.target_id, ph.checked_at DESC`,
		targetIDs, preFrom, from,
	)
	if err != nil {
		return fmt.Errorf("pre-range batch: %w", err)
	}
	for preRows.Next() {
		var tid int64
		var r sampleScanRow
		if err := preRows.Scan(&tid,
			&r.status, &r.quality, &r.latencyMs, &r.lossPct, &r.jitterMs, &r.checkedAt, &r.thresholdVersion,
			&r.effLoss, &r.effBadLoss, &r.effJitter, &r.effBadJitter, &r.effSuccess,
		); err != nil {
			preRows.Close()
			return fmt.Errorf("scan pre-range: %w", err)
		}
		sample, err := r.toSample()
		if err != nil {
			preRows.Close()
			return err
		}
		preByTarget[tid] = &sample
	}
	preRows.Close()
	if err := preRows.Err(); err != nil {
		return fmt.Errorf("pre-range rows: %w", err)
	}

	// Main period: one sequential scan, rows arrive ordered by (target_id ASC, checked_at DESC).
	// We reverse each target's slice to get chronological order before calling onTarget.
	mainRows, err := tx.Query(ctx, `
		SELECT ph.target_id, `+pingHistorySelectCols+`
		FROM `+pingHistoryFromJoin+`
		WHERE ph.target_id = ANY($1)
		  AND ph.checked_at >= $2
		  AND ph.checked_at <  $3
		ORDER BY ph.target_id, ph.checked_at DESC`,
		targetIDs, from, to,
	)
	if err != nil {
		return fmt.Errorf("bulk ping history main: %w", err)
	}
	defer mainRows.Close()

	var curTID int64 = -1
	var curSamples []analytics.Sample

	flush := func() error {
		if curTID == -1 {
			return nil
		}
		// Reverse DESC-ordered rows to get chronological (ASC) order.
		for i, j := 0, len(curSamples)-1; i < j; i, j = i+1, j-1 {
			curSamples[i], curSamples[j] = curSamples[j], curSamples[i]
		}
		err := onTarget(curTID, preByTarget[curTID], curSamples)
		curSamples = curSamples[:0]
		return err
	}

	for mainRows.Next() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var tid int64
		var r sampleScanRow
		if err := mainRows.Scan(&tid,
			&r.status, &r.quality, &r.latencyMs, &r.lossPct, &r.jitterMs, &r.checkedAt, &r.thresholdVersion,
			&r.effLoss, &r.effBadLoss, &r.effJitter, &r.effBadJitter, &r.effSuccess,
		); err != nil {
			return fmt.Errorf("scan bulk row: %w", err)
		}
		if tid != curTID {
			if err := flush(); err != nil {
				return err
			}
			curTID = tid
		}
		sample, err := r.toSample()
		if err != nil {
			return err
		}
		curSamples = append(curSamples, sample)
	}
	if err := flush(); err != nil {
		return err
	}
	if err := mainRows.Err(); err != nil {
		return err
	}
	mainRows.Close()
	return tx.Commit(ctx)
}

// RollupPreviewSummary is a lightweight aggregate for the /preview endpoint,
// computed entirely from target_hourly_rollup (fast) rather than ping_history.
type RollupPreviewSummary struct {
	TotalTargets        int
	AvgAvailability     float64 // arithmetic mean across targets; -1 when no targets
	AvgCoverageRatio    float64
	TargetsInsufficient int
	TotalDownSeconds    float64
	TotalBreachCount    int
}

// FetchRollupSummary computes a fast preview aggregate from target_hourly_rollup
// for the given targetIDs and [from, to) window. It runs one SQL query.
func (s *Store) FetchRollupSummary(ctx context.Context, targetIDs []int64, from, to time.Time) (*RollupPreviewSummary, error) {
	if len(targetIDs) == 0 {
		return &RollupPreviewSummary{AvgAvailability: -1}, nil
	}

	row := s.pool.QueryRow(ctx, `
		SELECT
			count(DISTINCT target_id)::int,
			COALESCE(avg(target_avail) FILTER (WHERE target_avail >= 0), -1),
			COALESCE(avg(target_cov),  0),
			COALESCE(count(*) FILTER (WHERE target_cov < 0.30), 0)::int,
			COALESCE(sum(target_down), 0),
			COALESCE(sum(target_breach), 0)::int
		FROM (
			SELECT
				target_id,
				CASE WHEN sum(observed_seconds) > 0
				     THEN sum(status_up_seconds) / sum(observed_seconds)
				     ELSE -1 END  AS target_avail,
				CASE WHEN sum(observed_seconds) + sum(no_data_seconds) > 0
				     THEN sum(observed_seconds) /
				          (sum(observed_seconds) + sum(no_data_seconds))
				     ELSE 0 END AS target_cov,
				sum(status_down_seconds) AS target_down,
				COALESCE(sum(breach_count), 0) AS target_breach
			FROM target_hourly_rollup
			WHERE target_id = ANY($1)
			  AND hour >= $2
			  AND hour < $3
			GROUP BY target_id
		) sub`,
		targetIDs, from, to,
	)

	out := &RollupPreviewSummary{}
	if err := row.Scan(
		&out.TotalTargets,
		&out.AvgAvailability,
		&out.AvgCoverageRatio,
		&out.TargetsInsufficient,
		&out.TotalDownSeconds,
		&out.TotalBreachCount,
	); err != nil {
		return nil, fmt.Errorf("fetch rollup summary: %w", err)
	}
	if out.TotalTargets == 0 {
		out.AvgAvailability = -1
	}
	return out, nil
}

// UpsertHourlyRollup inserts or updates a target_hourly_rollup row. On
// conflict, the update is skipped when the incoming coverage ratio is lower
// than what's already stored — this guards against a rollup recomputed from
// since-thinned raw ping_history (see thinDownHistory/ThinDownHistoryOlderThan)
// silently downgrading a previously accurate rollup, e.g. when the startup
// historical backfill re-runs over already-thinned days.
func (s *Store) UpsertHourlyRollup(ctx context.Context, r *domain.HourlyRollup) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO target_hourly_rollup (
			target_id, hour, aggregation_version,
			status_up_seconds, status_flickering_seconds, status_down_seconds, status_unknown_seconds,
			quality_good_seconds, quality_degraded_seconds, quality_bad_seconds,
			observed_seconds, no_data_seconds, coverage_ratio,
			sample_count, first_sample_at, last_sample_at,
			avg_latency_ms, p50_latency_ms, p95_latency_ms, max_latency_ms,
			avg_loss_pct, max_loss_pct, avg_jitter_ms, max_jitter_ms,
			breach_count, breach_seconds
		) VALUES (
			$1, $2, $3,
			$4, $5, $6, $7,
			$8, $9, $10,
			$11, $12, $13,
			$14, $15, $16,
			$17, $18, $19, $20,
			$21, $22, $23, $24,
			$25, $26
		)
		ON CONFLICT (target_id, hour) DO UPDATE SET
			aggregation_version       = EXCLUDED.aggregation_version,
			status_up_seconds         = EXCLUDED.status_up_seconds,
			status_flickering_seconds = EXCLUDED.status_flickering_seconds,
			status_down_seconds       = EXCLUDED.status_down_seconds,
			status_unknown_seconds    = EXCLUDED.status_unknown_seconds,
			quality_good_seconds      = EXCLUDED.quality_good_seconds,
			quality_degraded_seconds  = EXCLUDED.quality_degraded_seconds,
			quality_bad_seconds       = EXCLUDED.quality_bad_seconds,
			observed_seconds          = EXCLUDED.observed_seconds,
			no_data_seconds           = EXCLUDED.no_data_seconds,
			coverage_ratio            = EXCLUDED.coverage_ratio,
			sample_count              = EXCLUDED.sample_count,
			first_sample_at           = EXCLUDED.first_sample_at,
			last_sample_at            = EXCLUDED.last_sample_at,
			avg_latency_ms            = EXCLUDED.avg_latency_ms,
			p50_latency_ms            = EXCLUDED.p50_latency_ms,
			p95_latency_ms            = EXCLUDED.p95_latency_ms,
			max_latency_ms            = EXCLUDED.max_latency_ms,
			avg_loss_pct              = EXCLUDED.avg_loss_pct,
			max_loss_pct              = EXCLUDED.max_loss_pct,
			avg_jitter_ms             = EXCLUDED.avg_jitter_ms,
			max_jitter_ms             = EXCLUDED.max_jitter_ms,
			breach_count              = EXCLUDED.breach_count,
			breach_seconds            = EXCLUDED.breach_seconds
		WHERE target_hourly_rollup.coverage_ratio IS NULL
		   OR EXCLUDED.coverage_ratio >= target_hourly_rollup.coverage_ratio`,
		r.TargetID, r.Hour, r.AggregationVersion,
		r.StatusUpSeconds, r.StatusFlickeringSeconds, r.StatusDownSeconds, r.StatusUnknownSeconds,
		r.QualityGoodSeconds, r.QualityDegradedSeconds, r.QualityBadSeconds,
		r.ObservedSeconds, r.NoDataSeconds, r.CoverageRatio,
		r.SampleCount, r.FirstSampleAt, r.LastSampleAt,
		r.AvgLatencyMs, r.P50LatencyMs, r.P95LatencyMs, r.MaxLatencyMs,
		r.AvgLossPct, r.MaxLossPct, r.AvgJitterMs, r.MaxJitterMs,
		r.BreachCount, r.BreachSeconds,
	)
	return err
}

// UpsertDailyRollupV2 inserts or updates the versioned analytics columns of
// target_daily_rollup. Legacy columns (uptime_pct, etc.) are preserved when
// the row already exists; placeholder zeros are used on first insert so the
// legacy path can overwrite them on its next run.
//
// On conflict, the update is skipped when the incoming coverage ratio is
// lower than what's already stored — this guards against a rollup recomputed
// from since-thinned raw ping_history (see thinDownHistory/
// ThinDownHistoryOlderThan) silently downgrading a previously accurate
// rollup, e.g. when the startup historical backfill re-runs over
// already-thinned days.
func (s *Store) UpsertDailyRollupV2(ctx context.Context, r *domain.DailyRollupV2) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO target_daily_rollup (
			target_id, day,
			uptime_pct, flicker_minutes, down_minutes, up_minutes,
			aggregation_version,
			status_up_seconds, status_flickering_seconds, status_down_seconds, status_unknown_seconds,
			quality_good_seconds, quality_degraded_seconds, quality_bad_seconds,
			observed_seconds, no_data_seconds, coverage_ratio,
			sample_count, first_sample_at, last_sample_at,
			p50_latency_ms, p95_latency_ms, max_latency_ms,
			avg_loss_pct, max_loss_pct, avg_jitter_ms, max_jitter_ms,
			breach_count, breach_seconds,
			incident_count, longest_incident_seconds, instability_score,
			closed_incident_count, closed_incident_duration_seconds,
			incident_bucket_under_1m, incident_bucket_1_5m, incident_bucket_5_15m,
			incident_bucket_15_60m, incident_bucket_60_120m, incident_bucket_120_180m,
			incident_bucket_over_180m, incident_start_count,
			incident_start_count_down, incident_start_count_flickering,
			longest_closed_incident_seconds
		) VALUES (
			$1, $2,
			0, 0, 0, 0,
			$3, $4, $5, $6, $7,
			$8, $9, $10,
			$11, $12, $13,
			$14, $15, $16,
			$17, $18, $19,
			$20, $21, $22, $23,
			$24, $25,
			$26, $27, $28,
			$29, $30,
			$31, $32, $33, $34, $35, $36, $37, $38, $39, $40,
			$41
		)
		ON CONFLICT (target_id, day) DO UPDATE SET
			aggregation_version              = EXCLUDED.aggregation_version,
			status_up_seconds                = EXCLUDED.status_up_seconds,
			status_flickering_seconds        = EXCLUDED.status_flickering_seconds,
			status_down_seconds              = EXCLUDED.status_down_seconds,
			status_unknown_seconds           = EXCLUDED.status_unknown_seconds,
			quality_good_seconds             = EXCLUDED.quality_good_seconds,
			quality_degraded_seconds         = EXCLUDED.quality_degraded_seconds,
			quality_bad_seconds              = EXCLUDED.quality_bad_seconds,
			observed_seconds                 = EXCLUDED.observed_seconds,
			no_data_seconds                  = EXCLUDED.no_data_seconds,
			coverage_ratio                   = EXCLUDED.coverage_ratio,
			sample_count                     = EXCLUDED.sample_count,
			first_sample_at                  = EXCLUDED.first_sample_at,
			last_sample_at                   = EXCLUDED.last_sample_at,
			p50_latency_ms                   = EXCLUDED.p50_latency_ms,
			p95_latency_ms                   = EXCLUDED.p95_latency_ms,
			max_latency_ms                   = EXCLUDED.max_latency_ms,
			avg_loss_pct                     = EXCLUDED.avg_loss_pct,
			max_loss_pct                     = EXCLUDED.max_loss_pct,
			avg_jitter_ms                    = EXCLUDED.avg_jitter_ms,
			max_jitter_ms                    = EXCLUDED.max_jitter_ms,
			breach_count                     = EXCLUDED.breach_count,
			breach_seconds                   = EXCLUDED.breach_seconds,
			incident_count                   = EXCLUDED.incident_count,
			longest_incident_seconds         = EXCLUDED.longest_incident_seconds,
			instability_score                = EXCLUDED.instability_score,
			closed_incident_count            = EXCLUDED.closed_incident_count,
			closed_incident_duration_seconds = EXCLUDED.closed_incident_duration_seconds,
			incident_bucket_under_1m         = EXCLUDED.incident_bucket_under_1m,
			incident_bucket_1_5m             = EXCLUDED.incident_bucket_1_5m,
			incident_bucket_5_15m            = EXCLUDED.incident_bucket_5_15m,
			incident_bucket_15_60m           = EXCLUDED.incident_bucket_15_60m,
			incident_bucket_60_120m          = EXCLUDED.incident_bucket_60_120m,
			incident_bucket_120_180m         = EXCLUDED.incident_bucket_120_180m,
			incident_bucket_over_180m        = EXCLUDED.incident_bucket_over_180m,
			incident_start_count             = EXCLUDED.incident_start_count,
			incident_start_count_down        = EXCLUDED.incident_start_count_down,
			incident_start_count_flickering  = EXCLUDED.incident_start_count_flickering,
			longest_closed_incident_seconds  = EXCLUDED.longest_closed_incident_seconds
		WHERE target_daily_rollup.coverage_ratio IS NULL
		   OR EXCLUDED.coverage_ratio >= target_daily_rollup.coverage_ratio`,
		r.TargetID, r.Day,
		r.AggregationVersion,
		r.StatusUpSeconds, r.StatusFlickeringSeconds, r.StatusDownSeconds, r.StatusUnknownSeconds,
		r.QualityGoodSeconds, r.QualityDegradedSeconds, r.QualityBadSeconds,
		r.ObservedSeconds, r.NoDataSeconds, r.CoverageRatio,
		r.SampleCount, r.FirstSampleAt, r.LastSampleAt,
		r.P50LatencyMs, r.P95LatencyMs, r.MaxLatencyMs,
		r.AvgLossPct, r.MaxLossPct, r.AvgJitterMs, r.MaxJitterMs,
		r.BreachCount, r.BreachSeconds,
		r.IncidentCount, r.LongestIncidentSeconds, r.InstabilityScore,
		r.ClosedIncidentCount, r.ClosedIncidentDurationSeconds,
		r.IncidentBucketUnder1m, r.IncidentBucket1To5m, r.IncidentBucket5To15m,
		r.IncidentBucket15To60m, r.IncidentBucket60To120m, r.IncidentBucket120To180m,
		r.IncidentBucketOver180m, r.IncidentStartCount,
		r.IncidentStartCountDown, r.IncidentStartCountFlickering,
		r.LongestClosedIncidentSeconds,
	)
	if err != nil {
		return err
	}

	// The coverage guard above intentionally skips the whole-row update when
	// this recomputation's coverage is worse than what's already stored
	// (e.g. an older day whose raw ping_history has since been thinned) —
	// but that also permanently blocks columns added by a later migration
	// from ever being backfilled onto that row, even though there's nothing
	// of theirs to protect (they were never set). This second statement
	// fills only those still-NULL incident-metric columns, regardless of
	// the coverage guard; COALESCE ensures it never overwrites a value that
	// either upsert already wrote.
	_, err = s.pool.Exec(ctx, `
		UPDATE target_daily_rollup SET
			incident_bucket_under_1m  = COALESCE(incident_bucket_under_1m, $3),
			incident_bucket_1_5m      = COALESCE(incident_bucket_1_5m, $4),
			incident_bucket_5_15m     = COALESCE(incident_bucket_5_15m, $5),
			incident_bucket_15_60m    = COALESCE(incident_bucket_15_60m, $6),
			incident_bucket_60_120m   = COALESCE(incident_bucket_60_120m, $7),
			incident_bucket_120_180m  = COALESCE(incident_bucket_120_180m, $8),
			incident_bucket_over_180m       = COALESCE(incident_bucket_over_180m, $9),
			incident_start_count            = COALESCE(incident_start_count, $10),
			incident_start_count_down       = COALESCE(incident_start_count_down, $11),
			incident_start_count_flickering = COALESCE(incident_start_count_flickering, $12),
			longest_closed_incident_seconds = COALESCE(longest_closed_incident_seconds, $13)
		WHERE target_id = $1 AND day = $2`,
		r.TargetID, r.Day,
		r.IncidentBucketUnder1m, r.IncidentBucket1To5m, r.IncidentBucket5To15m,
		r.IncidentBucket15To60m, r.IncidentBucket60To120m, r.IncidentBucket120To180m,
		r.IncidentBucketOver180m, r.IncidentStartCount,
		r.IncidentStartCountDown, r.IncidentStartCountFlickering,
		r.LongestClosedIncidentSeconds,
	)
	return err
}

// FetchStatusesAt returns each target's status at its most recent ping_history
// sample at or before at, for the given target IDs. Targets with no sample at
// or before at are simply absent from the returned map. Used by the reports
// package for a daily report's snapshot "changed from yesterday" comparison —
// a single point in time strictly before the report's own period, so it can't
// reuse FetchBulkPingHistory's in-period scan.
func (s *Store) FetchStatusesAt(ctx context.Context, targetIDs []int64, at time.Time) (map[int64]string, error) {
	if len(targetIDs) == 0 {
		return map[int64]string{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, ph.status
		FROM unnest($1::bigint[]) AS t(id)
		JOIN LATERAL (
			SELECT status FROM ping_history
			WHERE target_id = t.id AND checked_at <= $2
			ORDER BY checked_at DESC
			LIMIT 1
		) ph ON TRUE
	`, targetIDs, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	m := make(map[int64]string, len(targetIDs))
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		m[id] = status
	}
	return m, rows.Err()
}
