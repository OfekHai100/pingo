package db

import (
	"context"
	"fmt"
	"time"
)

// LogsRetentionLockTimeout and LogsRetentionStatementTimeout bound each
// purge batch so a contended or runaway delete fails fast and is retried
// next cycle rather than blocking the connection indefinitely.
const (
	LogsRetentionLockTimeout      = 5 * time.Second
	LogsRetentionStatementTimeout = 10 * time.Second
)

// purgeLogsBatch runs one bounded, ordered DELETE batch against logs and
// returns the number of rows removed. lockTimeout/statementTimeout are set
// via SET LOCAL inside the wrapping transaction, so they can never leak back
// into the pool. sql must be a DELETE ... WHERE id IN (SELECT id FROM logs
// WHERE <predicate> ORDER BY timestamp, id LIMIT $N) statement — the caller
// supplies the predicate-specific query text and args.
func (s *Store) purgeLogsBatch(ctx context.Context, sql string, args ...interface{}) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("db: begin logs purge tx: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL lock_timeout = '%dms'", LogsRetentionLockTimeout.Milliseconds())); err != nil {
		return 0, fmt.Errorf("db: set local lock_timeout: %w", err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", LogsRetentionStatementTimeout.Milliseconds())); err != nil {
		return 0, fmt.Errorf("db: set local statement_timeout: %w", err)
	}

	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, fmt.Errorf("db: purge logs batch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("db: commit logs purge batch: %w", err)
	}
	return tag.RowsAffected(), nil
}

// PurgeStatusChangeLogsBatch deletes up to batchSize 'status_change' log rows
// older than cutoff, in deterministic (timestamp, id) order, EXCEPT each
// entity's single newest 'status_change' row — readers (devices.go,
// targets.go, dashboard_snapshot.go, status_history.go) depend on always
// having at least the latest status per entity. The guard is "a row is
// eligible only if a strictly newer row exists for the same entity" (EXISTS,
// not NOT EXISTS — a row with no newer sibling IS the newest and must never
// be selected, regardless of how far past cutoff it is). Entity comparison
// is null-safe ((entity_type, entity_id) via IS NOT DISTINCT FROM / row
// comparison) since entity_id is nullable. Returns the number of rows
// deleted; 0 means nothing eligible remained in this batch.
func (s *Store) PurgeStatusChangeLogsBatch(ctx context.Context, cutoff time.Time, batchSize int) (int64, error) {
	return s.purgeLogsBatch(ctx, `
		DELETE FROM logs
		WHERE id IN (
			SELECT l.id
			FROM logs l
			WHERE l.action_type = 'status_change'
			  AND l.timestamp < $1
			  AND EXISTS (
			      SELECT 1 FROM logs newer
			      WHERE newer.action_type = 'status_change'
			        AND newer.entity_type IS NOT DISTINCT FROM l.entity_type
			        AND newer.entity_id IS NOT DISTINCT FROM l.entity_id
			        AND (newer.timestamp, newer.id) > (l.timestamp, l.id)
			  )
			ORDER BY l.timestamp, l.id
			LIMIT $2
		)`, cutoff.UTC(), batchSize)
}

// PurgeAuditLogsBatch deletes up to batchSize non-'status_change' log rows
// older than cutoff, in deterministic (timestamp, id) order. The predicate
// uses IS DISTINCT FROM so a NULL action_type (not possible under the
// current NOT NULL constraint, but the plan is explicit about this
// null-safety) falls under the audit policy rather than being silently
// skipped by both purge passes. Returns the number of rows deleted.
func (s *Store) PurgeAuditLogsBatch(ctx context.Context, cutoff time.Time, batchSize int) (int64, error) {
	return s.purgeLogsBatch(ctx, `
		DELETE FROM logs
		WHERE id IN (
			SELECT id FROM logs
			WHERE action_type IS DISTINCT FROM 'status_change'
			  AND timestamp < $1
			ORDER BY timestamp, id
			LIMIT $2
		)`, cutoff.UTC(), batchSize)
}

// CountEligibleStatusChangeLogs counts 'status_change' rows past cutoff and
// not protected by the keep-newest guard — i.e. exactly what
// PurgeStatusChangeLogsBatch would eventually delete, for the purge-lag
// gauge. Deliberately excludes protected newest-per-entity rows so an
// intentionally-retained row doesn't keep the gauge permanently positive.
func (s *Store) CountEligibleStatusChangeLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	var count int64
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM logs l
		WHERE l.action_type = 'status_change'
		  AND l.timestamp < $1
		  AND EXISTS (
		      SELECT 1 FROM logs newer
		      WHERE newer.action_type = 'status_change'
		        AND newer.entity_type IS NOT DISTINCT FROM l.entity_type
		        AND newer.entity_id IS NOT DISTINCT FROM l.entity_id
		        AND (newer.timestamp, newer.id) > (l.timestamp, l.id)
		  )`, cutoff.UTC(),
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("db: count eligible status_change logs: %w", err)
	}
	return count, nil
}

// CountEligibleAuditLogs counts non-'status_change' rows past cutoff, for
// the purge-lag gauge.
func (s *Store) CountEligibleAuditLogs(ctx context.Context, cutoff time.Time) (int64, error) {
	var count int64
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM logs
		WHERE action_type IS DISTINCT FROM 'status_change'
		  AND timestamp < $1`, cutoff.UTC(),
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("db: count eligible audit logs: %w", err)
	}
	return count, nil
}
