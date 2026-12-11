package db

import (
	"context"
	"fmt"

	"pinger/backend/internal/domain"
)

// ScopeDevice holds per-device metadata returned by scope resolution.
// Every row is one visible device alias; multiple rows may share a TargetID.
type ScopeDevice struct {
	DeviceID      int64
	DeviceName    string
	TargetID      int64
	IsCritical    bool
	IsMuted       bool
	PanelID       int64
	PanelName     string
	DashboardID   int64
	DashboardName string
	UserID        int64 // dashboard owner
}

// ResolvedScope is the output of ResolveScope.
type ResolvedScope struct {
	// Devices lists every visible device alias (one entry per device row).
	// Multiple entries may share a TargetID — preserve all for report_dimension_snapshots.
	Devices []ScopeDevice
	// TargetIDs is the deduplicated list of unique target IDs for analytics.
	// Ordering follows first-seen order in the Devices slice.
	TargetIDs []int64
}

// ResolveScope resolves scope for (userID, isAdmin) using the Prompt 2 visibility
// rules. Explicitly requested IDs that are not visible return
// domain.ErrHiddenScopeIDs. An empty resolution returns domain.ErrEmptyScope.
//
// The "never broaden" contract: if the caller requests IDs [1,2,3] and ID 3 is
// hidden, the call fails — it does NOT return a subset [1,2].
func (s *Store) ResolveScope(ctx context.Context, scope domain.ReportScope, userID int64, isAdmin bool) (*ResolvedScope, error) {
	b := &shqb{}
	vis := deviceVisibilityCond(b, isAdmin, userID)

	// Scope filter and set of explicitly requested IDs (for hidden-ID detection).
	var scopeFilter string
	var requestedIDs map[int64]bool

	switch scope.Kind {
	case domain.ScopeKindDashboard:
		if len(scope.DashboardIDs) == 0 {
			return nil, domain.ErrEmptyScope
		}
		scopeFilter = fmt.Sprintf("dbx.id = ANY(%s)", b.p(scope.DashboardIDs))
		requestedIDs = int64Set(scope.DashboardIDs)

	case domain.ScopeKindPanel:
		if len(scope.PanelIDs) == 0 {
			return nil, domain.ErrEmptyScope
		}
		scopeFilter = fmt.Sprintf("px.id = ANY(%s)", b.p(scope.PanelIDs))
		requestedIDs = int64Set(scope.PanelIDs)

	case domain.ScopeKindDevice:
		if len(scope.DeviceIDs) == 0 {
			return nil, domain.ErrEmptyScope
		}
		scopeFilter = fmt.Sprintf("d.id = ANY(%s)", b.p(scope.DeviceIDs))
		requestedIDs = int64Set(scope.DeviceIDs)

	default: // ScopeKindAll
		scopeFilter = "TRUE"
	}

	q := fmt.Sprintf(`
SELECT
    d.id, d.name, d.target_id, d.is_critical,
    (d.notifications_muted
     OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
    px.id, COALESCE(px.name, ''),
    dbx.id, COALESCE(dbx.name, ''), dbx.user_id
FROM devices d
JOIN panels px      ON px.id  = d.panel_id
JOIN dashboards dbx ON dbx.id = px.dashboard_id
WHERE (%s)
  AND (%s)
ORDER BY d.target_id, d.id`, vis, scopeFilter)

	rows, err := s.pool.Query(ctx, q, b.args...)
	if err != nil {
		return nil, fmt.Errorf("ResolveScope query: %w", err)
	}
	defer rows.Close()

	var devices []ScopeDevice
	// seenForScope tracks which requested entity IDs produced at least one row.
	seenForScope := map[int64]bool{}
	// seenTargets tracks insertion order for deduplicated TargetIDs.
	seenTargets := map[int64]struct{}{}
	var targetIDs []int64

	for rows.Next() {
		var d ScopeDevice
		if err := rows.Scan(
			&d.DeviceID, &d.DeviceName, &d.TargetID, &d.IsCritical, &d.IsMuted,
			&d.PanelID, &d.PanelName,
			&d.DashboardID, &d.DashboardName, &d.UserID,
		); err != nil {
			return nil, fmt.Errorf("ResolveScope scan: %w", err)
		}
		devices = append(devices, d)

		// Track which entity ID in the requested set returned this row.
		switch scope.Kind {
		case domain.ScopeKindDashboard:
			seenForScope[d.DashboardID] = true
		case domain.ScopeKindPanel:
			seenForScope[d.PanelID] = true
		case domain.ScopeKindDevice:
			seenForScope[d.DeviceID] = true
		}

		// Deduplicate target IDs.
		if _, ok := seenTargets[d.TargetID]; !ok {
			seenTargets[d.TargetID] = struct{}{}
			targetIDs = append(targetIDs, d.TargetID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ResolveScope rows: %w", err)
	}

	// Reject when any explicitly requested ID returned no visible rows.
	for id := range requestedIDs {
		if !seenForScope[id] {
			return nil, domain.ErrHiddenScopeIDs
		}
	}

	if len(devices) == 0 {
		return nil, domain.ErrEmptyScope
	}

	return &ResolvedScope{Devices: devices, TargetIDs: targetIDs}, nil
}

// int64Set converts a slice to a presence set.
func int64Set(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}
