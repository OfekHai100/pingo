package db

import (
	"context"
	"fmt"
	"time"

	"pinger/backend/internal/domain"
)

// FetchDeviceAnnotations returns config-change audit log entries within [from, to)
// that are directly associated with the given device, its panel, or its dashboard.
// Only create/update/delete actions are included; rows are ordered by timestamp.
func (s *Store) FetchDeviceAnnotations(
	ctx context.Context,
	deviceID, panelID, dashboardID int64,
	from, to time.Time,
) ([]domain.AnalyticsAnnotation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT timestamp, action_type, entity_type
		FROM logs
		WHERE action_type IN ('create', 'update', 'delete')
		  AND (
		    (entity_type = 'device'    AND entity_id = $1) OR
		    (entity_type = 'panel'     AND entity_id = $2) OR
		    (entity_type = 'dashboard' AND entity_id = $3)
		  )
		  AND timestamp >= $4 AND timestamp < $5
		ORDER BY timestamp ASC
	`, deviceID, panelID, dashboardID, from, to)
	if err != nil {
		return nil, fmt.Errorf("fetch device annotations: %w", err)
	}
	defer rows.Close()

	var result []domain.AnalyticsAnnotation
	for rows.Next() {
		var a domain.AnalyticsAnnotation
		if err := rows.Scan(&a.Timestamp, &a.ActionType, &a.EntityType); err != nil {
			return nil, fmt.Errorf("scan annotation row: %w", err)
		}
		result = append(result, a)
	}
	return result, rows.Err()
}
