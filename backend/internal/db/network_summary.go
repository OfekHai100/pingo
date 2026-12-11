package db

import (
	"context"
	"fmt"
	"time"
)

// NetworkSummaryParams controls what to fetch and who can see it.
type NetworkSummaryParams struct {
	UserID       int64
	IsAdmin      bool
	From         time.Time
	To           time.Time
	ExcludeMuted bool
}

// StatusChangeEntry is a single status transition event under a device.
type StatusChangeEntry struct {
	Timestamp       time.Time `json:"timestamp"`
	PreviousStatus  string    `json:"previous_status"`
	NewStatus       string    `json:"new_status"`
	PreviousQuality string    `json:"previous_quality"`
	NewQuality      string    `json:"new_quality"`
	// OneBeforeHop is the last-reachable-before-failure traceroute hop
	// resolved for this transition (empty unless one was found).
	OneBeforeHop string `json:"one_before_hop,omitempty"`
}

// DeviceSummary holds all status changes for one named device in the window.
type DeviceSummary struct {
	ID         int64               `json:"id"`
	Name       string              `json:"name"`
	IP         string              `json:"ip"`
	IsCritical bool                `json:"is_critical"`
	Changes    []StatusChangeEntry `json:"changes"`
}

// PanelSummary groups devices within a panel.
type PanelSummary struct {
	ID      int64           `json:"id"`
	Name    string          `json:"name"`
	Devices []DeviceSummary `json:"devices"`
}

// DashboardSummary groups panels within a dashboard.
type DashboardSummary struct {
	ID     int64          `json:"id"`
	Name   string         `json:"name"`
	Panels []PanelSummary `json:"panels"`
}

// NetworkSummaryResult is the full response for the network-summary endpoint.
type NetworkSummaryResult struct {
	From              time.Time          `json:"from"`
	To                time.Time          `json:"to"`
	TotalChanges      int                `json:"total_changes"`
	DevicesDown       int                `json:"devices_down"`
	DevicesFlickering int                `json:"devices_flickering"`
	DevicesRecovered  int                `json:"devices_recovered"`
	CriticalAffected  int                `json:"critical_affected"`
	Dashboards        []DashboardSummary `json:"dashboards"`
	// HostNetworkEvents are gateway/domain-controller status transitions
	// (the monitoring host's own connectivity, not a device) that occurred
	// within [From, To] — see ListHostNetworkHistoryBetween.
	HostNetworkEvents []HostNetworkHistoryRow `json:"host_network_events"`
}

type nsScanRow struct {
	LogID         int64
	Timestamp     time.Time
	TargetID      int64
	IP            string
	PrevStatus    string
	NewStatus     string
	PrevQuality   string
	NewQuality    string
	OneBeforeHop  string
	DeviceName    string
	PanelName     string
	DashboardName string
	IsCritical    bool
	PanelID       int64
	DashboardID   int64
}

// GetNetworkSummary returns status-change events in [from, to] grouped by
// dashboard → panel → device, respecting per-user visibility rules.
func (s *Store) GetNetworkSummary(ctx context.Context, p NetworkSummaryParams) (*NetworkSummaryResult, error) {
	b := &shqb{}

	fromP := b.p(p.From)
	toP := b.p(p.To)

	visCond := deviceVisibilityCond(b, p.IsAdmin, p.UserID)

	mutedCond := ""
	if p.ExcludeMuted {
		mutedCond = "AND NOT (dx.notifications_muted OR (dx.notifications_muted_until IS NOT NULL AND dx.notifications_muted_until > now()))"
	}

	q := fmt.Sprintf(`
SELECT
  l.id,
  l.timestamp,
  l.entity_id                              AS target_id,
  host(t.ip)                               AS ip,
  COALESCE(l.previous_value->>'status',  '') AS prev_status,
  COALESCE(l.new_value->>'status',       '') AS new_status,
  COALESCE(l.previous_value->>'quality', '') AS prev_quality,
  COALESCE(l.new_value->>'quality',      '') AS new_quality,
  COALESCE(l.new_value->'one_before'->>'address', '') AS one_before_hop,
  dx.name                                  AS device_name,
  px.name                                  AS panel_name,
  dbx.name                                 AS dashboard_name,
  COALESCE(dx.is_critical, false)          AS is_critical,
  px.id                                    AS panel_id,
  dbx.id                                   AS dashboard_id
FROM logs l
JOIN targets  t   ON t.id   = l.entity_id
JOIN devices  dx  ON dx.target_id = l.entity_id
JOIN panels   px  ON px.id  = dx.panel_id
JOIN dashboards dbx ON dbx.id = px.dashboard_id
WHERE l.entity_type  = 'target'
  AND l.action_type  = 'status_change'
  AND l.timestamp   >= %s
  AND l.timestamp   <= %s
  AND (%s)
  %s
ORDER BY dbx.name, px.name, dx.name, l.timestamp
`, fromP, toP, visCond, mutedCond)

	rows, err := s.pool.Query(ctx, q, b.args...)
	if err != nil {
		return nil, fmt.Errorf("network summary query: %w", err)
	}
	defer rows.Close()

	var flat []nsScanRow
	for rows.Next() {
		var r nsScanRow
		if err := rows.Scan(
			&r.LogID, &r.Timestamp, &r.TargetID, &r.IP,
			&r.PrevStatus, &r.NewStatus, &r.PrevQuality, &r.NewQuality, &r.OneBeforeHop,
			&r.DeviceName, &r.PanelName, &r.DashboardName, &r.IsCritical,
			&r.PanelID, &r.DashboardID,
		); err != nil {
			return nil, fmt.Errorf("network summary scan: %w", err)
		}
		flat = append(flat, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("network summary rows: %w", err)
	}

	result := buildNetworkSummaryResult(p.From, p.To, flat)

	hostEvents, err := s.ListHostNetworkHistoryBetween(ctx, p.From, p.To)
	if err != nil {
		return nil, fmt.Errorf("network summary host network events: %w", err)
	}
	result.HostNetworkEvents = hostEvents

	return result, nil
}

type deviceKey struct{ db, panel, dev string }

func buildNetworkSummaryResult(from, to time.Time, flat []nsScanRow) *NetworkSummaryResult {
	res := &NetworkSummaryResult{
		From:       from,
		To:         to,
		Dashboards: []DashboardSummary{},
	}
	if len(flat) == 0 {
		return res
	}

	// High-level counts: deduplicate by target_id so a single IP counted once.
	seenLogs := map[int64]bool{}
	seenDown := map[int64]bool{}
	seenFlickering := map[int64]bool{}
	seenRecovered := map[int64]bool{}
	seenCritical := map[int64]bool{}

	for _, r := range flat {
		seenLogs[r.LogID] = true
		switch r.NewStatus {
		case "DOWN":
			seenDown[r.TargetID] = true
		case "FLICKERING":
			seenFlickering[r.TargetID] = true
		case "UP":
			if r.PrevStatus != "UP" && r.PrevStatus != "" {
				seenRecovered[r.TargetID] = true
			}
		}
		if r.IsCritical {
			seenCritical[r.TargetID] = true
		}
	}

	res.TotalChanges = len(seenLogs)
	res.DevicesDown = len(seenDown)
	res.DevicesFlickering = len(seenFlickering)
	res.DevicesRecovered = len(seenRecovered)
	res.CriticalAffected = len(seenCritical)

	// Build the grouped hierarchy preserving SQL ORDER BY order.
	type dpKey struct{ db, panel string }

	var dbOrder []string
	dbSeen := map[string]bool{}
	dbIDMap := map[string]int64{}
	panelOrder := map[string][]string{}
	panelSeen := map[string]map[string]bool{}
	panelIDMap := map[dpKey]int64{}
	devOrder := map[dpKey][]deviceKey{}
	devSeen := map[dpKey]map[deviceKey]bool{}
	devIP := map[deviceKey]string{}
	devIDMap := map[deviceKey]int64{}
	devCritical := map[deviceKey]bool{}
	devChanges := map[deviceKey][]StatusChangeEntry{}

	for _, r := range flat {
		dk := deviceKey{r.DashboardName, r.PanelName, r.DeviceName}
		dp := dpKey{r.DashboardName, r.PanelName}

		if !dbSeen[r.DashboardName] {
			dbOrder = append(dbOrder, r.DashboardName)
			dbSeen[r.DashboardName] = true
			dbIDMap[r.DashboardName] = r.DashboardID
			panelSeen[r.DashboardName] = map[string]bool{}
		}
		if !panelSeen[r.DashboardName][r.PanelName] {
			panelOrder[r.DashboardName] = append(panelOrder[r.DashboardName], r.PanelName)
			panelSeen[r.DashboardName][r.PanelName] = true
			panelIDMap[dp] = r.PanelID
			devSeen[dp] = map[deviceKey]bool{}
		}
		if !devSeen[dp][dk] {
			devOrder[dp] = append(devOrder[dp], dk)
			devSeen[dp][dk] = true
			devIP[dk] = r.IP
			devIDMap[dk] = r.TargetID
			devCritical[dk] = r.IsCritical
		}
		devChanges[dk] = append(devChanges[dk], StatusChangeEntry{
			Timestamp:       r.Timestamp,
			PreviousStatus:  r.PrevStatus,
			NewStatus:       r.NewStatus,
			PreviousQuality: r.PrevQuality,
			NewQuality:      r.NewQuality,
			OneBeforeHop:    r.OneBeforeHop,
		})
	}

	for _, dbName := range dbOrder {
		dbSum := DashboardSummary{ID: dbIDMap[dbName], Name: dbName, Panels: []PanelSummary{}}
		for _, panelName := range panelOrder[dbName] {
			dp := dpKey{dbName, panelName}
			pSum := PanelSummary{ID: panelIDMap[dp], Name: panelName, Devices: []DeviceSummary{}}
			for _, dk := range devOrder[dp] {
				pSum.Devices = append(pSum.Devices, DeviceSummary{
					ID:         devIDMap[dk],
					Name:       dk.dev,
					IP:         devIP[dk],
					IsCritical: devCritical[dk],
					Changes:    devChanges[dk],
				})
			}
			dbSum.Panels = append(dbSum.Panels, pSum)
		}
		res.Dashboards = append(res.Dashboards, dbSum)
	}

	return res
}
