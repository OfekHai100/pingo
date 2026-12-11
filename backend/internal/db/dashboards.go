package db

import (
	"context"
	"time"

	"pinger/backend/internal/domain"
)

func (s *Store) ListDashboardsByUser(ctx context.Context, userID int64) ([]domain.Dashboard, error) {
	dashboards := make([]domain.Dashboard, 0)

	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, name, note FROM dashboards WHERE user_id = $1 ORDER BY id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var d domain.Dashboard
		if err := rows.Scan(&d.ID, &d.UserID, &d.Name, &d.Note); err != nil {
			return nil, err
		}
		dashboards = append(dashboards, d)
	}
	return dashboards, rows.Err()
}

func (s *Store) GetDashboardWithPanelsAndDevices(ctx context.Context, id int64) (*domain.Dashboard, error) {
	var d domain.Dashboard
	err := s.pool.QueryRow(ctx, `SELECT id, user_id, name, note FROM dashboards WHERE id = $1`, id).
		Scan(&d.ID, &d.UserID, &d.Name, &d.Note)
	if err != nil {
		return nil, err
	}

	panelRows, err := s.pool.Query(ctx, `
		SELECT id, dashboard_id, name, sort_order, note
		FROM panels
		WHERE dashboard_id = $1
		ORDER BY sort_order, id
	`, d.ID)
	if err != nil {
		return nil, err
	}
	defer panelRows.Close()

	for panelRows.Next() {
		var p domain.Panel
		if err := panelRows.Scan(&p.ID, &p.DashboardID, &p.Name, &p.SortOrder, &p.Note); err != nil {
			return nil, err
		}
		d.Panels = append(d.Panels, p)
	}
	if err := panelRows.Err(); err != nil {
		return nil, err
	}

	for i := range d.Panels {
		devices, err := s.listDevicesForPanel(ctx, d.Panels[i].ID)
		if err != nil {
			return nil, err
		}
		d.Panels[i].Devices = devices
	}

	return &d, nil
}

func (s *Store) CreateDashboard(ctx context.Context, userID int64, name string) (*domain.Dashboard, error) {
	var d domain.Dashboard
	err := s.pool.QueryRow(ctx, `
		INSERT INTO dashboards (user_id, name) VALUES ($1, $2)
		RETURNING id, user_id, name, note
	`, userID, name).Scan(&d.ID, &d.UserID, &d.Name, &d.Note)
	if err != nil {
		return nil, mapUniqueNameConflict(err, dashboardNameUniqueIndex, ErrDashboardNameConflict)
	}
	return &d, nil
}

func (s *Store) UpdateDashboard(ctx context.Context, id int64, name string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE dashboards SET name = $2 WHERE id = $1`, id, name); err != nil {
		return mapUniqueNameConflict(err, dashboardNameUniqueIndex, ErrDashboardNameConflict)
	}
	if err := s.refreshPanelDimensionsForDashboard(ctx, id); err != nil {
		return err
	}
	return s.refreshDeviceDimensionsForDashboard(ctx, id)
}

func (s *Store) SetDashboardNotificationsMuted(ctx context.Context, id int64, mutedAlways bool, mutedUntil *time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE devices AS d
		SET notifications_muted = $2,
		    notifications_muted_until = $3
		FROM panels AS p
		WHERE d.panel_id = p.id
		  AND p.dashboard_id = $1
	`, id, mutedAlways, mutedUntil); err != nil {
		return err
	}
	return s.refreshDeviceDimensionsForDashboard(ctx, id)
}

func (s *Store) DeleteDashboard(ctx context.Context, id int64) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	targetIDs, err := listDistinctTargetIDsForDashboardTx(ctx, tx, id)
	if err != nil {
		return err
	}

	if err := closeDeviceDimensionsForDashboardTx(ctx, tx, id); err != nil {
		return err
	}
	if err := closePanelDimensionsForDashboardTx(ctx, tx, id); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM dashboards WHERE id = $1`, id); err != nil {
		return err
	}

	orphanTargetIDs, err := listOrphanTargetIDsTx(ctx, tx, targetIDs)
	if err != nil {
		return err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return commitErr
	}

	s.finalizeTargetCleanup(ctx, orphanTargetIDs, len(orphanTargetIDs) > 0)
	return nil
}

func (s *Store) GetDashboardOwner(ctx context.Context, id int64) (int64, error) {
	pool, err := s.getPool()
	if err != nil {
		return 0, err
	}
	var userID int64
	err = pool.QueryRow(ctx, `SELECT user_id FROM dashboards WHERE id = $1`, id).Scan(&userID)
	return userID, err
}

func (s *Store) GetDashboardName(ctx context.Context, id int64) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `SELECT name FROM dashboards WHERE id = $1`, id).Scan(&name)
	return name, err
}

func (s *Store) SetDashboardNote(ctx context.Context, id int64, note string) error {
	var noteVal *string
	if note != "" {
		noteVal = &note
	}
	_, err := s.pool.Exec(ctx, `UPDATE dashboards SET note = $2 WHERE id = $1`, id, noteVal)
	return err
}

// DashboardNameExistsForUser returns true if the user already has a dashboard
// with the given name (case-insensitive), ignoring the dashboard with excludeID
// (pass 0 when creating a new one).
func (s *Store) DashboardNameExistsForUser(ctx context.Context, userID int64, name string, excludeID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM dashboards
			WHERE user_id = $1 AND lower(name) = lower($2) AND id != $3
		)`,
		userID, name, excludeID,
	).Scan(&exists)
	return exists, err
}
