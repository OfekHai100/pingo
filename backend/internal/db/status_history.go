package db

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	statusHistoryDefaultLimit = 500
	statusHistoryMaxLimit     = 1000
)

// StatusHistoryParams holds all server-side filter and pagination options for
// the /api/status-history endpoint.
type StatusHistoryParams struct {
	UserID             int64
	IsAdmin            bool
	From               *time.Time
	To                 *time.Time
	Search             string   // substring match across IP, status, device/panel/dashboard names
	CriticalOnly       bool     // only targets that have at least one critical device
	StatusOnly         bool     // only rows where status actually changed (not quality-only)
	ExcludeMuted       bool     // exclude targets whose devices are all muted
	Transitions        []string // e.g. ["UP→DOWN", "FLICKERING→DOWN"]
	QualityTransitions []string // e.g. ["GOOD→DEGRADED", "DEGRADED→BAD"]
	Dashboards         []string // dashboard names to filter on
	Panels             []string // panel names to filter on
	Limit              int
	Offset             int
}

// StatusHistoryRow is one enriched status-change record returned to the client.
type StatusHistoryRow struct {
	ID                int64     `json:"id"`
	Timestamp         time.Time `json:"timestamp"`
	TargetID          int64     `json:"target_id"`
	IP                string    `json:"ip"`
	PreviousStatus    string    `json:"previous_status"`
	NewStatus         string    `json:"new_status"`
	PreviousQuality   string    `json:"previous_quality"`
	NewQuality        string    `json:"new_quality"`
	DeviceNames       []string  `json:"device_names"`
	DeviceIDs         []int64   `json:"device_ids"`
	PanelNames        []string  `json:"panel_names"`
	PanelDashboardIDs []int64   `json:"panel_dashboard_ids"`
	DashboardNames    []string  `json:"dashboard_names"`
	DashboardIDs      []int64   `json:"dashboard_ids"`
	HasCriticalDevice bool      `json:"has_critical_device"`
}

// StatusHistoryResult is the paginated response.
type StatusHistoryResult struct {
	Rows           []StatusHistoryRow `json:"rows"`
	Total          int                `json:"total"`
	TotalUniqueIPs int                `json:"total_unique_ips"`
	Offset         int                `json:"offset"`
	Limit          int                `json:"limit"`
}

// shqb (status-history query builder) accumulates positional SQL parameters.
type shqb struct{ args []any }

// p registers v and returns its positional placeholder ("$N").
func (b *shqb) p(v any) string {
	b.args = append(b.args, v)
	return fmt.Sprintf("$%d", len(b.args))
}

// StatusChangeFilters holds every status-change filter *except* the date
// range, shared between ListStatusHistory (the row list) and
// CountStatusChangesSummaryForUser (the summary counters), so the two can
// never drift out of sync on what a given filter means. Date range is
// deliberately excluded: the summary counters define their own fixed periods
// (today/7 days/since Sunday), so a from/to range doesn't apply to them.
type StatusChangeFilters struct {
	UserID             int64
	IsAdmin            bool
	Search             string   // substring match across IP, status, device/panel/dashboard names
	CriticalOnly       bool     // only targets that have at least one critical device
	StatusOnly         bool     // only rows where status actually changed (not quality-only)
	ExcludeMuted       bool     // exclude targets whose devices are all muted
	Transitions        []string // e.g. ["UP→DOWN", "FLICKERING→DOWN"]
	QualityTransitions []string // e.g. ["GOOD→DEGRADED", "DEGRADED→BAD"]
	Dashboards         []string // dashboard names to filter on
	Panels             []string // panel names to filter on
}

// buildStatusChangeConditions appends WHERE conditions (referencing "logs l"
// and "targets t", both must be in scope in the caller's FROM/JOIN) for every
// filter in f. Returns the conditions, plus the positional placeholder used
// for f.UserID ("" if f.IsAdmin, since none is bound) — callers that need the
// same user id again (e.g. a LATERAL visibility check) must reuse this
// placeholder rather than binding a second copy of the same value.
func buildStatusChangeConditions(b *shqb, f StatusChangeFilters) (conds []string, userP string) {
	conds = []string{
		"l.entity_type = 'target'",
		"l.action_type = 'status_change'",
	}

	// Status-only: the status value must have changed (not quality-only)
	if f.StatusOnly {
		conds = append(conds, "(l.previous_value->>'status') IS DISTINCT FROM (l.new_value->>'status')")
	}

	// Transition filter ("PREV→NEW")
	if len(f.Transitions) > 0 {
		tp := b.p(f.Transitions)
		conds = append(conds, fmt.Sprintf(
			"((l.previous_value->>'status')||'→'||(l.new_value->>'status')) = ANY(%s)", tp))
	}

	// Visibility: non-admins see only targets reachable via their dashboards or shares
	if !f.IsAdmin {
		userP = b.p(f.UserID)
		conds = append(conds, fmt.Sprintf(`EXISTS (
    SELECT 1
    FROM   devices     dv
    JOIN   panels      pv  ON pv.id  = dv.panel_id
    JOIN   dashboards  dbv ON dbv.id = pv.dashboard_id
    WHERE  dv.target_id = l.entity_id
      AND  (
             dbv.user_id = %[1]s
             OR EXISTS (SELECT 1 FROM shares sv
                        WHERE sv.entity_type = 'dashboard' AND sv.entity_id = dbv.id
                          AND (sv.shared_to_user_id = %[1]s OR sv.shared_to_user_id IS NULL))
             OR EXISTS (SELECT 1 FROM shares sv
                        WHERE sv.entity_type = 'panel' AND sv.entity_id = pv.id
                          AND (sv.shared_to_user_id = %[1]s OR sv.shared_to_user_id IS NULL))
           )
  )`, userP))
	}

	// Text search across IP, new status, device/panel/dashboard names
	if f.Search != "" {
		sp := b.p("%" + f.Search + "%")
		conds = append(conds, fmt.Sprintf(`(
    host(t.ip) ILIKE %[1]s
    OR (l.new_value->>'status') ILIKE %[1]s
    OR EXISTS (
         SELECT 1
         FROM   devices    ds
         JOIN   panels     ps  ON ps.id  = ds.panel_id
         JOIN   dashboards dbs ON dbs.id = ps.dashboard_id
         WHERE  ds.target_id = l.entity_id
           AND  (ds.name ILIKE %[1]s OR ps.name ILIKE %[1]s OR dbs.name ILIKE %[1]s)
       )
  )`, sp))
	}

	// Critical-only: target must have at least one critical device
	if f.CriticalOnly {
		conds = append(conds,
			"EXISTS (SELECT 1 FROM devices dc WHERE dc.target_id = l.entity_id AND dc.is_critical = true)")
	}

	// Exclude muted: target must have at least one non-muted device
	if f.ExcludeMuted {
		conds = append(conds, `EXISTS (
    SELECT 1 FROM devices dm
    WHERE dm.target_id = l.entity_id
      AND NOT (dm.notifications_muted OR (dm.notifications_muted_until IS NOT NULL AND dm.notifications_muted_until > now()))
  )`)
	}

	// Quality transition filter ("PREV_QUALITY→NEW_QUALITY")
	if len(f.QualityTransitions) > 0 {
		qtp := b.p(f.QualityTransitions)
		conds = append(conds, fmt.Sprintf(
			"(COALESCE(l.previous_value->>'quality','GOOD')||'→'||COALESCE(l.new_value->>'quality','GOOD')) = ANY(%s)", qtp))
	}

	// Dashboard name filter
	if len(f.Dashboards) > 0 {
		dp := b.p(f.Dashboards)
		conds = append(conds, fmt.Sprintf(`EXISTS (
    SELECT 1
    FROM   devices    dd
    JOIN   panels     pd  ON pd.id  = dd.panel_id
    JOIN   dashboards dbd ON dbd.id = pd.dashboard_id
    WHERE  dd.target_id = l.entity_id AND dbd.name = ANY(%s)
  )`, dp))
	}

	// Panel name filter
	if len(f.Panels) > 0 {
		pp := b.p(f.Panels)
		conds = append(conds, fmt.Sprintf(`EXISTS (
    SELECT 1
    FROM   devices dp_d
    JOIN   panels  pp_d ON pp_d.id = dp_d.panel_id
    WHERE  dp_d.target_id = l.entity_id AND pp_d.name = ANY(%s)
  )`, pp))
	}

	return
}

func (s *Store) ListStatusHistory(ctx context.Context, p StatusHistoryParams) (StatusHistoryResult, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = statusHistoryDefaultLimit
	}
	if limit > statusHistoryMaxLimit {
		limit = statusHistoryMaxLimit
	}
	offset := p.Offset
	if offset < 0 {
		offset = 0
	}

	b := &shqb{}
	conds, userP := buildStatusChangeConditions(b, StatusChangeFilters{
		UserID:             p.UserID,
		IsAdmin:            p.IsAdmin,
		Search:             p.Search,
		CriticalOnly:       p.CriticalOnly,
		StatusOnly:         p.StatusOnly,
		ExcludeMuted:       p.ExcludeMuted,
		Transitions:        p.Transitions,
		QualityTransitions: p.QualityTransitions,
		Dashboards:         p.Dashboards,
		Panels:             p.Panels,
	})

	// Date range (not part of the shared filters — only the row list has one)
	if p.From != nil {
		conds = append(conds, "l.timestamp >= "+b.p(*p.From))
	}
	if p.To != nil {
		conds = append(conds, "l.timestamp <= "+b.p(*p.To))
	}

	where := "WHERE " + strings.Join(conds, "\n  AND ")

	// Visibility condition reused inside the LATERAL for context enrichment
	var ctxVis string
	if p.IsAdmin {
		ctxVis = "TRUE"
	} else {
		ctxVis = fmt.Sprintf(`(
          dbx.user_id = %[1]s
          OR EXISTS (SELECT 1 FROM shares sx
                     WHERE sx.entity_type = 'dashboard' AND sx.entity_id = dbx.id
                       AND (sx.shared_to_user_id = %[1]s OR sx.shared_to_user_id IS NULL))
          OR EXISTS (SELECT 1 FROM shares sx
                     WHERE sx.entity_type = 'panel' AND sx.entity_id = px.id
                       AND (sx.shared_to_user_id = %[1]s OR sx.shared_to_user_id IS NULL))
        )`, userP)
	}

	// ── Count ─────────────────────────────────────────────────────────────────
	countSQL := fmt.Sprintf(
		"SELECT COUNT(*), COUNT(DISTINCT t.ip)\nFROM logs l\nJOIN targets t ON t.id = l.entity_id\n%s", where)

	var total, totalUniqueIPs int
	if err := s.pool.QueryRow(ctx, countSQL, b.args...).Scan(&total, &totalUniqueIPs); err != nil {
		return StatusHistoryResult{}, fmt.Errorf("status history count: %w", err)
	}

	if total == 0 || offset >= total {
		if offset >= total {
			offset = 0
		}
		return StatusHistoryResult{Rows: []StatusHistoryRow{}, Total: total, TotalUniqueIPs: totalUniqueIPs, Offset: offset, Limit: limit}, nil
	}

	// ── Data ──────────────────────────────────────────────────────────────────
	// Append LIMIT/OFFSET as the last two params (same arg list extends safely).
	dataArgs := make([]any, len(b.args)+2)
	copy(dataArgs, b.args)
	dataArgs[len(b.args)] = limit
	dataArgs[len(b.args)+1] = offset
	limitP := fmt.Sprintf("$%d", len(b.args)+1)
	offsetP := fmt.Sprintf("$%d", len(b.args)+2)

	dataSQL := fmt.Sprintf(`
SELECT
  l.id,
  l.timestamp,
  l.entity_id                              AS target_id,
  host(t.ip)                               AS ip,
  COALESCE(l.previous_value->>'status',  '') AS prev_status,
  COALESCE(l.new_value->>'status',       '') AS new_status,
  COALESCE(l.previous_value->>'quality', '') AS prev_quality,
  COALESCE(l.new_value->>'quality',      '') AS new_quality,
  COALESCE(ctx.device_names,    '{}'::text[])   AS device_names,
  COALESCE((SELECT array_agg(did ORDER BY dname)
            FROM (SELECT DISTINCT ON (dx.name) dx.id AS did, dx.name AS dname
                  FROM devices dx JOIN panels px ON px.id=dx.panel_id JOIN dashboards dbx ON dbx.id=px.dashboard_id
                  WHERE dx.target_id=l.entity_id AND (%[1]s) ORDER BY dx.name,dx.id) q
            WHERE dname IS NOT NULL AND dname<>''), '{}'::bigint[]) AS device_ids,
  COALESCE(ctx.panel_names,     '{}'::text[])   AS panel_names,
  COALESCE((SELECT array_agg(dbid ORDER BY pname)
            FROM (SELECT DISTINCT ON (px.name) dbx.id AS dbid, px.name AS pname
                  FROM devices dx JOIN panels px ON px.id=dx.panel_id JOIN dashboards dbx ON dbx.id=px.dashboard_id
                  WHERE dx.target_id=l.entity_id AND (%[1]s) ORDER BY px.name,dbx.id) q
            WHERE pname IS NOT NULL AND pname<>''), '{}'::bigint[]) AS panel_dashboard_ids,
  COALESCE(ctx.dashboard_names, '{}'::text[])   AS dashboard_names,
  COALESCE((SELECT array_agg(dbid ORDER BY dbname)
            FROM (SELECT DISTINCT ON (dbx.name) dbx.id AS dbid, dbx.name AS dbname
                  FROM devices dx JOIN panels px ON px.id=dx.panel_id JOIN dashboards dbx ON dbx.id=px.dashboard_id
                  WHERE dx.target_id=l.entity_id AND (%[1]s) ORDER BY dbx.name,dbx.id) q
            WHERE dbname IS NOT NULL AND dbname<>''), '{}'::bigint[]) AS dashboard_ids,
  COALESCE(ctx.has_critical, false)             AS has_critical_device
FROM logs l
JOIN targets t ON t.id = l.entity_id
LEFT JOIN LATERAL (
  SELECT
    array_agg(DISTINCT dx.name  ORDER BY dx.name)  FILTER (WHERE dx.name  IS NOT NULL AND dx.name  <> '') AS device_names,
    array_agg(DISTINCT px.name  ORDER BY px.name)  FILTER (WHERE px.name  IS NOT NULL AND px.name  <> '') AS panel_names,
    array_agg(DISTINCT dbx.name ORDER BY dbx.name) FILTER (WHERE dbx.name IS NOT NULL AND dbx.name <> '') AS dashboard_names,
    bool_or(dx.is_critical) AS has_critical
  FROM   devices    dx
  JOIN   panels     px  ON px.id  = dx.panel_id
  JOIN   dashboards dbx ON dbx.id = px.dashboard_id
  WHERE  dx.target_id = l.entity_id
    AND  (%[1]s)
) ctx ON TRUE
%[2]s
ORDER BY l.timestamp DESC
LIMIT %[3]s OFFSET %[4]s
`, ctxVis, where, limitP, offsetP)

	rows, err := s.pool.Query(ctx, dataSQL, dataArgs...)
	if err != nil {
		return StatusHistoryResult{}, fmt.Errorf("status history query: %w", err)
	}
	defer rows.Close()

	result := StatusHistoryResult{
		Rows:           make([]StatusHistoryRow, 0, limit),
		Total:          total,
		TotalUniqueIPs: totalUniqueIPs,
		Offset:         offset,
		Limit:          limit,
	}

	for rows.Next() {
		var row StatusHistoryRow
		var devNames, panelNames, dashNames []string
		var devIDs, panelDashIDs, dashIDs []int64
		if err := rows.Scan(
			&row.ID, &row.Timestamp, &row.TargetID, &row.IP,
			&row.PreviousStatus, &row.NewStatus, &row.PreviousQuality, &row.NewQuality,
			&devNames, &devIDs, &panelNames, &panelDashIDs, &dashNames, &dashIDs, &row.HasCriticalDevice,
		); err != nil {
			return StatusHistoryResult{}, fmt.Errorf("status history scan: %w", err)
		}
		if devNames == nil {
			devNames = []string{}
		}
		if panelNames == nil {
			panelNames = []string{}
		}
		if dashNames == nil {
			dashNames = []string{}
		}
		if devIDs == nil {
			devIDs = []int64{}
		}
		if panelDashIDs == nil {
			panelDashIDs = []int64{}
		}
		if dashIDs == nil {
			dashIDs = []int64{}
		}
		row.DeviceNames = devNames
		row.DeviceIDs = devIDs
		row.PanelNames = panelNames
		row.PanelDashboardIDs = panelDashIDs
		row.DashboardNames = dashNames
		row.DashboardIDs = dashIDs
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

// DownDeviceRow is one distinct target that transitioned to DOWN within a
// status-history summary period, annotated with its *current* status so the
// UI can color-code it (green=UP, yellow=FLICKERING, red=DOWN) — this is the
// drill-down list behind clicking a "went down" counter on /status-history.
type DownDeviceRow struct {
	TargetID          int64      `json:"target_id"`
	IP                string     `json:"ip"`
	CurrentStatus     string     `json:"current_status"`
	StatusSince       *time.Time `json:"status_since"`
	DeviceNames       []string   `json:"device_names"`
	DeviceIDs         []int64    `json:"device_ids"`
	PanelNames        []string   `json:"panel_names"`
	DashboardNames    []string   `json:"dashboard_names"`
	DashboardIDs      []int64    `json:"dashboard_ids"`
	HasCriticalDevice bool       `json:"has_critical_device"`
}

// ListDownDevicesForPeriod returns every distinct target that transitioned
// *to* toStatus ("DOWN" or "FLICKERING") within one of the same fixed
// periods used by CountStatusChangesSummaryForUser ("today", "7days", or
// "sunday"), applying the same StatusChangeFilters as the rest of the
// status-history page — so the row count here always matches the
// corresponding summary counter exactly, since both are built from the same
// shared conditions. Every sub-counter for a given period+toStatus (the
// total, and the current-status breakdown) points at this same list, since
// they all describe the same underlying set of devices.
// timezone must be a valid IANA timezone name (e.g. "Asia/Jerusalem").
func (s *Store) ListDownDevicesForPeriod(ctx context.Context, f StatusChangeFilters, period, toStatus, timezone string) ([]DownDeviceRow, error) {
	if toStatus != "DOWN" && toStatus != "FLICKERING" {
		return nil, fmt.Errorf("invalid status %q", toStatus)
	}

	b := &shqb{}
	conds, _ := buildStatusChangeConditions(b, f)
	where := strings.Join(conds, "\n  AND ")

	// tzP is only allocated inside the branches that actually reference it in
	// the resulting SQL text — binding it unconditionally up front (as
	// CountStatusChangesSummaryForUser does, safely, since its single query
	// computes all three periods together and always uses it somewhere) would
	// leave an unused bound parameter for the "7days" case here, which
	// Postgres rejects as a parameter-count mismatch.
	var periodExpr string
	switch period {
	case "today":
		tzP := b.p(timezone)
		periodExpr = fmt.Sprintf("date_trunc('day', now() AT TIME ZONE %[1]s) AT TIME ZONE %[1]s", tzP)
	case "7days":
		periodExpr = "now() - INTERVAL '7 days'"
	case "sunday":
		tzP := b.p(timezone)
		periodExpr = fmt.Sprintf(
			"date_trunc('day', now() AT TIME ZONE %[1]s) AT TIME ZONE %[1]s - (EXTRACT(DOW FROM now() AT TIME ZONE %[1]s)::INT * INTERVAL '1 day')",
			tzP)
	default:
		return nil, fmt.Errorf("invalid period %q", period)
	}

	statusP := b.p(toStatus)
	sql := fmt.Sprintf(`
		WITH down_targets AS (
			SELECT DISTINCT l.entity_id AS target_id
			FROM logs l
			JOIN targets t ON t.id = l.entity_id
			WHERE %[1]s
			  AND l.timestamp >= (%[2]s)
			  AND l.new_value->>'status' = %[3]s
			  AND l.previous_value->>'status' <> %[3]s
		)
		SELECT
			dt.target_id,
			host(t.ip) AS ip,
			t.last_status AS current_status,
			(SELECT MAX(l2.timestamp) FROM logs l2
			 WHERE l2.entity_id = dt.target_id AND l2.entity_type = 'target' AND l2.action_type = 'status_change') AS status_since,
			COALESCE(ctx.device_names, '{}'::text[]) AS device_names,
			COALESCE((SELECT array_agg(did ORDER BY dname)
			          FROM (SELECT DISTINCT ON (dx.name) dx.id AS did, dx.name AS dname
			                FROM devices dx JOIN panels px ON px.id=dx.panel_id JOIN dashboards dbx ON dbx.id=px.dashboard_id
			                WHERE dx.target_id=dt.target_id ORDER BY dx.name, dx.id) q
			          WHERE dname IS NOT NULL AND dname<>''), '{}'::bigint[]) AS device_ids,
			COALESCE(ctx.panel_names, '{}'::text[]) AS panel_names,
			COALESCE(ctx.dashboard_names, '{}'::text[]) AS dashboard_names,
			COALESCE((SELECT array_agg(dbid ORDER BY dbname)
			          FROM (SELECT DISTINCT ON (dbx.name) dbx.id AS dbid, dbx.name AS dbname
			                FROM devices dx JOIN panels px ON px.id=dx.panel_id JOIN dashboards dbx ON dbx.id=px.dashboard_id
			                WHERE dx.target_id=dt.target_id ORDER BY dbx.name, dbx.id) q
			          WHERE dbname IS NOT NULL AND dbname<>''), '{}'::bigint[]) AS dashboard_ids,
			COALESCE(ctx.has_critical, false) AS has_critical_device
		FROM down_targets dt
		JOIN targets t ON t.id = dt.target_id
		LEFT JOIN LATERAL (
			SELECT
				array_agg(DISTINCT dx.name  ORDER BY dx.name)  FILTER (WHERE dx.name  IS NOT NULL AND dx.name  <> '') AS device_names,
				array_agg(DISTINCT px.name  ORDER BY px.name)  FILTER (WHERE px.name  IS NOT NULL AND px.name  <> '') AS panel_names,
				array_agg(DISTINCT dbx.name ORDER BY dbx.name) FILTER (WHERE dbx.name IS NOT NULL AND dbx.name <> '') AS dashboard_names,
				bool_or(dx.is_critical) AS has_critical
			FROM   devices    dx
			JOIN   panels     px  ON px.id  = dx.panel_id
			JOIN   dashboards dbx ON dbx.id = px.dashboard_id
			WHERE  dx.target_id = dt.target_id
		) ctx ON TRUE
		ORDER BY host(t.ip)
	`, where, periodExpr, statusP)

	rows, err := s.pool.Query(ctx, sql, b.args...)
	if err != nil {
		return nil, fmt.Errorf("list down devices: %w", err)
	}
	defer rows.Close()

	result := make([]DownDeviceRow, 0)
	for rows.Next() {
		var row DownDeviceRow
		var devNames, panelNames, dashNames []string
		var devIDs, dashIDs []int64
		if err := rows.Scan(
			&row.TargetID, &row.IP, &row.CurrentStatus, &row.StatusSince,
			&devNames, &devIDs, &panelNames, &dashNames, &dashIDs, &row.HasCriticalDevice,
		); err != nil {
			return nil, fmt.Errorf("list down devices scan: %w", err)
		}
		if devNames == nil {
			devNames = []string{}
		}
		if panelNames == nil {
			panelNames = []string{}
		}
		if dashNames == nil {
			dashNames = []string{}
		}
		if devIDs == nil {
			devIDs = []int64{}
		}
		if dashIDs == nil {
			dashIDs = []int64{}
		}
		row.DeviceNames = devNames
		row.DeviceIDs = devIDs
		row.PanelNames = panelNames
		row.DashboardNames = dashNames
		row.DashboardIDs = dashIDs
		result = append(result, row)
	}
	return result, rows.Err()
}
