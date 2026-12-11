package db

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5"
)

func uniqueTargetIDs(targetIDs []int64) []int64 {
	if len(targetIDs) == 0 {
		return nil
	}

	seen := make(map[int64]struct{}, len(targetIDs))
	unique := make([]int64, 0, len(targetIDs))
	for _, targetID := range targetIDs {
		if targetID == 0 {
			continue
		}
		if _, exists := seen[targetID]; exists {
			continue
		}
		seen[targetID] = struct{}{}
		unique = append(unique, targetID)
	}
	return unique
}

func listDistinctTargetIDsForPanelTx(ctx context.Context, tx pgx.Tx, panelID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT target_id
		FROM devices
		WHERE panel_id = $1
	`, panelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var targetIDs []int64
	for rows.Next() {
		var targetID int64
		if err := rows.Scan(&targetID); err != nil {
			return nil, err
		}
		targetIDs = append(targetIDs, targetID)
	}
	return targetIDs, rows.Err()
}

func listDistinctTargetIDsForDashboardTx(ctx context.Context, tx pgx.Tx, dashboardID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT d.target_id
		FROM devices d
		JOIN panels p ON p.id = d.panel_id
		WHERE p.dashboard_id = $1
	`, dashboardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var targetIDs []int64
	for rows.Next() {
		var targetID int64
		if err := rows.Scan(&targetID); err != nil {
			return nil, err
		}
		targetIDs = append(targetIDs, targetID)
	}
	return targetIDs, rows.Err()
}

func getDeviceTargetIDTx(ctx context.Context, tx pgx.Tx, deviceID int64) (int64, error) {
	var targetID int64
	err := tx.QueryRow(ctx, `
		SELECT target_id
		FROM devices
		WHERE id = $1
		FOR UPDATE
	`, deviceID).Scan(&targetID)
	return targetID, err
}

func listOrphanTargetIDsTx(ctx context.Context, tx pgx.Tx, targetIDs []int64) ([]int64, error) {
	targetIDs = uniqueTargetIDs(targetIDs)
	if len(targetIDs) == 0 {
		return nil, nil
	}

	orphanTargetIDs := make([]int64, 0, len(targetIDs))
	for _, targetID := range targetIDs {
		var orphanID int64
		err := tx.QueryRow(ctx, `
			SELECT id
			FROM targets
			WHERE id = $1
			  AND NOT EXISTS (
				SELECT 1
				FROM devices
				WHERE target_id = $1
			  )
			FOR UPDATE
		`, targetID).Scan(&orphanID)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		orphanTargetIDs = append(orphanTargetIDs, orphanID)
	}
	return orphanTargetIDs, nil
}

func (s *Store) finalizeTargetCleanup(ctx context.Context, orphanTargetIDs []int64, invalidateCache bool) {
	if invalidateCache {
		s.InvalidateTargetCache()
	}
	for _, targetID := range uniqueTargetIDs(orphanTargetIDs) {
		if _, err := s.DeleteTarget(ctx, targetID); err != nil {
			log.Printf("db: failed to delete orphan target %d: %v", targetID, err)
		}
	}
}
