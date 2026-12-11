package db

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

func (s *Store) listDevicesForPanel(ctx context.Context, panelID int64) ([]domain.Device, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, t.last_latency_ms, t.last_packet_loss_pct, t.last_jitter_ms,
		       lu.last_up_at, ld.last_down_at, ldeg.last_degraded_at, lflick.last_flickering_at, host(t.ip), d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_up_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'UP'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lu ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_down_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'DOWN'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ld ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_degraded_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' IN ('DOWN', 'FLICKERING')
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ldeg ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_flickering_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'FLICKERING'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lflick ON TRUE
		WHERE d.panel_id = $1
		ORDER BY d.sort_order, d.id
	`, panelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []domain.Device
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
			&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
			&dev.Status, &dev.Quality, &dev.LatencyMs, &dev.Loss, &dev.JitterMs, &dev.LastUpAt, &dev.LastDownAt, &dev.LastDegradedAt, &dev.LastFlickeringAt, &dev.IP, &dev.Note,
		); err != nil {
			return nil, err
		}
		devices = append(devices, dev)
	}
	return devices, rows.Err()
}

func (s *Store) ListDevicesByPanel(ctx context.Context, panelID int64) ([]domain.Device, error) {
	return s.listDevicesForPanel(ctx, panelID)
}

// ListDevicesByIP returns all devices owned by userID whose target IP matches ip,
// with panel_name and dashboard_name denormalized. Used to surface sibling entries
// for the same IP on the device details page.
func (s *Store) ListDevicesByIP(ctx context.Context, userID int64, ip string) ([]domain.Device, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, host(t.ip),
		       p.dashboard_id, p.name AS panel_name, db2.name AS dashboard_name, d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		JOIN dashboards db2 ON db2.id = p.dashboard_id
		WHERE d.user_id = $1 AND host(t.ip) = $2
		ORDER BY db2.name, p.name, d.name
	`, userID, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []domain.Device
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
			&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
			&dev.Status, &dev.Quality, &dev.IP,
			&dev.DashboardID, &dev.PanelName, &dev.DashboardName, &dev.Note,
		); err != nil {
			return nil, err
		}
		devices = append(devices, dev)
	}
	return devices, rows.Err()
}

func (s *Store) GetDevice(ctx context.Context, id int64) (*domain.Device, error) {
	var dev domain.Device
	err := s.pool.QueryRow(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, t.last_latency_ms, t.last_packet_loss_pct, t.last_jitter_ms,
		       lu.last_up_at, ld.last_down_at, host(t.ip),
		       p.dashboard_id, d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_up_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'UP'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lu ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_down_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'DOWN'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ld ON TRUE
		WHERE d.id = $1
	`, id).Scan(
		&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
		&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
		&dev.Status, &dev.Quality, &dev.LatencyMs, &dev.Loss, &dev.JitterMs, &dev.LastUpAt, &dev.LastDownAt, &dev.IP,
		&dev.DashboardID, &dev.Note,
	)
	if err != nil {
		return nil, err
	}
	return &dev, nil
}

// GetDeviceDetails returns device metadata plus a complete target snapshot
// (last_checked_at, one_before, panel_name, dashboard_name) in a single query.
// The caller is responsible for permission checks before using the result.
func (s *Store) GetDeviceDetails(ctx context.Context, id int64) (*domain.Device, error) {
	var dev domain.Device
	var oneBeforeJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, t.last_latency_ms, t.last_packet_loss_pct, t.last_jitter_ms,
		       t.last_checked_at,
		       lu.last_up_at, ld.last_down_at, ldeg.last_degraded_at, lflick.last_flickering_at, host(t.ip),
		       p.dashboard_id, p.name AS panel_name, db2.name AS dashboard_name,
		       d.note, ob.one_before
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		JOIN dashboards db2 ON db2.id = p.dashboard_id
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_up_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'UP'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lu ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_down_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'DOWN'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ld ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_degraded_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' IN ('DOWN', 'FLICKERING')
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ldeg ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_flickering_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'FLICKERING'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lflick ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.new_value->'one_before' AS one_before
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = t.id
			  AND l.new_value ? 'one_before'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ob ON TRUE
		WHERE d.id = $1
	`, id).Scan(
		&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
		&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
		&dev.Status, &dev.Quality, &dev.LatencyMs, &dev.Loss, &dev.JitterMs,
		&dev.LastCheckedAt,
		&dev.LastUpAt, &dev.LastDownAt, &dev.LastDegradedAt, &dev.LastFlickeringAt, &dev.IP,
		&dev.DashboardID, &dev.PanelName, &dev.DashboardName,
		&dev.Note, &oneBeforeJSON,
	)
	if err != nil {
		return nil, err
	}
	if oneBeforeJSON != nil {
		var ob domain.OneBefore
		if jsonErr := json.Unmarshal(oneBeforeJSON, &ob); jsonErr == nil {
			dev.OneBefore = &ob
		}
	}
	return &dev, nil
}

// DeviceNameExistsInPanel reports whether a device with the given name (case-
// and whitespace-insensitive) already exists in the panel, excluding
// excludeDeviceID (pass 0 when checking for a new device).
func (s *Store) DeviceNameExistsInPanel(ctx context.Context, panelID int64, name string, excludeDeviceID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM devices
			WHERE panel_id = $1
			  AND id != $2
			  AND lower(trim(name)) = lower(trim($3))
		)
	`, panelID, excludeDeviceID, name).Scan(&exists)
	return exists, err
}

// DeviceIPExistsInPanel reports whether a device with the given IP already
// exists in the panel, excluding excludeDeviceID (pass 0 when checking for a
// new device). Unlike names, the same IP is allowed to repeat across
// different panels (e.g. sibling devices), so this is scoped to one panel.
func (s *Store) DeviceIPExistsInPanel(ctx context.Context, panelID int64, ip string, excludeDeviceID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM devices d
			JOIN targets t ON t.id = d.target_id
			WHERE d.panel_id = $1
			  AND d.id != $2
			  AND t.ip = $3::inet
		)
	`, panelID, excludeDeviceID, ip).Scan(&exists)
	return exists, err
}

func (s *Store) CreateDevice(ctx context.Context, dev *domain.Device, ip string) (*domain.Device, error) {
	target, err := s.CreateTarget(ctx, ip)
	if err != nil {
		return nil, err
	}
	dev.TargetID = target.ID

	err = s.pool.QueryRow(ctx, `
		INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical, sort_order)
		SELECT $1, $2, $3, $4, $5, $6, COALESCE(MAX(sort_order), -1) + 1
		FROM devices
		WHERE panel_id = $1
		RETURNING id, sort_order
	`, dev.PanelID, dev.UserID, dev.Name, dev.TargetID, dev.Type, dev.IsCritical).Scan(&dev.ID, &dev.SortOrder)
	if err != nil {
		return nil, err
	}

	dev.IP = target.IP
	dev.Status = target.LastStatus
	dev.Quality = target.LastQuality
	s.InvalidateTargetCache()
	// Record initial dimension row; non-fatal so device creation still succeeds.
	_ = s.RefreshDeviceDimension(ctx, dev.ID)
	return dev, nil
}

func (s *Store) UpdateDeviceWithIP(ctx context.Context, id int64, name string, deviceType string, isCritical bool, notificationsMuted *bool, ip *string, panelID *int64) (err error) {
	if ip == nil || *ip == "" {
		_, err := s.pool.Exec(ctx, `
			UPDATE devices
			SET name = $2,
			    type = $3,
			    is_critical = $4,
			    notifications_muted = COALESCE($5, notifications_muted),
			    notifications_muted_until = CASE
			      WHEN $5 IS NULL THEN notifications_muted_until
			      ELSE NULL
			    END,
			    panel_id = COALESCE($6, panel_id)
			WHERE id = $1
		`, id, name, deviceType, isCritical, notificationsMuted, panelID)
		if err != nil {
			return err
		}
		_ = s.RefreshDeviceDimension(ctx, id)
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

	oldTargetID, err := getDeviceTargetIDTx(ctx, tx, id)
	if err != nil {
		return err
	}

	var targetID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO targets (ip) VALUES ($1::INET)
		ON CONFLICT (ip) DO UPDATE SET ip = EXCLUDED.ip
		RETURNING id
	`, *ip).Scan(&targetID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE devices
		SET name = $2,
		    type = $3,
		    is_critical = $4,
		    notifications_muted = COALESCE($5, notifications_muted),
		    notifications_muted_until = CASE
		      WHEN $5 IS NULL THEN notifications_muted_until
		      ELSE NULL
		    END,
		    target_id = $6,
		    panel_id = COALESCE($7, panel_id)
		WHERE id = $1
	`, id, name, deviceType, isCritical, notificationsMuted, targetID, panelID)
	if err != nil {
		return err
	}

	orphanTargetIDs, err := listOrphanTargetIDsTx(ctx, tx, []int64{oldTargetID})
	if err != nil {
		return err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return commitErr
	}

	s.finalizeTargetCleanup(ctx, orphanTargetIDs, oldTargetID != targetID || len(orphanTargetIDs) > 0)
	_ = s.RefreshDeviceDimension(ctx, id)
	return nil
}

// DeleteDevicesBulk deletes all ids in a single transaction, mirroring
// DeleteDevice's per-device steps — so a mid-batch failure leaves no partial
// deletions (unlike calling DeleteDevice in a loop, one commit per device).
func (s *Store) DeleteDevicesBulk(ctx context.Context, ids []int64) (err error) {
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

	targetIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		var targetID int64
		targetID, err = getDeviceTargetIDTx(ctx, tx, id)
		if err != nil {
			return err
		}
		targetIDs = append(targetIDs, targetID)
		if err = closeDeviceDimensionTx(ctx, tx, id); err != nil {
			return err
		}
	}

	if _, err = tx.Exec(ctx, `DELETE FROM devices WHERE id = ANY($1)`, ids); err != nil {
		return err
	}

	var orphanTargetIDs []int64
	orphanTargetIDs, err = listOrphanTargetIDsTx(ctx, tx, targetIDs)
	if err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return err
	}

	s.finalizeTargetCleanup(ctx, orphanTargetIDs, len(orphanTargetIDs) > 0)
	return nil
}

// DeviceAuditInfo is the pre-operation snapshot of a device used to build
// audit-log payloads for bulk operations, before the operation mutates or
// removes the row.
type DeviceAuditInfo struct {
	ID                       int64
	PanelID                  int64
	Name                     string
	IP                       string
	Type                     string
	TargetID                 int64
	IsCritical               bool
	NotificationsMuted       bool
	NotificationsMutedAlways bool
	NotificationsMutedUntil  *time.Time
	SortOrder                int
}

// GetDevicesAuditInfo returns a pre-operation snapshot for each of ids, for
// use as the "before" side of a bulk operation's audit log entries.
func (s *Store) GetDevicesAuditInfo(ctx context.Context, ids []int64) ([]DeviceAuditInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// notifications_muted_always has no backing column — it mirrors the raw
	// notifications_muted value, while NotificationsMuted below is the
	// effective (raw OR still-active temporary mute) status. Same derivation
	// as listDevicesForPanel/GetDevice.
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.name, host(t.ip), d.type, d.target_id,
		       d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted,
		       d.notifications_muted_until, d.sort_order
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		WHERE d.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var infos []DeviceAuditInfo
	for rows.Next() {
		var info DeviceAuditInfo
		if err := rows.Scan(&info.ID, &info.PanelID, &info.Name, &info.IP, &info.Type, &info.TargetID,
			&info.IsCritical, &info.NotificationsMuted, &info.NotificationsMutedAlways,
			&info.NotificationsMutedUntil, &info.SortOrder,
		); err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, rows.Err()
}

func (s *Store) DeleteDevice(ctx context.Context, id int64) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	targetID, err := getDeviceTargetIDTx(ctx, tx, id)
	if err != nil {
		return err
	}

	if err := closeDeviceDimensionTx(ctx, tx, id); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE id = $1`, id); err != nil {
		return err
	}

	orphanTargetIDs, err := listOrphanTargetIDsTx(ctx, tx, []int64{targetID})
	if err != nil {
		return err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return commitErr
	}

	s.finalizeTargetCleanup(ctx, orphanTargetIDs, len(orphanTargetIDs) > 0)
	return nil
}

func (s *Store) GetDeviceOwner(ctx context.Context, id int64) (int64, error) {
	var userID int64
	err := s.pool.QueryRow(ctx, `SELECT user_id FROM devices WHERE id = $1`, id).Scan(&userID)
	return userID, err
}

func (s *Store) CheckDevicesOwnedBy(ctx context.Context, deviceIDs []int64, userID int64) error {
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM devices WHERE id = ANY($1) AND user_id = $2
	`, deviceIDs, userID).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(deviceIDs) {
		return fmt.Errorf("unauthorized")
	}
	return nil
}

func (s *Store) BulkMoveDevicesToPanel(ctx context.Context, deviceIDs []int64, targetPanelID int64) (err error) {
	if len(deviceIDs) == 0 {
		return nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var deviceRows pgx.Rows
	deviceRows, err = tx.Query(ctx, `SELECT id, panel_id FROM devices WHERE id = ANY($1)`, deviceIDs)
	if err != nil {
		return
	}

	sourcePanelMap := make(map[int64][]int64)
	fetchCount := 0
	for deviceRows.Next() {
		var devID, panelID int64
		if err = deviceRows.Scan(&devID, &panelID); err != nil {
			deviceRows.Close()
			return
		}
		fetchCount++
		if panelID != targetPanelID {
			sourcePanelMap[panelID] = append(sourcePanelMap[panelID], devID)
		}
	}
	deviceRows.Close()
	if err = deviceRows.Err(); err != nil {
		return
	}
	if fetchCount != len(deviceIDs) {
		err = fmt.Errorf("one or more devices not found")
		return
	}

	// Collect all panel IDs, sort for consistent lock ordering
	allPanelIDs := make([]int64, 0, len(sourcePanelMap)+1)
	allPanelIDs = append(allPanelIDs, targetPanelID)
	for panelID := range sourcePanelMap {
		allPanelIDs = append(allPanelIDs, panelID)
	}
	sort.Slice(allPanelIDs, func(i, j int) bool { return allPanelIDs[i] < allPanelIDs[j] })

	if _, err = tx.Exec(ctx, `SELECT id FROM panels WHERE id = ANY($1) FOR UPDATE`, allPanelIDs); err != nil {
		return
	}

	// Remove moved devices from each source panel, preserve remaining order
	for panelID, movedFromHere := range sourcePanelMap {
		movedSet := make(map[int64]bool, len(movedFromHere))
		for _, id := range movedFromHere {
			movedSet[id] = true
		}

		var currentIDs []int64
		if currentIDs, err = listDeviceIDsForPanelTx(ctx, tx, panelID); err != nil {
			return
		}

		remaining := make([]int64, 0, len(currentIDs))
		for _, id := range currentIDs {
			if !movedSet[id] {
				remaining = append(remaining, id)
			}
		}

		if err = applyPanelDeviceOrderTx(ctx, tx, panelID, remaining); err != nil {
			return
		}
	}

	// Append moved devices to target panel
	var currentTargetIDs []int64
	if currentTargetIDs, err = listDeviceIDsForPanelTx(ctx, tx, targetPanelID); err != nil {
		return
	}

	targetSet := make(map[int64]bool, len(currentTargetIDs))
	for _, id := range currentTargetIDs {
		targetSet[id] = true
	}
	newTargetIDs := append([]int64(nil), currentTargetIDs...)
	for _, id := range deviceIDs {
		if !targetSet[id] {
			newTargetIDs = append(newTargetIDs, id)
		}
	}

	if err = applyPanelDeviceOrderTx(ctx, tx, targetPanelID, newTargetIDs); err != nil {
		return
	}

	if err = tx.Commit(ctx); err != nil {
		return
	}

	s.refreshDeviceDimensionsForIDs(ctx, deviceIDs)
	return nil
}

// BulkUpdateDeviceType sets the type column for all deviceIDs in a single
// statement, then refreshes each device's dimension-history row so
// type-based rollups/reports pick up the change.
func (s *Store) BulkUpdateDeviceType(ctx context.Context, deviceIDs []int64, deviceType string) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `UPDATE devices SET type = $2 WHERE id = ANY($1)`, deviceIDs, deviceType); err != nil {
		return err
	}
	s.refreshDeviceDimensionsForIDs(ctx, deviceIDs)
	return nil
}

func (s *Store) SetDeviceNote(ctx context.Context, id int64, note string) error {
	var noteVal *string
	if note != "" {
		noteVal = &note
	}
	_, err := s.pool.Exec(ctx, `UPDATE devices SET note = $2 WHERE id = $1`, id, noteVal)
	return err
}

func (s *Store) SetDeviceNotificationsMuted(ctx context.Context, id int64, mutedAlways bool, mutedUntil *time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE devices
		SET notifications_muted = $2,
		    notifications_muted_until = $3
		WHERE id = $1
	`, id, mutedAlways, mutedUntil)
	if err != nil {
		return err
	}
	_ = s.RefreshDeviceDimension(ctx, id)
	return nil
}

func (s *Store) DevicesForTarget(ctx context.Context, targetID int64) ([]domain.Device, error) {
	pool, err := s.getPool()
	if err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, t.last_latency_ms, t.last_packet_loss_pct, t.last_jitter_ms,
		       lu.last_up_at, ld.last_down_at, host(t.ip),
		       p.name AS panel_name, p.dashboard_id, db.name AS dashboard_name, d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		JOIN dashboards db ON db.id = p.dashboard_id
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_up_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'UP'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lu ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_down_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = d.target_id
			  AND l.new_value->>'status' = 'DOWN'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ld ON TRUE
		WHERE d.target_id = $1
	`, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []domain.Device
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
			&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
			&dev.Status, &dev.Quality, &dev.LatencyMs, &dev.Loss, &dev.JitterMs, &dev.LastUpAt, &dev.LastDownAt, &dev.IP,
			&dev.PanelName, &dev.DashboardID, &dev.DashboardName, &dev.Note,
		); err != nil {
			return nil, err
		}
		devices = append(devices, dev)
	}
	return devices, rows.Err()
}

func listDeviceIDsForPanelTx(ctx context.Context, tx pgx.Tx, panelID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT id
		FROM devices
		WHERE panel_id = $1
		ORDER BY sort_order, id
		FOR UPDATE
	`, panelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var deviceIDs []int64
	for rows.Next() {
		var deviceID int64
		if err := rows.Scan(&deviceID); err != nil {
			return nil, err
		}
		deviceIDs = append(deviceIDs, deviceID)
	}
	return deviceIDs, rows.Err()
}

func validateDeviceOrder(panelID int64, currentDeviceIDs []int64, nextDeviceIDs []int64) error {
	if len(currentDeviceIDs) != len(nextDeviceIDs) {
		return fmt.Errorf("device order for panel %d must include every device exactly once", panelID)
	}

	currentSet := make(map[int64]struct{}, len(currentDeviceIDs))
	for _, deviceID := range currentDeviceIDs {
		currentSet[deviceID] = struct{}{}
	}

	seenSet := make(map[int64]struct{}, len(nextDeviceIDs))
	for _, deviceID := range nextDeviceIDs {
		if _, exists := currentSet[deviceID]; !exists {
			return fmt.Errorf("device %d does not belong in panel %d", deviceID, panelID)
		}
		if _, duplicate := seenSet[deviceID]; duplicate {
			return fmt.Errorf("device %d appears more than once", deviceID)
		}
		seenSet[deviceID] = struct{}{}
	}

	return nil
}

func removeDeviceID(deviceIDs []int64, removedDeviceID int64) ([]int64, bool) {
	result := make([]int64, 0, len(deviceIDs))
	removed := false
	for _, deviceID := range deviceIDs {
		if deviceID == removedDeviceID && !removed {
			removed = true
			continue
		}
		result = append(result, deviceID)
	}
	return result, removed
}

func hasDeviceID(deviceIDs []int64, targetDeviceID int64) bool {
	for _, deviceID := range deviceIDs {
		if deviceID == targetDeviceID {
			return true
		}
	}
	return false
}

func applyPanelDeviceOrderTx(ctx context.Context, tx pgx.Tx, panelID int64, deviceIDs []int64) error {
	for sortOrder, deviceID := range deviceIDs {
		if _, err := tx.Exec(ctx, `
			UPDATE devices
			SET panel_id = $1, sort_order = $2
			WHERE id = $3
		`, panelID, sortOrder, deviceID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ReorderPanelDevices(ctx context.Context, sourcePanelID, targetPanelID, movedDeviceID int64, sourceDeviceIDs, targetDeviceIDs []int64) (err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	if _, err := tx.Exec(ctx, `SELECT id FROM panels WHERE id IN ($1, $2) FOR UPDATE`, sourcePanelID, targetPanelID); err != nil {
		return err
	}

	currentSourceIDs, err := listDeviceIDsForPanelTx(ctx, tx, sourcePanelID)
	if err != nil {
		return err
	}

	if sourcePanelID == targetPanelID {
		nextDeviceIDs := targetDeviceIDs
		if len(nextDeviceIDs) == 0 {
			nextDeviceIDs = sourceDeviceIDs
		}
		if !hasDeviceID(nextDeviceIDs, movedDeviceID) {
			return fmt.Errorf("device %d must remain in panel %d order", movedDeviceID, sourcePanelID)
		}
		if err := validateDeviceOrder(sourcePanelID, currentSourceIDs, nextDeviceIDs); err != nil {
			return err
		}
		if err := applyPanelDeviceOrderTx(ctx, tx, sourcePanelID, nextDeviceIDs); err != nil {
			return err
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return commitErr
		}
		s.refreshDeviceDimensionsForIDs(ctx, nextDeviceIDs)
		return nil
	}

	currentTargetIDs, err := listDeviceIDsForPanelTx(ctx, tx, targetPanelID)
	if err != nil {
		return err
	}

	expectedSourceIDs, removed := removeDeviceID(currentSourceIDs, movedDeviceID)
	if !removed {
		return fmt.Errorf("device %d does not belong to source panel %d", movedDeviceID, sourcePanelID)
	}
	if hasDeviceID(sourceDeviceIDs, movedDeviceID) {
		return fmt.Errorf("device %d must not remain in source panel %d", movedDeviceID, sourcePanelID)
	}
	if !hasDeviceID(targetDeviceIDs, movedDeviceID) {
		return fmt.Errorf("device %d must appear in target panel %d", movedDeviceID, targetPanelID)
	}

	expectedTargetIDs := append(append([]int64(nil), currentTargetIDs...), movedDeviceID)
	if err := validateDeviceOrder(sourcePanelID, expectedSourceIDs, sourceDeviceIDs); err != nil {
		return err
	}
	if err := validateDeviceOrder(targetPanelID, expectedTargetIDs, targetDeviceIDs); err != nil {
		return err
	}

	if err := applyPanelDeviceOrderTx(ctx, tx, sourcePanelID, sourceDeviceIDs); err != nil {
		return err
	}
	if err := applyPanelDeviceOrderTx(ctx, tx, targetPanelID, targetDeviceIDs); err != nil {
		return err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		return commitErr
	}
	s.refreshDeviceDimensionsForIDs(ctx, append(sourceDeviceIDs, targetDeviceIDs...))
	return nil
}

// MonitoredHopMetaForUser returns monitoring metadata for each requested IP.
// An IP is considered monitored when any device references its target. Device
// names are returned only when that device is visible to the caller.
func (s *Store) MonitoredHopMetaForUser(ctx context.Context, userID int64, isAdmin bool, ips []string) (map[string]domain.OneBefore, error) {
	result := map[string]domain.OneBefore{}
	if len(ips) == 0 {
		return result, nil
	}

	normalizedIPs := make([]string, 0, len(ips))
	seen := make(map[string]struct{}, len(ips))
	for _, ip := range ips {
		trimmed := strings.TrimSpace(ip)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalizedIPs = append(normalizedIPs, trimmed)
	}
	if len(normalizedIPs) == 0 {
		return result, nil
	}

	b := &shqb{}
	visible := deviceVisibilityCond(b, isAdmin, userID)
	ipsParam := b.p(normalizedIPs)
	query := fmt.Sprintf(`
		SELECT host(t.ip) AS ip, t.id, t.last_status,
		       COALESCE(visible_device.name, ''), COALESCE(visible_device.id, 0)
		FROM targets t
		LEFT JOIN LATERAL (
			SELECT dx.id, dx.name
			FROM devices dx
			JOIN panels px ON px.id = dx.panel_id
			JOIN dashboards dbx ON dbx.id = px.dashboard_id
			WHERE dx.target_id = t.id
			  AND (%s)
			ORDER BY dx.id
			LIMIT 1
		) visible_device ON TRUE
		WHERE host(t.ip) = ANY(%s::text[])
		  AND EXISTS (
			SELECT 1
			FROM devices any_device
			WHERE any_device.target_id = t.id
		  )
	`, visible, ipsParam)

	rows, err := s.pool.Query(ctx, query, b.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			address  string
			targetID int64
			status   string
			name     string
			deviceID int64
		)
		if err := rows.Scan(&address, &targetID, &status, &name, &deviceID); err != nil {
			return nil, err
		}
		targetIDCopy := targetID
		ob := domain.OneBefore{
			Address:     address,
			IsMonitored: true,
			IsFlapping:  status == domain.StatusFlickering,
			Status:      status,
			TargetID:    &targetIDCopy,
			DeviceName:  name,
		}
		if deviceID != 0 {
			devIDCopy := deviceID
			ob.DeviceID = &devIDCopy
		}
		result[address] = ob
	}
	return result, rows.Err()
}

// GetCriticalTargetIDs returns the distinct target IDs for which at least one
// device owned by userID is marked is_critical = true.
func (s *Store) GetCriticalTargetIDs(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT target_id
		FROM devices
		WHERE user_id = $1
		  AND is_critical = true
		ORDER BY target_id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetMutedTargetIDs returns the distinct target IDs for which at least one device
// owned by userID currently has notifications muted (permanent or timed).
// Because multiple devices can share the same target (same IP), muting any one of
// them is enough to include that target_id in the result.
func (s *Store) GetMutedTargetIDs(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT target_id
		FROM devices
		WHERE user_id = $1
		  AND (notifications_muted = true
		       OR (notifications_muted_until IS NOT NULL
		           AND notifications_muted_until > now()))
		ORDER BY target_id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
