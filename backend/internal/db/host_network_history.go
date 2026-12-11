package db

import (
	"context"
	"time"
)

// HostNetworkHistoryRow is one persisted gateway/domain-controller status
// transition, detected by internal/hostnet's Monitor and written on every
// real status change (never per-tick — see InsertHostNetworkHistory callers).
type HostNetworkHistoryRow struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"` // "gateway" or "domain"
	IP         string    `json:"ip"`
	DomainName *string   `json:"domain_name,omitempty"`
	OldStatus  string    `json:"old_status"`
	NewStatus  string    `json:"new_status"`
	OccurredAt time.Time `json:"occurred_at"`
}

// HostNetworkHistoryResult is the paginated response for ListHostNetworkHistory.
type HostNetworkHistoryResult struct {
	Rows   []HostNetworkHistoryRow `json:"rows"`
	Total  int                     `json:"total"`
	Offset int                     `json:"offset"`
	Limit  int                     `json:"limit"`
}

// InsertHostNetworkHistory persists one gateway/domain-controller status
// transition. kind is "gateway" or "domain"; domainName is nil for gateway
// events. Callers must only invoke this on an actual status change (old !=
// new), not on every tick — hostnet.Monitor re-evaluates every poll interval
// regardless of whether anything changed.
func (s *Store) InsertHostNetworkHistory(ctx context.Context, kind, ip string, domainName *string, oldStatus, newStatus string) error {
	pool, err := s.getPool()
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO host_network_history (kind, ip, domain_name, old_status, new_status)
		VALUES ($1, $2, $3, $4, $5)
	`, kind, ip, domainName, oldStatus, newStatus)
	return err
}

const (
	hostNetworkHistoryDefaultLimit = 200
	hostNetworkHistoryMaxLimit     = 1000
)

// ListHostNetworkHistory returns the most recent gateway/domain-controller
// status transitions, newest first. System-wide (not per-user) — every
// authenticated user sees the same host-network events, matching the live
// /host-network/status endpoint's lack of user scoping.
func (s *Store) ListHostNetworkHistory(ctx context.Context, limit, offset int) (HostNetworkHistoryResult, error) {
	if limit <= 0 {
		limit = hostNetworkHistoryDefaultLimit
	}
	if limit > hostNetworkHistoryMaxLimit {
		limit = hostNetworkHistoryMaxLimit
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM host_network_history`).Scan(&total); err != nil {
		return HostNetworkHistoryResult{}, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, ip, domain_name, old_status, new_status, occurred_at
		FROM host_network_history
		ORDER BY occurred_at DESC, id DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return HostNetworkHistoryResult{}, err
	}
	defer rows.Close()

	result := HostNetworkHistoryResult{Rows: []HostNetworkHistoryRow{}, Offset: offset, Limit: limit, Total: total}
	for rows.Next() {
		var row HostNetworkHistoryRow
		if err := rows.Scan(&row.ID, &row.Kind, &row.IP, &row.DomainName, &row.OldStatus, &row.NewStatus, &row.OccurredAt); err != nil {
			return HostNetworkHistoryResult{}, err
		}
		result.Rows = append(result.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return HostNetworkHistoryResult{}, err
	}
	return result, nil
}

// ListHostNetworkHistoryBetween returns gateway/domain-controller status
// transitions with occurred_at in [from, to], oldest first — used to fold
// these events into a shift/weekend network summary alongside its
// per-device status changes (see GetNetworkSummary). System-wide, like
// ListHostNetworkHistory: no user/visibility filtering.
func (s *Store) ListHostNetworkHistoryBetween(ctx context.Context, from, to time.Time) ([]HostNetworkHistoryRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, ip, domain_name, old_status, new_status, occurred_at
		FROM host_network_history
		WHERE occurred_at >= $1 AND occurred_at <= $2
		ORDER BY occurred_at ASC, id ASC
	`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []HostNetworkHistoryRow{}
	for rows.Next() {
		var row HostNetworkHistoryRow
		if err := rows.Scan(&row.ID, &row.Kind, &row.IP, &row.DomainName, &row.OldStatus, &row.NewStatus, &row.OccurredAt); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
