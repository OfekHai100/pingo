package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"pinger/backend/internal/domain"
)

func (s *Store) InsertLog(ctx context.Context, entry *domain.LogEntry) error {
	prevJSON, _ := json.Marshal(entry.PreviousValue)
	newJSON, _ := json.Marshal(entry.NewValue)

	_, err := s.pool.Exec(ctx, `
		INSERT INTO logs (user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, entry.UserID, entry.EntityType, entry.EntityID, entry.ActionType, prevJSON, newJSON, entry.PerformedBy)
	return err
}

func (s *Store) LogStatusChange(ctx context.Context, targetID int64, prevStatus, newStatus string, prevQuality, newQuality domain.QualityLevel, oneBefore *domain.OneBefore) error {
	newValue := map[string]interface{}{
		"status":  newStatus,
		"quality": domain.NormalizeQuality(newQuality),
	}
	if oneBefore != nil {
		newValue["one_before"] = oneBefore
	}

	entry := &domain.LogEntry{
		EntityType:    "target",
		EntityID:      &targetID,
		ActionType:    "status_change",
		PreviousValue: map[string]interface{}{"status": prevStatus, "quality": domain.NormalizeQuality(prevQuality)},
		NewValue:      newValue,
	}
	return s.InsertLog(ctx, entry)
}

func (s *Store) ListAlerts(ctx context.Context, limit int) ([]domain.LogEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by, timestamp
		FROM logs
		WHERE action_type IN ('status_change', 'alert_ack')
		ORDER BY timestamp DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []domain.LogEntry
	for rows.Next() {
		var e domain.LogEntry
		var prevJSON, newJSON []byte
		if err := rows.Scan(&e.ID, &e.UserID, &e.EntityType, &e.EntityID, &e.ActionType,
			&prevJSON, &newJSON, &e.PerformedBy, &e.Timestamp); err != nil {
			return nil, err
		}
		if prevJSON != nil {
			json.Unmarshal(prevJSON, &e.PreviousValue)
		}
		if newJSON != nil {
			json.Unmarshal(newJSON, &e.NewValue)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// ListAlertsForUser returns alert logs scoped to one user:
// - target status changes for targets that belong to dashboards owned by the user
// - alert acknowledgements created by the same user
func (s *Store) ListAlertsForUser(ctx context.Context, userID int64, from, to *time.Time) ([]domain.LogEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.user_id, l.entity_type, l.entity_id, l.action_type, l.previous_value, l.new_value, l.performed_by, l.timestamp
		FROM logs l
		WHERE l.action_type IN ('status_change', 'alert_ack')
		  AND (
		    l.user_id = $1 OR
		    EXISTS (
		      SELECT 1
		      FROM devices d
		      JOIN panels p ON p.id = d.panel_id
		      JOIN dashboards db ON db.id = p.dashboard_id
		      WHERE d.target_id = l.entity_id
		        AND db.user_id = $1
		    )
		  )
		  AND ($2::timestamptz IS NULL OR l.timestamp >= $2)
		  AND ($3::timestamptz IS NULL OR l.timestamp <= $3)
		ORDER BY l.timestamp DESC
	`, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []domain.LogEntry
	for rows.Next() {
		var e domain.LogEntry
		var prevJSON, newJSON []byte
		if err := rows.Scan(&e.ID, &e.UserID, &e.EntityType, &e.EntityID, &e.ActionType,
			&prevJSON, &newJSON, &e.PerformedBy, &e.Timestamp); err != nil {
			return nil, err
		}
		if prevJSON != nil {
			json.Unmarshal(prevJSON, &e.PreviousValue)
		}
		if newJSON != nil {
			json.Unmarshal(newJSON, &e.NewValue)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// StatusChangeSummary holds scoped status-change counters plus per-period DOWN/FLICKERING breakdowns.
type StatusChangeSummary struct {
	// Today/Last7Days/SinceSunday count raw status-change *events* (matching
	// what the row list below shows) — TodayDevices/Last7DaysDevices/
	// SinceSundayDevices are the secondary distinct-IP-address counts shown
	// as a "(X התקנים)" hint, since one address can log several events in
	// the same period.
	Today              int64
	TodayDevices       int64
	Last7Days          int64
	Last7DaysDevices   int64
	SinceSunday        int64
	SinceSundayDevices int64

	DownTodayCount                 int64
	DownTodayCountCritical         int64
	DownTodayNowUp                 int64
	DownTodayNowUpCritical         int64
	DownTodayNowFlickering         int64
	DownTodayNowFlickeringCritical int64
	DownTodayNowDown               int64
	DownTodayNowDownCritical       int64

	Down7DaysCount                 int64
	Down7DaysCountCritical         int64
	Down7DaysNowUp                 int64
	Down7DaysNowUpCritical         int64
	Down7DaysNowFlickering         int64
	Down7DaysNowFlickeringCritical int64
	Down7DaysNowDown               int64
	Down7DaysNowDownCritical       int64

	DownWeekCount                 int64
	DownWeekCountCritical         int64
	DownWeekNowUp                 int64
	DownWeekNowUpCritical         int64
	DownWeekNowFlickering         int64
	DownWeekNowFlickeringCritical int64
	DownWeekNowDown               int64
	DownWeekNowDownCritical       int64

	FlickeringTodayCount                 int64
	FlickeringTodayCountCritical         int64
	FlickeringTodayNowUp                 int64
	FlickeringTodayNowUpCritical         int64
	FlickeringTodayNowFlickering         int64
	FlickeringTodayNowFlickeringCritical int64
	FlickeringTodayNowDown               int64
	FlickeringTodayNowDownCritical       int64

	Flickering7DaysCount                 int64
	Flickering7DaysCountCritical         int64
	Flickering7DaysNowUp                 int64
	Flickering7DaysNowUpCritical         int64
	Flickering7DaysNowFlickering         int64
	Flickering7DaysNowFlickeringCritical int64
	Flickering7DaysNowDown               int64
	Flickering7DaysNowDownCritical       int64

	FlickeringWeekCount                 int64
	FlickeringWeekCountCritical         int64
	FlickeringWeekNowUp                 int64
	FlickeringWeekNowUpCritical         int64
	FlickeringWeekNowFlickering         int64
	FlickeringWeekNowFlickeringCritical int64
	FlickeringWeekNowDown               int64
	FlickeringWeekNowDownCritical       int64
}

// CountStatusChangesSummaryForUser returns scoped status-change counters, all
// counted by *distinct IP address* (not events, not target rows — a target
// has a unique ip, but an IP can be involved in many events in a period, and
// counting events would overstate how many actual addresses were affected),
// with one exception:
// - today/last7Days/sinceSunday count raw status-change *events* (matching
//   the row list below them 1:1); TodayDevices/Last7DaysDevices/
//   SinceSundayDevices carry the distinct-IP count as a secondary hint
// - per-period DOWN/FLICKERING "count": distinct IPs that had that transition
// - per-period DOWN-transition breakdown (nowUp/nowFlickering/nowDown): of
//   the distinct IPs that transitioned to DOWN in that period, how many are,
//   right now, UP / FLICKERING / still DOWN (t.last_status) — a true
//   current-status snapshot.
// - per-period FLICKERING-transition breakdown (nowUp/nowFlickering/nowDown):
//   of the distinct IPs that transitioned to FLICKERING in that period, how
//   many are, right now, UP / still FLICKERING / DOWN — same current-status
//   snapshot approach.
// Because every number here is a distinct-IP count rather than an event
// count, clicking a counter in the UI to filter the row list may show more
// rows than the displayed number (an IP can have multiple matching events in
// the period) — the counters reflect addresses, the filtered list reflects events.
//
// f uses the same StatusChangeFilters as ListStatusHistory (minus date
// range, which doesn't apply to these fixed periods), so every filter on the
// status-history page — search, critical-only, status-only, exclude-muted,
// transitions, quality transitions, dashboards, panels — narrows the
// counters exactly the same way it narrows the row list below them.
// timezone must be a valid IANA timezone name (e.g. "Asia/Jerusalem").
func (s *Store) CountStatusChangesSummaryForUser(ctx context.Context, f StatusChangeFilters, timezone string) (StatusChangeSummary, error) {
	b := &shqb{}
	conds, _ := buildStatusChangeConditions(b, f)
	where := strings.Join(conds, "\n  AND ")
	tzP := b.p(timezone)

	sql := fmt.Sprintf(`
		WITH critical_targets AS (
			SELECT target_id, bool_or(is_critical) AS is_critical
			FROM devices
			GROUP BY target_id
		),
		visible AS (
			SELECT l.timestamp, l.entity_id AS target_id, t.ip AS ip,
			       l.previous_value->>'status' AS previous_status,
			       l.new_value->>'status'      AS new_status,
			       t.last_status                AS current_status,
			       COALESCE(ct.is_critical, false) AS is_critical
			FROM logs l
			JOIN targets t ON t.id = l.entity_id
			LEFT JOIN critical_targets ct ON ct.target_id = l.entity_id
			WHERE %s
		),
		ps AS (
			SELECT
				date_trunc('day', now() AT TIME ZONE %[2]s) AT TIME ZONE %[2]s AS today_start,
				now() - INTERVAL '7 days'                                  AS days7_start,
				date_trunc('day', now() AT TIME ZONE %[2]s) AT TIME ZONE %[2]s
				  - (EXTRACT(DOW FROM now() AT TIME ZONE %[2]s)::INT * INTERVAL '1 day') AS week_start
		)
		SELECT
			COUNT(*) FILTER (WHERE v.timestamp >= ps.today_start)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start)::BIGINT,
			COUNT(*) FILTER (WHERE v.timestamp >= ps.days7_start)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start)::BIGINT,
			COUNT(*) FILTER (WHERE v.timestamp >= ps.week_start)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'DOWN' AND v.previous_status <> 'DOWN' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.today_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.days7_start AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT,

			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'UP' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'FLICKERING' AND v.is_critical)::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN')::BIGINT,
			COUNT(DISTINCT v.ip) FILTER (WHERE v.timestamp >= ps.week_start  AND v.new_status = 'FLICKERING' AND v.previous_status <> 'FLICKERING' AND v.current_status = 'DOWN' AND v.is_critical)::BIGINT
		FROM visible v, ps
	`, where, tzP)
	var r StatusChangeSummary
	err := s.pool.QueryRow(ctx, sql, b.args...).Scan(
		&r.Today, &r.TodayDevices, &r.Last7Days, &r.Last7DaysDevices, &r.SinceSunday, &r.SinceSundayDevices,
		&r.DownTodayCount, &r.DownTodayCountCritical, &r.DownTodayNowUp, &r.DownTodayNowUpCritical, &r.DownTodayNowFlickering, &r.DownTodayNowFlickeringCritical, &r.DownTodayNowDown, &r.DownTodayNowDownCritical,
		&r.Down7DaysCount, &r.Down7DaysCountCritical, &r.Down7DaysNowUp, &r.Down7DaysNowUpCritical, &r.Down7DaysNowFlickering, &r.Down7DaysNowFlickeringCritical, &r.Down7DaysNowDown, &r.Down7DaysNowDownCritical,
		&r.DownWeekCount, &r.DownWeekCountCritical, &r.DownWeekNowUp, &r.DownWeekNowUpCritical, &r.DownWeekNowFlickering, &r.DownWeekNowFlickeringCritical, &r.DownWeekNowDown, &r.DownWeekNowDownCritical,
		&r.FlickeringTodayCount, &r.FlickeringTodayCountCritical, &r.FlickeringTodayNowUp, &r.FlickeringTodayNowUpCritical, &r.FlickeringTodayNowFlickering, &r.FlickeringTodayNowFlickeringCritical, &r.FlickeringTodayNowDown, &r.FlickeringTodayNowDownCritical,
		&r.Flickering7DaysCount, &r.Flickering7DaysCountCritical, &r.Flickering7DaysNowUp, &r.Flickering7DaysNowUpCritical, &r.Flickering7DaysNowFlickering, &r.Flickering7DaysNowFlickeringCritical, &r.Flickering7DaysNowDown, &r.Flickering7DaysNowDownCritical,
		&r.FlickeringWeekCount, &r.FlickeringWeekCountCritical, &r.FlickeringWeekNowUp, &r.FlickeringWeekNowUpCritical, &r.FlickeringWeekNowFlickering, &r.FlickeringWeekNowFlickeringCritical, &r.FlickeringWeekNowDown, &r.FlickeringWeekNowDownCritical,
	)
	return r, err
}

// ListEntityChanges returns all create/update/delete logs for device, panel,
// and dashboard entities in [from, to], ordered chronologically. Used by the
// report worker to populate the configuration-changes sheet in the Excel workbook.
func (s *Store) ListEntityChanges(ctx context.Context, from, to time.Time) ([]domain.LogEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by, timestamp
		FROM logs
		WHERE action_type IN ('create', 'update', 'delete')
		  AND entity_type IN ('device', 'panel', 'dashboard')
		  AND timestamp >= $1 AND timestamp <= $2
		ORDER BY timestamp ASC
	`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []domain.LogEntry
	for rows.Next() {
		var e domain.LogEntry
		var prevJSON, newJSON []byte
		if err := rows.Scan(&e.ID, &e.UserID, &e.EntityType, &e.EntityID, &e.ActionType,
			&prevJSON, &newJSON, &e.PerformedBy, &e.Timestamp); err != nil {
			return nil, err
		}
		if prevJSON != nil {
			json.Unmarshal(prevJSON, &e.PreviousValue)
		}
		if newJSON != nil {
			json.Unmarshal(newJSON, &e.NewValue)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Store) ListCRUDHistory(ctx context.Context, userID int64, isAdmin bool, entityType, actionType string, from, to *time.Time) ([]domain.LogEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by, timestamp
		FROM logs
		WHERE action_type IN ('create', 'update', 'delete')
		  AND ($1 = '' OR entity_type = $1)
		  AND ($2 = '' OR action_type = $2)
		  AND ($3 OR user_id = $4)
		  AND ($5::timestamptz IS NULL OR timestamp >= $5)
		  AND ($6::timestamptz IS NULL OR timestamp <= $6)
		ORDER BY timestamp DESC
	`, entityType, actionType, isAdmin, userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []domain.LogEntry
	for rows.Next() {
		var e domain.LogEntry
		var prevJSON, newJSON []byte
		if err := rows.Scan(&e.ID, &e.UserID, &e.EntityType, &e.EntityID, &e.ActionType,
			&prevJSON, &newJSON, &e.PerformedBy, &e.Timestamp); err != nil {
			return nil, err
		}
		if prevJSON != nil {
			json.Unmarshal(prevJSON, &e.PreviousValue)
		}
		if newJSON != nil {
			json.Unmarshal(newJSON, &e.NewValue)
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
