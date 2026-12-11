package db

import (
	"context"
	"fmt"
	"time"

	"pinger/backend/internal/domain"
)

func (s *Store) GetPanelWithDevices(ctx context.Context, id int64) (*domain.Panel, error) {
	var p domain.Panel
	err := s.pool.QueryRow(ctx, `
		SELECT id, dashboard_id, name, sort_order, note
		FROM panels
		WHERE id = $1
	`, id).Scan(&p.ID, &p.DashboardID, &p.Name, &p.SortOrder, &p.Note)
	if err != nil {
		return nil, err
	}

	devices, err := s.listDevicesForPanel(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.Devices = devices
	return &p, nil
}

type PanelListItem struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	DashboardID   int64  `json:"dashboard_id"`
	DashboardName string `json:"dashboard_name"`
}

func (s *Store) ListPanelsForUser(ctx context.Context, userID int64) ([]PanelListItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.dashboard_id, d.name
		FROM panels p
		JOIN dashboards d ON d.id = p.dashboard_id
		WHERE d.user_id = $1
		ORDER BY d.name, p.sort_order, p.id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []PanelListItem
	for rows.Next() {
		var ps PanelListItem
		if err := rows.Scan(&ps.ID, &ps.Name, &ps.DashboardID, &ps.DashboardName); err != nil {
			return nil, err
		}
		result = append(result, ps)
	}
	return result, rows.Err()
}

func (s *Store) MovePanelToDashboard(ctx context.Context, panelID, targetDashboardID int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE panels
		SET dashboard_id = $2,
		    sort_order   = (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM panels WHERE dashboard_id = $2)
		WHERE id = $1
	`, panelID, targetDashboardID)
	return mapUniqueNameConflict(err, panelNameUniqueIndex, ErrPanelNameConflict)
}

// MovePanelsToDashboardBulk moves every given panel to targetDashboardID in a
// single transaction: either all panels move, or (on any failure) none do.
// Statements run sequentially within the same transaction so each panel's
// sort_order subquery sees the previous panels' updates already applied,
// giving consecutively-moved panels distinct sort orders instead of
// colliding on the same pre-loop max.
func (s *Store) MovePanelsToDashboardBulk(ctx context.Context, ids []int64, targetDashboardID int64) (err error) {
	if len(ids) == 0 {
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

	for _, id := range ids {
		_, err = tx.Exec(ctx, `
			UPDATE panels
			SET dashboard_id = $2,
			    sort_order   = (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM panels WHERE dashboard_id = $2)
			WHERE id = $1
		`, id, targetDashboardID)
		if err != nil {
			err = mapUniqueNameConflict(err, panelNameUniqueIndex, ErrPanelNameConflict)
			return err
		}
	}

	return tx.Commit(ctx)
}

// PanelAuditInfo is the minimal panel metadata captured before a bulk
// operation so its audit log entries can record what the operation affected.
type PanelAuditInfo struct {
	ID          int64
	Name        string
	DashboardID int64
}

// GetPanelsAuditInfo fetches name/dashboard_id for the given panel IDs, for
// use as the audit log's previous-value snapshot before a bulk delete/move.
func (s *Store) GetPanelsAuditInfo(ctx context.Context, ids []int64) ([]PanelAuditInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT id, name, dashboard_id FROM panels WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var infos []PanelAuditInfo
	for rows.Next() {
		var info PanelAuditInfo
		if err := rows.Scan(&info.ID, &info.Name, &info.DashboardID); err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, rows.Err()
}

func (s *Store) CheckPanelsOwnedBy(ctx context.Context, panelIDs []int64, userID int64) error {
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM panels p
		JOIN dashboards d ON d.id = p.dashboard_id
		WHERE p.id = ANY($1) AND d.user_id = $2
	`, panelIDs, userID).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(panelIDs) {
		return fmt.Errorf("unauthorized")
	}
	return nil
}

// GetPanelOwner returns the user_id of the dashboard that contains the panel.
func (s *Store) GetPanelOwner(ctx context.Context, panelID int64) (int64, error) {
	var ownerUserID int64
	err := s.pool.QueryRow(ctx, `
		SELECT d.user_id FROM panels p JOIN dashboards d ON d.id = p.dashboard_id WHERE p.id = $1
	`, panelID).Scan(&ownerUserID)
	return ownerUserID, err
}

func (s *Store) CreatePanel(ctx context.Context, dashboardID int64, name string) (*domain.Panel, error) {
	var p domain.Panel
	err := s.pool.QueryRow(ctx, `
		INSERT INTO panels (dashboard_id, name, sort_order)
		SELECT $1, $2, COALESCE(MAX(sort_order), -1) + 1
		FROM panels
		WHERE dashboard_id = $1
		RETURNING id, dashboard_id, name, sort_order, note
	`, dashboardID, name).Scan(&p.ID, &p.DashboardID, &p.Name, &p.SortOrder, &p.Note)
	if err != nil {
		return nil, mapUniqueNameConflict(err, panelNameUniqueIndex, ErrPanelNameConflict)
	}
	_ = s.RefreshPanelDimension(ctx, p.ID)
	return &p, nil
}

// PanelNameExistsInDashboard returns true if the dashboard already contains a
// panel with the given name (case-insensitive), ignoring the panel with
// excludeID (pass 0 when creating a new panel).
func (s *Store) PanelNameExistsInDashboard(ctx context.Context, dashboardID int64, name string, excludeID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM panels
			WHERE dashboard_id = $1 AND lower(name) = lower($2) AND id != $3
		)`,
		dashboardID, name, excludeID,
	).Scan(&exists)
	return exists, err
}

func (s *Store) CopyPanelToDashboard(ctx context.Context, sourcePanelID int64, targetDashboardID int64) (panel *domain.Panel, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var (
		sourcePanelName string
		targetUserID    int64
		copiedPanel     domain.Panel
	)

	if err := tx.QueryRow(ctx, `
		SELECT name
		FROM panels
		WHERE id = $1
		FOR SHARE
	`, sourcePanelID).Scan(&sourcePanelName); err != nil {
		return nil, err
	}

	if err := tx.QueryRow(ctx, `
		SELECT user_id
		FROM dashboards
		WHERE id = $1
		FOR SHARE
	`, targetDashboardID).Scan(&targetUserID); err != nil {
		return nil, err
	}

	if err := tx.QueryRow(ctx, `
		INSERT INTO panels (dashboard_id, name, sort_order)
		SELECT $1, $2, COALESCE(MAX(sort_order), -1) + 1
		FROM panels
		WHERE dashboard_id = $1
		RETURNING id, dashboard_id, name, sort_order, note
	`, targetDashboardID, sourcePanelName).Scan(
		&copiedPanel.ID,
		&copiedPanel.DashboardID,
		&copiedPanel.Name,
		&copiedPanel.SortOrder,
		&copiedPanel.Note,
	); err != nil {
		return nil, mapUniqueNameConflict(err, panelNameUniqueIndex, ErrPanelNameConflict)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical, notifications_muted, notifications_muted_until, sort_order)
		SELECT $1, $2, d.name, d.target_id, d.type, d.is_critical, d.notifications_muted, d.notifications_muted_until, d.sort_order
		FROM devices d
		WHERE d.panel_id = $3
		ORDER BY d.sort_order, d.id
	`, copiedPanel.ID, targetUserID, sourcePanelID); err != nil {
		return nil, err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return nil, commitErr
	}

	panel, err = s.GetPanelWithDevices(ctx, copiedPanel.ID)
	if err != nil {
		return nil, err
	}
	// Record initial dimension rows for all copied devices; non-fatal.
	_ = s.RefreshPanelDimension(ctx, copiedPanel.ID)
	_ = s.refreshDeviceDimensionsForPanel(ctx, copiedPanel.ID)
	return panel, nil
}

func (s *Store) SetPanelNote(ctx context.Context, id int64, note string) error {
	var noteVal *string
	if note != "" {
		noteVal = &note
	}
	_, err := s.pool.Exec(ctx, `UPDATE panels SET note = $2 WHERE id = $1`, id, noteVal)
	return err
}

func (s *Store) UpdatePanel(ctx context.Context, id int64, name string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE panels SET name = $2 WHERE id = $1`, id, name); err != nil {
		return mapUniqueNameConflict(err, panelNameUniqueIndex, ErrPanelNameConflict)
	}
	if err := s.RefreshPanelDimension(ctx, id); err != nil {
		return err
	}
	return s.refreshDeviceDimensionsForPanel(ctx, id)
}

func (s *Store) SetPanelNotificationsMuted(ctx context.Context, id int64, mutedAlways bool, mutedUntil *time.Time) error {
	if _, err := s.pool.Exec(ctx, `
		UPDATE devices
		SET notifications_muted = $2,
		    notifications_muted_until = $3
		WHERE panel_id = $1
	`, id, mutedAlways, mutedUntil); err != nil {
		return err
	}
	return s.refreshDeviceDimensionsForPanel(ctx, id)
}

func (s *Store) SetPanelCritical(ctx context.Context, id int64, isCritical bool) error {
	if _, err := s.pool.Exec(ctx, `UPDATE devices SET is_critical = $2 WHERE panel_id = $1`, id, isCritical); err != nil {
		return err
	}
	return s.refreshDeviceDimensionsForPanel(ctx, id)
}

func (s *Store) DeletePanel(ctx context.Context, id int64) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	targetIDs, err := listDistinctTargetIDsForPanelTx(ctx, tx, id)
	if err != nil {
		return err
	}

	if err := closeDeviceDimensionsForPanelTx(ctx, tx, id); err != nil {
		return err
	}
	if err := closePanelDimensionTx(ctx, tx, id); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM panels WHERE id = $1`, id); err != nil {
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

// DeletePanelsBulk deletes every given panel in a single transaction: either
// all panels (and their dimension rows) are removed, or (on any failure)
// none are. Mirrors DeletePanel's per-panel steps, batched; orphaned targets
// across the union of all affected panels are cleaned up once, after commit.
func (s *Store) DeletePanelsBulk(ctx context.Context, ids []int64) (err error) {
	if len(ids) == 0 {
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

	var allTargetIDs []int64
	for _, id := range ids {
		var targetIDs []int64
		targetIDs, err = listDistinctTargetIDsForPanelTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err = closeDeviceDimensionsForPanelTx(ctx, tx, id); err != nil {
			return err
		}
		if err = closePanelDimensionTx(ctx, tx, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM panels WHERE id = $1`, id); err != nil {
			return err
		}
		allTargetIDs = append(allTargetIDs, targetIDs...)
	}

	var orphanTargetIDs []int64
	orphanTargetIDs, err = listOrphanTargetIDsTx(ctx, tx, allTargetIDs)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	s.finalizeTargetCleanup(ctx, orphanTargetIDs, len(orphanTargetIDs) > 0)
	return nil
}

func (s *Store) GetPanelDashboardID(ctx context.Context, panelID int64) (int64, error) {
	var dashboardID int64
	err := s.pool.QueryRow(ctx, `SELECT dashboard_id FROM panels WHERE id = $1`, panelID).Scan(&dashboardID)
	return dashboardID, err
}

func (s *Store) ReorderDashboardPanels(ctx context.Context, dashboardID int64, orderedPanelIDs []int64) (err error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id
		FROM panels
		WHERE dashboard_id = $1
	`, dashboardID)
	if err != nil {
		return err
	}
	defer rows.Close()

	existingPanelIDs := make(map[int64]struct{})
	for rows.Next() {
		var panelID int64
		if err := rows.Scan(&panelID); err != nil {
			return err
		}
		existingPanelIDs[panelID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	if len(existingPanelIDs) != len(orderedPanelIDs) {
		return fmt.Errorf("panel order must include every panel exactly once")
	}

	seenPanelIDs := make(map[int64]struct{}, len(orderedPanelIDs))
	for _, panelID := range orderedPanelIDs {
		if _, exists := existingPanelIDs[panelID]; !exists {
			return fmt.Errorf("panel %d does not belong to dashboard %d", panelID, dashboardID)
		}
		if _, duplicate := seenPanelIDs[panelID]; duplicate {
			return fmt.Errorf("panel %d appears more than once", panelID)
		}
		seenPanelIDs[panelID] = struct{}{}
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

	for sortOrder, panelID := range orderedPanelIDs {
		if _, err := tx.Exec(ctx, `
			UPDATE panels
			SET sort_order = $1
			WHERE id = $2 AND dashboard_id = $3
		`, sortOrder, panelID, dashboardID); err != nil {
			return err
		}
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return commitErr
	}
	s.refreshPanelDimensionsForIDs(ctx, orderedPanelIDs)
	_ = s.refreshDeviceDimensionsForDashboard(ctx, dashboardID)
	return nil
}
