package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// RefreshDeviceDimension reads the current device attributes from the live
// schema (devices JOIN panels JOIN dashboards) and compares them with the open
// device_dimension_history row for that device.  If any dimension changed (or
// no row exists yet) the old row is closed and a new one is inserted, all in a
// single transaction.  If the device has already been deleted the function is a
// no-op (caller should close the row explicitly before deletion).
func (s *Store) RefreshDeviceDimension(ctx context.Context, deviceID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var (
		targetID       int64
		panelID        int64
		dashboardID    int64
		deviceName     string
		panelName      string
		dashboardName  string
		targetIP       string
		userID         int64
		deviceType     string
		isCritical     bool
		isMuted        bool
		sortOrder      int
		panelSortOrder int
	)
	err = tx.QueryRow(ctx, `
		SELECT d.target_id, d.panel_id, p.dashboard_id, d.name, p.name, db2.name, host(t.ip),
		       d.user_id, d.type, d.is_critical, d.sort_order, p.sort_order,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now()))
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p   ON p.id  = d.panel_id
		JOIN dashboards db2 ON db2.id = p.dashboard_id
		WHERE d.id = $1
	`, deviceID).Scan(
		&targetID,
		&panelID,
		&dashboardID,
		&deviceName,
		&panelName,
		&dashboardName,
		&targetIP,
		&userID,
		&deviceType,
		&isCritical,
		&sortOrder,
		&panelSortOrder,
		&isMuted,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			return tx.Rollback(ctx)
		}
		return err
	}

	if err = upsertDeviceDimensionTx(ctx, tx,
		deviceID,
		targetID,
		panelID,
		dashboardID,
		deviceName,
		panelName,
		dashboardName,
		targetIP,
		userID,
		deviceType,
		isCritical,
		isMuted,
		sortOrder,
		panelSortOrder,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CloseDeviceDimension marks the open dimension history row for a device as
// ended (valid_until = now).  No-op when no open row exists.
func (s *Store) CloseDeviceDimension(ctx context.Context, deviceID int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE device_dimension_history SET valid_until = now() WHERE device_id = $1 AND valid_until IS NULL`,
		deviceID)
	return err
}

// closeDeviceDimensionTx closes the open dimension row inside an existing transaction.
func closeDeviceDimensionTx(ctx context.Context, tx pgx.Tx, deviceID int64) error {
	_, err := tx.Exec(ctx,
		`UPDATE device_dimension_history SET valid_until = now() WHERE device_id = $1 AND valid_until IS NULL`,
		deviceID)
	return err
}

// upsertDeviceDimensionTx compares the provided dimensions with the current
// open row (if any).  When dimensions changed (or no row exists) it closes the
// old row and inserts a new one.  No-op when all dimensions are identical.
func upsertDeviceDimensionTx(
	ctx context.Context, tx pgx.Tx,
	deviceID, targetID, panelID, dashboardID int64,
	deviceName, panelName, dashboardName, targetIP string,
	userID int64, deviceType string,
	isCritical, isMuted bool,
	sortOrder int,
	panelSortOrder int,
) error {
	var (
		existingID int64
		changed    bool
	)
	err := tx.QueryRow(ctx, `
		SELECT id,
		       (target_id        IS DISTINCT FROM $2
		     OR panel_id         IS DISTINCT FROM $3
		     OR dashboard_id     IS DISTINCT FROM $4
		     OR device_name      IS DISTINCT FROM $5
		     OR panel_name       IS DISTINCT FROM $6
		     OR dashboard_name   IS DISTINCT FROM $7
		     OR target_ip        IS DISTINCT FROM $8
		     OR user_id          IS DISTINCT FROM $9
		     OR device_type      IS DISTINCT FROM $10
		     OR is_critical      IS DISTINCT FROM $11
		     OR is_muted         IS DISTINCT FROM $12
		     OR sort_order       IS DISTINCT FROM $13
		     OR panel_sort_order IS DISTINCT FROM $14) AS changed
		FROM device_dimension_history
		WHERE device_id = $1 AND valid_until IS NULL
		FOR UPDATE
	`,
		deviceID,
		targetID,
		panelID,
		dashboardID,
		deviceName,
		panelName,
		dashboardName,
		targetIP,
		userID,
		deviceType,
		isCritical,
		isMuted,
		sortOrder,
		panelSortOrder,
	).Scan(&existingID, &changed)

	noRow := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !noRow {
		return err
	}

	if !noRow && !changed {
		return nil // identical — no-op
	}

	if !noRow {
		if _, err := tx.Exec(ctx,
			`UPDATE device_dimension_history SET valid_until = now() WHERE id = $1`, existingID); err != nil {
			return err
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO device_dimension_history
		    (device_id, target_id, valid_from, device_name, panel_name, dashboard_name,
		     user_id, device_type, is_critical, is_muted, sort_order, panel_id, dashboard_id,
		     target_ip, panel_sort_order)
		VALUES ($1, $2, now(), $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
	`,
		deviceID,
		targetID,
		deviceName,
		panelName,
		dashboardName,
		userID,
		deviceType,
		isCritical,
		isMuted,
		sortOrder,
		panelID,
		dashboardID,
		targetIP,
		panelSortOrder,
	)
	return err
}

func (s *Store) refreshDeviceDimensionsForIDs(ctx context.Context, deviceIDs []int64) {
	seen := make(map[int64]struct{}, len(deviceIDs))
	for _, id := range deviceIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		_ = s.RefreshDeviceDimension(ctx, id)
	}
}

func (s *Store) RefreshPanelDimension(ctx context.Context, panelID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var (
		dashboardID   int64
		userID        int64
		panelName     string
		dashboardName string
		sortOrder     int
	)
	err = tx.QueryRow(ctx, `
		SELECT p.dashboard_id, db.user_id, p.name, db.name, p.sort_order
		FROM panels p
		JOIN dashboards db ON db.id = p.dashboard_id
		WHERE p.id = $1
	`, panelID).Scan(&dashboardID, &userID, &panelName, &dashboardName, &sortOrder)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			return tx.Rollback(ctx)
		}
		return err
	}

	if err = upsertPanelDimensionTx(ctx, tx, panelID, dashboardID, userID, panelName, dashboardName, sortOrder); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func upsertPanelDimensionTx(
	ctx context.Context,
	tx pgx.Tx,
	panelID, dashboardID, userID int64,
	panelName, dashboardName string,
	sortOrder int,
) error {
	var (
		existingID int64
		changed    bool
	)
	err := tx.QueryRow(ctx, `
		SELECT id,
		       (dashboard_id   IS DISTINCT FROM $2
		     OR user_id        IS DISTINCT FROM $3
		     OR panel_name     IS DISTINCT FROM $4
		     OR dashboard_name IS DISTINCT FROM $5
		     OR sort_order     IS DISTINCT FROM $6) AS changed
		FROM panel_dimension_history
		WHERE panel_id = $1 AND valid_until IS NULL
		FOR UPDATE
	`, panelID, dashboardID, userID, panelName, dashboardName, sortOrder).Scan(&existingID, &changed)

	noRow := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !noRow {
		return err
	}
	if !noRow && !changed {
		return nil
	}
	if !noRow {
		if _, err := tx.Exec(ctx, `UPDATE panel_dimension_history SET valid_until = now() WHERE id = $1`, existingID); err != nil {
			return err
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO panel_dimension_history
		    (panel_id, dashboard_id, user_id, valid_from, panel_name, dashboard_name, sort_order)
		VALUES ($1, $2, $3, now(), $4, $5, $6)
	`, panelID, dashboardID, userID, panelName, dashboardName, sortOrder)
	return err
}

func (s *Store) refreshPanelDimensionsForIDs(ctx context.Context, panelIDs []int64) {
	seen := make(map[int64]struct{}, len(panelIDs))
	for _, id := range panelIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		_ = s.RefreshPanelDimension(ctx, id)
	}
}

func (s *Store) refreshPanelDimensionsForDashboard(ctx context.Context, dashboardID int64) error {
	rows, err := s.pool.Query(ctx, `SELECT id FROM panels WHERE dashboard_id = $1`, dashboardID)
	if err != nil {
		return err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.RefreshPanelDimension(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// refreshDeviceDimensionsForPanel calls RefreshDeviceDimension for every
// device in the panel.  Used after panel rename / critical change / mute change.
func (s *Store) refreshDeviceDimensionsForPanel(ctx context.Context, panelID int64) error {
	rows, err := s.pool.Query(ctx, `SELECT id FROM devices WHERE panel_id = $1`, panelID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.RefreshDeviceDimension(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// refreshDeviceDimensionsForDashboard calls RefreshDeviceDimension for every
// device in any panel of the dashboard.  Used after dashboard rename / mute change.
func (s *Store) refreshDeviceDimensionsForDashboard(ctx context.Context, dashboardID int64) error {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id FROM devices d JOIN panels p ON p.id = d.panel_id WHERE p.dashboard_id = $1
	`, dashboardID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.RefreshDeviceDimension(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// closeDeviceDimensionsForPanelTx closes all open dimension rows for devices
// in the given panel inside an existing transaction.  Used before panel deletion.
func closeDeviceDimensionsForPanelTx(ctx context.Context, tx pgx.Tx, panelID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE device_dimension_history dh
		SET valid_until = now()
		WHERE dh.valid_until IS NULL
		  AND dh.device_id IN (SELECT id FROM devices WHERE panel_id = $1)
	`, panelID)
	return err
}

func closePanelDimensionTx(ctx context.Context, tx pgx.Tx, panelID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE panel_dimension_history
		SET valid_until = now()
		WHERE panel_id = $1 AND valid_until IS NULL
	`, panelID)
	return err
}

// closeDeviceDimensionsForDashboardTx closes all open dimension rows for
// devices in any panel of the dashboard inside an existing transaction.
func closeDeviceDimensionsForDashboardTx(ctx context.Context, tx pgx.Tx, dashboardID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE device_dimension_history dh
		SET valid_until = now()
		WHERE dh.valid_until IS NULL
		  AND dh.device_id IN (
		      SELECT d.id FROM devices d JOIN panels p ON p.id = d.panel_id
		      WHERE p.dashboard_id = $1
		  )
	`, dashboardID)
	return err
}

func closePanelDimensionsForDashboardTx(ctx context.Context, tx pgx.Tx, dashboardID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE panel_dimension_history
		SET valid_until = now()
		WHERE dashboard_id = $1 AND valid_until IS NULL
	`, dashboardID)
	return err
}
