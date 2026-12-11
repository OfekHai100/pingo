package db

import (
	"context"

	"pinger/backend/internal/domain"
)

// GetDashboardPanelPreferences returns the calling user's view preferences for
// every panel that belongs to the given dashboard.
func (s *Store) GetDashboardPanelPreferences(ctx context.Context, userID, dashboardID int64) ([]domain.PanelPreference, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT upp.panel_id, upp.minimized, upp.multi_row
		FROM user_panel_preferences upp
		JOIN panels p ON p.id = upp.panel_id
		WHERE upp.user_id = $1 AND p.dashboard_id = $2
	`, userID, dashboardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	prefs := make([]domain.PanelPreference, 0)
	for rows.Next() {
		var p domain.PanelPreference
		if err := rows.Scan(&p.PanelID, &p.Minimized, &p.MultiRow); err != nil {
			return nil, err
		}
		prefs = append(prefs, p)
	}
	return prefs, rows.Err()
}

// SetDashboardPanelPreferences bulk-upserts the calling user's view preferences
// for panels belonging to the given dashboard.  Rows for panels not present in
// prefs are left untouched so callers can send partial updates.
func (s *Store) SetDashboardPanelPreferences(ctx context.Context, userID, dashboardID int64, prefs []domain.PanelPreference) error {
	if len(prefs) == 0 {
		return nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	for _, p := range prefs {
		if _, err = tx.Exec(ctx, `
			INSERT INTO user_panel_preferences (user_id, panel_id, minimized, multi_row, updated_at)
			SELECT $1, p.id, $3, $4, now()
			FROM panels p
			WHERE p.id = $2 AND p.dashboard_id = $5
			ON CONFLICT (user_id, panel_id) DO UPDATE
			    SET minimized  = EXCLUDED.minimized,
			        multi_row  = EXCLUDED.multi_row,
			        updated_at = now()
		`, userID, p.PanelID, p.Minimized, p.MultiRow, dashboardID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
