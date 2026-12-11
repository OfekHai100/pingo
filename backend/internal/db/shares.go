package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"pinger/backend/internal/domain"
)

// CreateShare creates or upserts a share.  sharedToUserID==nil means "all users".
func (s *Store) CreateShare(ctx context.Context, entityType string, entityID, ownerUserID int64, sharedToUserID *int64) (domain.Share, error) {
	var share domain.Share
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shares (entity_type, entity_id, owner_user_id, shared_to_user_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING
		RETURNING id, entity_type, entity_id, owner_user_id, shared_to_user_id, created_at
	`, entityType, entityID, ownerUserID, sharedToUserID).
		Scan(&share.ID, &share.EntityType, &share.EntityID,
			&share.OwnerUserID, &share.SharedToUserID, &share.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// ON CONFLICT DO NOTHING — row already exists, fetch it
			err2 := s.pool.QueryRow(ctx, `
				SELECT id, entity_type, entity_id, owner_user_id, shared_to_user_id, created_at
				FROM shares
				WHERE entity_type = $1 AND entity_id = $2
				  AND (shared_to_user_id = $3 OR (shared_to_user_id IS NULL AND $3::BIGINT IS NULL))
			`, entityType, entityID, sharedToUserID).
				Scan(&share.ID, &share.EntityType, &share.EntityID,
					&share.OwnerUserID, &share.SharedToUserID, &share.CreatedAt)
			if err2 != nil {
				return domain.Share{}, err2
			}
			return share, nil
		}
		return domain.Share{}, err
	}
	return share, nil
}

// DeleteShare removes a share by ID, verifying the caller owns it (or is admin).
func (s *Store) DeleteShare(ctx context.Context, shareID, requestingUserID int64, isAdmin bool) error {
	var ownerUserID int64
	err := s.pool.QueryRow(ctx, `SELECT owner_user_id FROM shares WHERE id = $1`, shareID).
		Scan(&ownerUserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgx.ErrNoRows
		}
		return err
	}
	if !isAdmin && ownerUserID != requestingUserID {
		return errors.New("forbidden")
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM shares WHERE id = $1`, shareID)
	return err
}

// ListSharesForEntity returns all shares for a given entity, including the recipient username.
func (s *Store) ListSharesForEntity(ctx context.Context, entityType string, entityID int64) ([]domain.Share, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.entity_type, s.entity_id, s.owner_user_id, s.shared_to_user_id, s.created_at,
		       COALESCE(u.username, '') AS shared_to_username
		FROM shares s
		LEFT JOIN users u ON u.id = s.shared_to_user_id
		WHERE s.entity_type = $1 AND s.entity_id = $2
		ORDER BY s.created_at
	`, entityType, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	shares := make([]domain.Share, 0)
	for rows.Next() {
		var sh domain.Share
		if err := rows.Scan(&sh.ID, &sh.EntityType, &sh.EntityID, &sh.OwnerUserID,
			&sh.SharedToUserID, &sh.CreatedAt, &sh.SharedToUsername); err != nil {
			return nil, err
		}
		shares = append(shares, sh)
	}
	return shares, rows.Err()
}

// GetUserDashboardAccessLevel determines what level of access userID has to dashboardID.
// Returns ("full", nil, nil) for owner/dashboard-share/panel-share-all,
//
//	("panel", []panelIDs, nil) for panel-level shares only,
//	("none", nil, nil) if no access.
func (s *Store) GetUserDashboardAccessLevel(ctx context.Context, dashboardID, userID int64) (string, []int64, error) {
	pool, err := s.getPool()
	if err != nil {
		return "none", nil, err
	}

	// Check dashboard-level share (includes "all users" variant)
	var count int
	err = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM shares
		WHERE entity_type = 'dashboard' AND entity_id = $1
		  AND (shared_to_user_id = $2 OR shared_to_user_id IS NULL)
	`, dashboardID, userID).Scan(&count)
	if err != nil {
		return "none", nil, err
	}
	if count > 0 {
		return "full", nil, nil
	}

	// Check panel-level shares within this dashboard
	rows, err := pool.Query(ctx, `
		SELECT s.entity_id
		FROM shares s
		JOIN panels p ON p.id = s.entity_id
		WHERE s.entity_type = 'panel'
		  AND p.dashboard_id = $1
		  AND (s.shared_to_user_id = $2 OR s.shared_to_user_id IS NULL)
	`, dashboardID, userID)
	if err != nil {
		return "none", nil, err
	}
	defer rows.Close()

	var panelIDs []int64
	for rows.Next() {
		var pid int64
		if err := rows.Scan(&pid); err != nil {
			return "none", nil, err
		}
		panelIDs = append(panelIDs, pid)
	}
	if err := rows.Err(); err != nil {
		return "none", nil, err
	}
	if len(panelIDs) > 0 {
		return "panel", panelIDs, nil
	}
	return "none", nil, nil
}

// GetMyShares returns all entities the given user is sharing, grouped by entity.
func (s *Store) GetMyShares(ctx context.Context, ownerUserID int64) ([]domain.ShareGroup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			s.entity_type,
			s.entity_id,
			CASE s.entity_type
				WHEN 'dashboard' THEN COALESCE(d.name, '')
				WHEN 'panel'     THEN COALESCE(p.name, '')
				ELSE ''
			END AS entity_name,
			CASE s.entity_type
				WHEN 'panel' THEN COALESCE(dd.name, '')
				ELSE ''
			END AS dashboard_name,
			CASE s.entity_type
				WHEN 'panel' THEN COALESCE(p.dashboard_id, 0)
				ELSE 0
			END AS dashboard_id,
			s.id AS share_id,
			s.shared_to_user_id,
			COALESCE(u.username, '') AS shared_to_username,
			s.created_at
		FROM shares s
		LEFT JOIN dashboards d  ON d.id = s.entity_id AND s.entity_type = 'dashboard'
		LEFT JOIN panels p      ON p.id = s.entity_id AND s.entity_type = 'panel'
		LEFT JOIN dashboards dd ON dd.id = p.dashboard_id
		LEFT JOIN users u       ON u.id = s.shared_to_user_id
		WHERE s.owner_user_id = $1
		ORDER BY s.entity_type, entity_name, s.created_at
	`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type key struct {
		entityType string
		entityID   int64
	}
	order := make([]key, 0)
	groups := make(map[key]*domain.ShareGroup)

	for rows.Next() {
		var (
			entityType, entityName, dashboardName string
			entityID, dashboardID                 int64
			shareID                               int64
			sharedToUserID                        *int64
			sharedToUsername                      string
			createdAt                             interface{}
		)
		if err := rows.Scan(&entityType, &entityID, &entityName, &dashboardName, &dashboardID,
			&shareID, &sharedToUserID, &sharedToUsername, &createdAt); err != nil {
			return nil, err
		}
		k := key{entityType, entityID}
		if _, ok := groups[k]; !ok {
			groups[k] = &domain.ShareGroup{
				EntityType:    entityType,
				EntityID:      entityID,
				EntityName:    entityName,
				DashboardName: dashboardName,
				DashboardID:   dashboardID,
				Shares:        []domain.Share{},
			}
			order = append(order, k)
		}
		var t interface{}
		_ = t
		sh := domain.Share{
			ID:               shareID,
			EntityType:       entityType,
			EntityID:         entityID,
			OwnerUserID:      ownerUserID,
			SharedToUserID:   sharedToUserID,
			SharedToUsername: sharedToUsername,
		}
		groups[k].Shares = append(groups[k].Shares, sh)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]domain.ShareGroup, 0, len(order))
	for _, k := range order {
		result = append(result, *groups[k])
	}
	return result, nil
}

// GetSharedWithMe returns all dashboards shared with userID, with panels filtered
// to only those the user has access to.  Admins should use ListAllDashboards instead.
func (s *Store) GetSharedWithMe(ctx context.Context, userID int64) ([]domain.Dashboard, error) {
	// Collect all dashboard IDs accessible via dashboard-level shares.
	dashRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT d.id
		FROM shares s
		JOIN dashboards d ON d.id = s.entity_id
		WHERE s.entity_type = 'dashboard'
		  AND d.user_id != $1
		  AND (s.shared_to_user_id = $1 OR s.shared_to_user_id IS NULL)
	`, userID)
	if err != nil {
		return nil, err
	}
	fullDashIDs := make(map[int64]struct{})
	for dashRows.Next() {
		var id int64
		if err := dashRows.Scan(&id); err != nil {
			dashRows.Close()
			return nil, err
		}
		fullDashIDs[id] = struct{}{}
	}
	dashRows.Close()

	// Panel-level shares — resolve their parent dashboards.
	panelRows, err := s.pool.Query(ctx, `
		SELECT s.entity_id, p.dashboard_id
		FROM shares s
		JOIN panels p ON p.id = s.entity_id
		JOIN dashboards d ON d.id = p.dashboard_id
		WHERE s.entity_type = 'panel'
		  AND d.user_id != $1
		  AND (s.shared_to_user_id = $1 OR s.shared_to_user_id IS NULL)
	`, userID)
	if err != nil {
		return nil, err
	}
	panelShareMap := make(map[int64][]int64) // dashboardID → []panelIDs
	for panelRows.Next() {
		var panelID, dashID int64
		if err := panelRows.Scan(&panelID, &dashID); err != nil {
			panelRows.Close()
			return nil, err
		}
		// Only track panel shares for dashboards NOT already fully shared.
		if _, full := fullDashIDs[dashID]; !full {
			panelShareMap[dashID] = append(panelShareMap[dashID], panelID)
		}
	}
	panelRows.Close()

	// Union all dashboard IDs we need to load.
	allDashIDs := make(map[int64]struct{})
	for id := range fullDashIDs {
		allDashIDs[id] = struct{}{}
	}
	for id := range panelShareMap {
		allDashIDs[id] = struct{}{}
	}
	if len(allDashIDs) == 0 {
		return []domain.Dashboard{}, nil
	}

	ids := make([]int64, 0, len(allDashIDs))
	for id := range allDashIDs {
		ids = append(ids, id)
	}

	result := make([]domain.Dashboard, 0, len(ids))
	for _, dashID := range ids {
		d, err := s.GetDashboardWithPanelsAndDevices(ctx, dashID)
		if err != nil {
			continue
		}
		// Filter panels for panel-level shares.
		if _, full := fullDashIDs[dashID]; !full {
			allowed := make(map[int64]struct{})
			for _, pid := range panelShareMap[dashID] {
				allowed[pid] = struct{}{}
			}
			filtered := d.Panels[:0]
			for _, p := range d.Panels {
				if _, ok := allowed[p.ID]; ok {
					filtered = append(filtered, p)
				}
			}
			d.Panels = filtered
		}
		d.IsShared = true
		// Fetch owner username.
		var ownerUsername string
		_ = s.pool.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, d.UserID).Scan(&ownerUsername)
		d.OwnerUsername = ownerUsername
		result = append(result, *d)
	}
	return result, nil
}

// ListAllDashboards returns every dashboard with owner info (admin use only).
// Returns only metadata — no panels or devices. Use ListAllDashboardsWithPanels
// when full device/panel data is needed.
func (s *Store) ListAllDashboards(ctx context.Context) ([]domain.Dashboard, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.user_id, d.name, u.username
		FROM dashboards d
		JOIN users u ON u.id = d.user_id
		ORDER BY u.username, d.name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	dashboards := make([]domain.Dashboard, 0)
	for rows.Next() {
		var d domain.Dashboard
		if err := rows.Scan(&d.ID, &d.UserID, &d.Name, &d.OwnerUsername); err != nil {
			return nil, err
		}
		dashboards = append(dashboards, d)
	}
	return dashboards, rows.Err()
}

// ListAllDashboardsWithPanels returns every dashboard with full panel/device data
// and owner username (admin use only).
func (s *Store) ListAllDashboardsWithPanels(ctx context.Context) ([]domain.Dashboard, error) {
	metas, err := s.ListAllDashboards(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Dashboard, 0, len(metas))
	for _, meta := range metas {
		d, err := s.GetDashboardWithPanelsAndDevices(ctx, meta.ID)
		if err != nil {
			continue
		}
		d.OwnerUsername = meta.OwnerUsername
		result = append(result, *d)
	}
	return result, nil
}
