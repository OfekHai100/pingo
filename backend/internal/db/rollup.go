package db

import (
	"context"
	"database/sql"
	"math"
	"time"

	"pinger/backend/internal/domain"
)

type PingHistoryRollup struct {
	Rollup      domain.DailyRollup
	SamplesSeen int
}

func (s *Store) UpsertDailyRollup(ctx context.Context, r *domain.DailyRollup) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO target_daily_rollup (target_id, day, uptime_pct, avg_latency_ms, flicker_minutes, down_minutes, up_minutes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (target_id, day) DO UPDATE SET
			uptime_pct = EXCLUDED.uptime_pct,
			avg_latency_ms = EXCLUDED.avg_latency_ms,
			flicker_minutes = EXCLUDED.flicker_minutes,
			down_minutes = EXCLUDED.down_minutes,
			up_minutes = EXCLUDED.up_minutes
	`, r.TargetID, r.Day, r.UptimePct, r.AvgLatencyMs, r.FlickerMinutes, r.DownMinutes, r.UpMinutes)
	return err
}

func (s *Store) GetRollups(ctx context.Context, targetID int64, from, to time.Time) ([]domain.DailyRollup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT target_id, day, uptime_pct, avg_latency_ms, flicker_minutes, down_minutes, up_minutes
		FROM target_daily_rollup
		WHERE target_id = $1 AND day >= $2 AND day <= $3
		ORDER BY day
	`, targetID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rollups []domain.DailyRollup
	for rows.Next() {
		var r domain.DailyRollup
		if err := rows.Scan(&r.TargetID, &r.Day, &r.UptimePct, &r.AvgLatencyMs,
			&r.FlickerMinutes, &r.DownMinutes, &r.UpMinutes); err != nil {
			return nil, err
		}
		rollups = append(rollups, r)
	}
	return rollups, rows.Err()
}

func (s *Store) AggregatePingHistoryRollups(ctx context.Context, start, end time.Time, sampleIntervalSeconds int) (map[int64]PingHistoryRollup, error) {
	if sampleIntervalSeconds <= 0 {
		sampleIntervalSeconds = 10
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			target_id,
			COUNT(*)::bigint AS samples_seen,
			100.0 * SUM(CASE WHEN status = 'UP' THEN 1 ELSE 0 END)::float / COUNT(*) AS uptime_pct,
			(AVG(latency_ms) FILTER (WHERE status <> 'DOWN' AND latency_ms IS NOT NULL AND latency_ms > 0))::float8 AS avg_latency_ms,
			SUM(CASE WHEN status = 'FLICKERING' THEN $3 ELSE 0 END)::bigint AS flicker_seconds,
			SUM(CASE WHEN status = 'DOWN' THEN $3 ELSE 0 END)::bigint AS down_seconds,
			SUM(CASE WHEN status = 'UP' THEN $3 ELSE 0 END)::bigint AS up_seconds
		FROM ping_history
		WHERE checked_at >= $1 AND checked_at < $2
		GROUP BY target_id
	`, start, end, sampleIntervalSeconds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rollups := make(map[int64]PingHistoryRollup)
	for rows.Next() {
		var (
			targetID       int64
			samplesSeen    int64
			uptimePct      float64
			avgLatency     sql.NullFloat64
			flickerSeconds int64
			downSeconds    int64
			upSeconds      int64
		)
		if err := rows.Scan(&targetID, &samplesSeen, &uptimePct, &avgLatency, &flickerSeconds, &downSeconds, &upSeconds); err != nil {
			return nil, err
		}

		var avgLatencyMs *int
		if avgLatency.Valid {
			value := int(math.Round(avgLatency.Float64))
			avgLatencyMs = &value
		}

		rollups[targetID] = PingHistoryRollup{
			SamplesSeen: int(samplesSeen),
			Rollup: domain.DailyRollup{
				TargetID:       targetID,
				Day:            start,
				UptimePct:      float32(uptimePct),
				AvgLatencyMs:   avgLatencyMs,
				FlickerMinutes: secondsToMinutes(flickerSeconds),
				DownMinutes:    secondsToMinutes(downSeconds),
				UpMinutes:      secondsToMinutes(upSeconds),
			},
		}
	}
	return rollups, rows.Err()
}

func secondsToMinutes(seconds int64) int {
	if seconds <= 0 {
		return 0
	}
	return int(math.Round(float64(seconds) / 60.0))
}

func (s *Store) GetAllRollups(ctx context.Context, from, to time.Time) ([]domain.DailyRollup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT target_id, day, uptime_pct, avg_latency_ms, flicker_minutes, down_minutes, up_minutes
		FROM target_daily_rollup
		WHERE day >= $1 AND day <= $2
		ORDER BY target_id, day
	`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rollups []domain.DailyRollup
	for rows.Next() {
		var r domain.DailyRollup
		if err := rows.Scan(&r.TargetID, &r.Day, &r.UptimePct, &r.AvgLatencyMs,
			&r.FlickerMinutes, &r.DownMinutes, &r.UpMinutes); err != nil {
			return nil, err
		}
		rollups = append(rollups, r)
	}
	return rollups, rows.Err()
}
