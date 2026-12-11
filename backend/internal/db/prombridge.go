package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/prombridge"
)

// GetVisibleTargetIDs returns all target IDs reachable by userID, based on
// device ownership and share grants. Admins receive every target_id that has
// at least one device.
func (s *Store) GetVisibleTargetIDs(ctx context.Context, userID int64, isAdmin bool) ([]int64, error) {
	b := &shqb{}
	var q string
	if isAdmin {
		q = `SELECT DISTINCT target_id FROM devices WHERE target_id IS NOT NULL ORDER BY target_id`
	} else {
		q = fmt.Sprintf(`
SELECT DISTINCT dx.target_id
FROM devices dx
JOIN panels px ON px.id = dx.panel_id
JOIN dashboards dbx ON dbx.id = px.dashboard_id
WHERE dx.target_id IS NOT NULL
  AND (%s)
ORDER BY dx.target_id`, deviceVisibilityCond(b, false, userID))
	}

	rows, err := s.pool.Query(ctx, q, b.args...)
	if err != nil {
		return nil, fmt.Errorf("GetVisibleTargetIDs: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("GetVisibleTargetIDs scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetUserByLogin looks up a pinger user by their username (login).
func (s *Store) GetUserByLogin(ctx context.Context, login string) (int64, string, error) {
	var id int64
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT id, role FROM users WHERE username = $1`, login,
	).Scan(&id, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", fmt.Errorf("user %q not found", login)
	}
	if err != nil {
		return 0, "", fmt.Errorf("GetUserByLogin: %w", err)
	}
	return id, role, nil
}

// FetchBridgeRawSamples fetches raw ping_history values for targetIDs in [start, end).
// col is a metric-specific column name or a CASE expression for status/quality.
func (s *Store) FetchBridgeRawSamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]prombridge.BridgeSample, error) {
	colExpr := rawColExpression(col)
	q := fmt.Sprintf(`
SELECT target_id, checked_at, %s
FROM ping_history
WHERE target_id = ANY($1)
  AND checked_at >= $2 AND checked_at < $3
  AND %s IS NOT NULL
ORDER BY target_id, checked_at`, colExpr, colExpr)

	rows, err := s.pool.Query(ctx, q, targetIDs, start, end)
	if err != nil {
		return nil, fmt.Errorf("FetchBridgeRawSamples col=%s: %w", col, err)
	}
	defer rows.Close()

	return scanBridgeSamples(rows)
}

// FetchBridgeHourlySamples fetches target_hourly_rollup values for targetIDs in [start, end).
func (s *Store) FetchBridgeHourlySamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]prombridge.BridgeSample, error) {
	q := fmt.Sprintf(`
SELECT target_id, hour, %s
FROM target_hourly_rollup
WHERE target_id = ANY($1)
  AND hour >= $2 AND hour < $3
  AND %s IS NOT NULL
ORDER BY target_id, hour`, col, col)

	rows, err := s.pool.Query(ctx, q, targetIDs, start, end)
	if err != nil {
		return nil, fmt.Errorf("FetchBridgeHourlySamples col=%s: %w", col, err)
	}
	defer rows.Close()

	return scanBridgeSamples(rows)
}

// FetchBridgeDailySamples fetches target_daily_rollup v2 values for targetIDs in [start, end].
// day is a DATE column; we cast it to timestamptz and the value to float8 for clean pgx scanning.
// The WHERE clause uses date-level comparisons (day <= $3::date) so that pgx type inference on
// the DATE column does not accidentally truncate end to a date that excludes today's row.
func (s *Store) FetchBridgeDailySamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]prombridge.BridgeSample, error) {
	q := fmt.Sprintf(`
SELECT target_id, day::timestamptz, (%s)::float8
FROM target_daily_rollup
WHERE target_id = ANY($1)
  AND day >= ($2::date - INTERVAL '1 day')
  AND day <= $3::date
  AND %s IS NOT NULL
ORDER BY target_id, day`, col, col)

	rows, err := s.pool.Query(ctx, q, targetIDs, start, end)
	if err != nil {
		return nil, fmt.Errorf("FetchBridgeDailySamples col=%s: %w", col, err)
	}
	defer rows.Close()

	return scanBridgeSamples(rows)
}

// rawColExpression returns the SQL expression for a ping_history column name,
// converting text status/quality to numeric floats.
func rawColExpression(col string) string {
	switch col {
	case "status":
		return `CASE status
			WHEN 'UP'         THEN 2.0
			WHEN 'FLICKERING' THEN 1.0
			WHEN 'DOWN'       THEN 0.0
			ELSE -1.0
		END`
	case "quality":
		return `CASE COALESCE(quality, 'GOOD')
			WHEN 'GOOD'     THEN 2.0
			WHEN 'DEGRADED' THEN 1.0
			WHEN 'BAD'      THEN 0.0
			ELSE 2.0
		END`
	default:
		return col
	}
}

func scanBridgeSamples(rows pgx.Rows) ([]prombridge.BridgeSample, error) {
	var out []prombridge.BridgeSample
	for rows.Next() {
		var s prombridge.BridgeSample
		var val sql.NullFloat64
		if err := rows.Scan(&s.TargetID, &s.Timestamp, &val); err != nil {
			return nil, fmt.Errorf("scanBridgeSamples: %w", err)
		}
		if val.Valid {
			s.Value = val.Float64
			out = append(out, s)
		}
	}
	return out, rows.Err()
}
