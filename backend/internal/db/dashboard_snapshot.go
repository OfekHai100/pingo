package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

type snapshotPanelInfo struct {
	ID        int64
	SortOrder int
	Name      string
}

type snapshotPanelBucket struct {
	panel   domain.Panel
	devices []domain.Device
}

// GetDashboardSnapshotAt reconstructs dashboard membership and target status as
// they were known at a point in time. Device/panel membership comes from
// device_dimension_history, while target status comes from the latest
// ping_history sample at or before at.
func (s *Store) GetDashboardSnapshotAt(ctx context.Context, id int64, at time.Time) (*domain.Dashboard, error) {
	var d domain.Dashboard
	if err := s.pool.QueryRow(ctx, `SELECT id, user_id, name FROM dashboards WHERE id = $1`, id).
		Scan(&d.ID, &d.UserID, &d.Name); err != nil {
		return nil, err
	}

	snapshotName, err := s.dashboardNameAt(ctx, id, d.Name, at)
	if err != nil {
		return nil, err
	}
	panelInfos, err := s.dashboardPanelsAt(ctx, id, at)
	if err != nil {
		return nil, err
	}
	// Notes aren't versioned dimension history like name/membership/status —
	// there's no meaningful "note as it was at that time" to reconstruct.
	// Show the panel's current note instead of silently dropping it, so it
	// doesn't disappear just because the user is looking at a historical
	// snapshot (a still-current panel's note is still relevant context).
	currentNotes, err := s.currentPanelNotes(ctx, id)
	if err != nil {
		return nil, err
	}
	panelInfoByID := make(map[int64]snapshotPanelInfo, len(panelInfos))
	buckets := make(map[int64]*snapshotPanelBucket, len(panelInfos))
	panelOrder := make([]int64, 0, len(panelInfos))
	for _, info := range panelInfos {
		panelInfoByID[info.ID] = info
		buckets[info.ID] = &snapshotPanelBucket{
			panel: domain.Panel{
				ID:          info.ID,
				DashboardID: d.ID,
				Name:        info.Name,
				Note:        currentNotes[info.ID],
				SortOrder:   info.SortOrder,
			},
		}
		panelOrder = append(panelOrder, info.ID)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			dh.device_id,
			dh.target_id,
			COALESCE(dh.panel_id, live_d.panel_id, 0),
			dh.device_name,
			COALESCE(dh.panel_name, ''),
			COALESCE(dh.device_type, ''),
			COALESCE(dh.is_critical, FALSE),
			COALESCE(dh.is_muted, FALSE),
			ph.status,
			COALESCE(ph.quality, 'GOOD'),
			ph.latency_ms,
			ph.packet_loss_pct::FLOAT8,
			ph.jitter_ms,
			ph.checked_at,
			COALESCE(dh.target_ip, host(t.ip)),
			lu.last_up_at,
			ld.last_down_at,
			dh.sort_order,
			live_d.sort_order
		FROM device_dimension_history dh
		LEFT JOIN targets t ON t.id = dh.target_id
		LEFT JOIN devices live_d ON live_d.id = dh.device_id
		LEFT JOIN panels live_p ON live_p.id = live_d.panel_id
		LEFT JOIN LATERAL (
			SELECT status, quality, latency_ms, packet_loss_pct, jitter_ms, checked_at
			FROM ping_history
			WHERE target_id = dh.target_id
			  AND checked_at <= $1
			ORDER BY checked_at DESC
			LIMIT 1
		) ph ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_up_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = dh.target_id
			  AND l.new_value->>'status' = 'UP'
			  AND l.timestamp <= $1
			ORDER BY l.timestamp DESC
			LIMIT 1
		) lu ON TRUE
		LEFT JOIN LATERAL (
			SELECT l.timestamp AS last_down_at
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = dh.target_id
			  AND l.new_value->>'status' = 'DOWN'
			  AND l.timestamp <= $1
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ld ON TRUE
		WHERE dh.user_id = $2
		  AND COALESCE(dh.dashboard_id, live_p.dashboard_id) = $3
		  AND dh.valid_from <= $1
		  AND (dh.valid_until IS NULL OR dh.valid_until > $1)
		ORDER BY
			COALESCE(dh.panel_sort_order, 2147483647),
			COALESCE(dh.panel_id, live_d.panel_id, 0),
			COALESCE(dh.sort_order, live_d.sort_order, 2147483647),
			dh.device_name,
			dh.device_id
	`, at, d.UserID, d.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			dev                           domain.Device
			panelID                       int64
			panelName, deviceType         string
			status                        sql.NullString
			quality                       domain.QualityLevel
			latency, jitter               sql.NullInt32
			loss                          sql.NullFloat64
			lastChecked, lastUp, lastDown sql.NullTime
			ip                            sql.NullString
			historySortOrder              sql.NullInt32
			liveSortOrder                 sql.NullInt32
		)
		if err := rows.Scan(
			&dev.ID,
			&dev.TargetID,
			&panelID,
			&dev.Name,
			&panelName,
			&deviceType,
			&dev.IsCritical,
			&dev.NotificationsMuted,
			&status,
			&quality,
			&latency,
			&loss,
			&jitter,
			&lastChecked,
			&ip,
			&lastUp,
			&lastDown,
			&historySortOrder,
			&liveSortOrder,
		); err != nil {
			return nil, err
		}

		if panelID == 0 {
			panelID = syntheticSnapshotPanelID(panelName)
		}

		bucket, ok := buckets[panelID]
		if !ok {
			info, hasPanelInfo := panelInfoByID[panelID]
			sortOrder := len(panelOrder)
			if hasPanelInfo {
				sortOrder = info.SortOrder
				panelName = info.Name
			}
			bucket = &snapshotPanelBucket{
				panel: domain.Panel{
					ID:          panelID,
					DashboardID: d.ID,
					Name:        panelName,
					Note:        currentNotes[panelID],
					SortOrder:   sortOrder,
				},
			}
			buckets[panelID] = bucket
			panelOrder = append(panelOrder, panelID)
		}

		dev.PanelID = bucket.panel.ID
		dev.UserID = d.UserID
		dev.Type = deviceType
		dev.SortOrder = len(bucket.devices)
		if historySortOrder.Valid {
			dev.SortOrder = int(historySortOrder.Int32)
		} else if liveSortOrder.Valid {
			dev.SortOrder = int(liveSortOrder.Int32)
		}
		if status.Valid {
			dev.Status = status.String
		} else {
			dev.Status = domain.StatusUnknown
		}
		dev.Quality = domain.NormalizeQuality(quality)
		if latency.Valid {
			v := int(latency.Int32)
			dev.LatencyMs = &v
		}
		if loss.Valid {
			v := float32(loss.Float64)
			dev.Loss = &v
		}
		if jitter.Valid {
			v := int(jitter.Int32)
			dev.JitterMs = &v
		}
		if lastChecked.Valid {
			t := lastChecked.Time
			dev.LastCheckedAt = &t
		}
		if lastUp.Valid {
			t := lastUp.Time
			dev.LastUpAt = &t
		}
		if lastDown.Valid {
			t := lastDown.Time
			dev.LastDownAt = &t
		}
		if ip.Valid {
			dev.IP = ip.String
		}
		bucket.devices = append(bucket.devices, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Both sorts below tie-break by ID, matching the live ORDER BY sort_order,
	// id used by GetDashboardWithPanelsAndDevices/listDevicesForPanel — not by
	// name. Tie-breaking by name made the historical order fall back to
	// alphabetical whenever multiple panels/devices shared a sort_order (e.g.
	// still at the default 0, which is common for panels/devices that were
	// never explicitly reordered), diverging from what the live view has
	// always shown for them.
	panels := make([]domain.Panel, 0, len(buckets))
	for _, panelID := range panelOrder {
		bucket := buckets[panelID]
		sort.SliceStable(bucket.devices, func(i, j int) bool {
			if bucket.devices[i].SortOrder == bucket.devices[j].SortOrder {
				return bucket.devices[i].ID < bucket.devices[j].ID
			}
			return bucket.devices[i].SortOrder < bucket.devices[j].SortOrder
		})
		bucket.panel.Devices = bucket.devices
		panels = append(panels, bucket.panel)
	}
	sort.SliceStable(panels, func(i, j int) bool {
		if panels[i].SortOrder == panels[j].SortOrder {
			return panels[i].ID < panels[j].ID
		}
		return panels[i].SortOrder < panels[j].SortOrder
	})

	d.Name = snapshotName
	d.Panels = panels
	return &d, nil
}

// currentPanelNotes returns each still-existing panel's current note, keyed
// by panel ID. Notes have no history of their own (see GetDashboardSnapshotAt's
// comment), so a historical snapshot shows the panel's current note rather
// than omitting it — a panel deleted since at simply has no entry here.
func (s *Store) currentPanelNotes(ctx context.Context, dashboardID int64) (map[int64]*string, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, note FROM panels WHERE dashboard_id = $1`, dashboardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	notes := make(map[int64]*string)
	for rows.Next() {
		var id int64
		var note *string
		if err := rows.Scan(&id, &note); err != nil {
			return nil, err
		}
		notes[id] = note
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return notes, nil
}

func (s *Store) dashboardNameAt(ctx context.Context, id int64, currentName string, at time.Time) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE((
			SELECT l.previous_value->>'name'
			FROM logs l
			WHERE l.entity_type = 'dashboard'
			  AND l.entity_id = $1
			  AND l.action_type = 'update'
			  AND l.timestamp > $2
			  AND l.previous_value ? 'name'
			ORDER BY l.timestamp ASC
			LIMIT 1
		), $3)
	`, id, at, currentName).Scan(&name)
	return name, err
}

func (s *Store) dashboardPanelsAt(ctx context.Context, dashboardID int64, at time.Time) ([]snapshotPanelInfo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			ph.panel_id,
			COALESCE(ph.sort_order, 2147483647),
			COALESCE((
				SELECT l.previous_value->>'name'
				FROM logs l
				WHERE l.entity_type = 'panel'
				  AND l.entity_id = ph.panel_id
				  AND l.action_type = 'update'
				  AND l.timestamp > $2
				  AND l.previous_value ? 'name'
				ORDER BY l.timestamp ASC
				LIMIT 1
			), ph.panel_name) AS snapshot_name
		FROM panel_dimension_history ph
		WHERE ph.dashboard_id = $1
		  AND ph.valid_from <= $2
		  AND (ph.valid_until IS NULL OR ph.valid_until > $2)
		  AND NOT EXISTS (
		      SELECT 1
		      FROM logs l
		      WHERE l.entity_type = 'panel'
		        AND l.entity_id = ph.panel_id
		        AND l.action_type = 'create'
		        AND l.timestamp > $2
		  )
		ORDER BY COALESCE(ph.sort_order, 2147483647), ph.panel_id
	`, dashboardID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]snapshotPanelInfo, 0)
	for rows.Next() {
		var info snapshotPanelInfo
		if err := rows.Scan(&info.ID, &info.SortOrder, &info.Name); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	orderAt, err := s.dashboardPanelOrderFromLogsAt(ctx, dashboardID, at)
	if err != nil {
		return nil, err
	}
	if len(orderAt) > 0 {
		for i := range out {
			if sortOrder, ok := orderAt[out[i].ID]; ok {
				out[i].SortOrder = sortOrder
			}
		}
		// Tie-break by ID, matching the live ORDER BY sort_order, id used by
		// GetDashboardWithPanelsAndDevices — not by name, which used to make
		// the historical order fall back to alphabetical whenever multiple
		// panels shared a sort_order (e.g. all still at the default 0),
		// diverging from what the live view has always shown for them.
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].SortOrder == out[j].SortOrder {
				return out[i].ID < out[j].ID
			}
			return out[i].SortOrder < out[j].SortOrder
		})
	}
	return out, nil
}

func (s *Store) dashboardPanelOrderFromLogsAt(ctx context.Context, dashboardID int64, at time.Time) (map[int64]int, error) {
	var panelIDsJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT previous_value->'panel_ids'
		FROM logs
		WHERE entity_type = 'dashboard'
		  AND entity_id = $1
		  AND action_type = 'update'
		  AND timestamp > $2
		  AND previous_value ? 'panel_ids'
		ORDER BY timestamp ASC
		LIMIT 1
	`, dashboardID, at).Scan(&panelIDsJSON)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	var rawIDs []int64
	if err := json.Unmarshal(panelIDsJSON, &rawIDs); err != nil {
		return nil, err
	}

	out := make(map[int64]int, len(rawIDs))
	for sortOrder, panelID := range rawIDs {
		out[panelID] = sortOrder
	}
	return out, nil
}

func syntheticSnapshotPanelID(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	id := int64(h.Sum64() & 0x3fffffffffffffff)
	if id == 0 {
		id = 1
	}
	return -id
}
