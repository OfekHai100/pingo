package db

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CorrelationWindow mirrors sched.correlationWindow (backend/internal/sched/correlation.go)
// — keep in sync if that constant changes. Historical UP→DOWN/FLICKERING
// transitions that share a traceroute hop within this window of each other
// are grouped into one correlated-outage event, the same rule the live
// correlated_outage notification uses.
const CorrelationWindow = 90 * time.Second

// CorrelatedOutageDevice names one device alias involved in a correlated
// outage. Mirrors ws.CorrelatedDevice's JSON shape so the frontend can render
// historical events with the exact same component as the live notification.
type CorrelatedOutageDevice struct {
	DeviceID      int64  `json:"device_id"`
	DeviceName    string `json:"device_name"`
	DashboardID   int64  `json:"dashboard_id,omitempty"`
	DashboardName string `json:"dashboard_name,omitempty"`
}

// CorrelatedOutageTarget is one affected IP/target within a correlated
// outage event. Mirrors ws.CorrelatedTarget's JSON shape.
type CorrelatedOutageTarget struct {
	IP        string                   `json:"ip"`
	NewStatus string                   `json:"new_status,omitempty"`
	Timestamp time.Time                `json:"timestamp"`
	Devices   []CorrelatedOutageDevice `json:"devices"`
}

// CorrelatedOutageEvent is one historical correlated-outage cluster.
type CorrelatedOutageEvent struct {
	ID         string                   `json:"id"`
	Hop        string                   `json:"hop"`
	HopDevices []CorrelatedOutageDevice `json:"hop_devices,omitempty"`
	Timestamp  time.Time                `json:"timestamp"`
	Targets    []CorrelatedOutageTarget `json:"targets"`
}

type correlatedOutageRow struct {
	Timestamp      time.Time
	TargetID       int64
	IP             string
	NewStatus      string
	Hop            string
	DevicesJSON    []byte
	HopDevicesJSON []byte
}

// ListCorrelatedOutages returns every correlated-outage cluster within
// [from, to] matching f: targets that transitioned from UP to
// DOWN/FLICKERING and share a last-reachable-before-failure traceroute hop
// with at least one other target within CorrelationWindow — mirroring the
// live correlated_outage broadcast (backend/internal/sched/correlation.go)
// and the "תקלה משותפת" finding in the network-summary export
// (backend/internal/api/network_summary_export.go).
func (s *Store) ListCorrelatedOutages(ctx context.Context, f StatusChangeFilters, from, to *time.Time) ([]CorrelatedOutageEvent, error) {
	b := &shqb{}
	conds, _ := buildStatusChangeConditions(b, f)
	conds = append(conds,
		"(l.previous_value->>'status') = 'UP'",
		"(l.new_value->>'status') IN ('DOWN','FLICKERING')",
		"COALESCE(l.new_value->'one_before'->>'address', '') <> ''",
	)
	if from != nil {
		conds = append(conds, "l.timestamp >= "+b.p(*from))
	}
	if to != nil {
		conds = append(conds, "l.timestamp <= "+b.p(*to))
	}
	where := "WHERE " + strings.Join(conds, "\n  AND ")

	// Each device-list subquery has its own local FROM scope, so the dx/px/dbx
	// aliases deviceVisibilityCond expects can be reused verbatim for both the
	// target's own devices and the hop target's devices without colliding.
	ownVis := deviceVisibilityCond(b, f.IsAdmin, f.UserID)
	hopVis := deviceVisibilityCond(b, f.IsAdmin, f.UserID)

	sql := fmt.Sprintf(`
SELECT
  l.timestamp,
  l.entity_id AS target_id,
  host(t.ip) AS ip,
  l.new_value->>'status' AS new_status,
  l.new_value->'one_before'->>'address' AS hop,
  COALESCE((
    SELECT json_agg(json_build_object(
      'device_id', dx.id, 'device_name', dx.name,
      'dashboard_id', dbx.id, 'dashboard_name', dbx.name
    ) ORDER BY dx.name)
    FROM devices dx JOIN panels px ON px.id = dx.panel_id JOIN dashboards dbx ON dbx.id = px.dashboard_id
    WHERE dx.target_id = l.entity_id AND (%[2]s)
  ), '[]') AS devices_json,
  COALESCE((
    SELECT json_agg(json_build_object(
      'device_id', dx.id, 'device_name', dx.name,
      'dashboard_id', dbx.id, 'dashboard_name', dbx.name
    ) ORDER BY dx.name)
    FROM targets ht
    JOIN devices dx ON dx.target_id = ht.id
    JOIN panels px ON px.id = dx.panel_id
    JOIN dashboards dbx ON dbx.id = px.dashboard_id
    WHERE ht.ip = (l.new_value->'one_before'->>'address')::inet AND (%[3]s)
  ), '[]') AS hop_devices_json
FROM logs l
JOIN targets t ON t.id = l.entity_id
%[1]s
ORDER BY l.timestamp
`, where, ownVis, hopVis)

	rows, err := s.pool.Query(ctx, sql, b.args...)
	if err != nil {
		return nil, fmt.Errorf("correlated outages query: %w", err)
	}
	defer rows.Close()

	var flat []correlatedOutageRow
	for rows.Next() {
		var r correlatedOutageRow
		if err := rows.Scan(&r.Timestamp, &r.TargetID, &r.IP, &r.NewStatus, &r.Hop, &r.DevicesJSON, &r.HopDevicesJSON); err != nil {
			return nil, fmt.Errorf("correlated outages scan: %w", err)
		}
		flat = append(flat, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return clusterCorrelatedOutages(flat), nil
}

// clusterCorrelatedOutages groups transitions sharing a hop within
// CorrelationWindow of each other, mirroring correlationTracker's live
// grouping rule, and keeps only clusters with 2+ distinct targets.
func clusterCorrelatedOutages(flat []correlatedOutageRow) []CorrelatedOutageEvent {
	sort.Slice(flat, func(i, j int) bool {
		if flat[i].Hop != flat[j].Hop {
			return flat[i].Hop < flat[j].Hop
		}
		return flat[i].Timestamp.Before(flat[j].Timestamp)
	})

	var events []CorrelatedOutageEvent
	for i := 0; i < len(flat); {
		j := i + 1
		for j < len(flat) && flat[j].Hop == flat[i].Hop && flat[j].Timestamp.Sub(flat[j-1].Timestamp) <= CorrelationWindow {
			j++
		}
		cluster := flat[i:j]
		i = j

		seen := map[int64]bool{}
		var targets []CorrelatedOutageTarget
		for _, r := range cluster {
			if seen[r.TargetID] {
				continue
			}
			seen[r.TargetID] = true
			var devices []CorrelatedOutageDevice
			_ = json.Unmarshal(r.DevicesJSON, &devices)
			targets = append(targets, CorrelatedOutageTarget{
				IP: r.IP, NewStatus: r.NewStatus, Timestamp: r.Timestamp, Devices: devices,
			})
		}
		if len(targets) < 2 {
			continue
		}

		var hopDevices []CorrelatedOutageDevice
		_ = json.Unmarshal(cluster[0].HopDevicesJSON, &hopDevices)

		events = append(events, CorrelatedOutageEvent{
			ID:         fmt.Sprintf("%s-%d", cluster[0].Hop, cluster[0].Timestamp.Unix()),
			Hop:        cluster[0].Hop,
			HopDevices: hopDevices,
			Timestamp:  cluster[0].Timestamp,
			Targets:    targets,
		})
	}

	// Most recent first — matches how a user browsing history expects to see events.
	sort.Slice(events, func(i, j int) bool { return events[i].Timestamp.After(events[j].Timestamp) })
	return events
}
