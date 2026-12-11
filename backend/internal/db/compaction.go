package db

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CompactionSchemaEpoch versions the compaction marker/attempt tables
// (mem-reduction-plan.md Step 1). A future row-shrinking schema change bumps
// this constant to trigger one recompaction of already-compacted partitions;
// it launches alongside migration 055 so epoch 1 already reflects the
// post-055 row shape from day one.
const CompactionSchemaEpoch = 1

// compactionAdvisoryLockClass is the first key of the two-key session
// advisory lock pg_try_advisory_lock(class, partition_oid) — distinct from
// the migration runner's single-key lock (migrationAdvisoryLockID) so the
// two can never collide.
const compactionAdvisoryLockClass int32 = 991827364

// MaxCompactionFailures is the consecutive-failure threshold after which a
// partition is blocked from further nightly attempts until reset.
const MaxCompactionFailures = 3

// CompactionCandidate is an aged ping_history partition not yet compacted at
// CompactionSchemaEpoch.
type CompactionCandidate struct {
	Name       string
	WeekEnd    time.Time
	TotalBytes int64 // pg_total_relation_size — heap + indexes + toast
}

// EligibleCompactionPartitions returns ping_history partitions whose upper
// bound (parsed from the name — see parsePingHistoryPartitionName) plus
// thinAfterHours is in the past, and which have no ping_history_compactions
// row for CompactionSchemaEpoch, ordered oldest-first. Age alone does not
// prove the nightly thinning pass actually finished for this data; callers
// must additionally gate on this run's thinning having succeeded (see
// rollup.CompactionJob).
func (s *Store) EligibleCompactionPartitions(ctx context.Context, thinAfterHours int, now time.Time) ([]CompactionCandidate, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT child.relname
		FROM pg_inherits
		JOIN pg_class parent ON parent.oid = pg_inherits.inhparent
		JOIN pg_class child ON child.oid = pg_inherits.inhrelid
		WHERE parent.oid = 'ping_history'::regclass
	`)
	if err != nil {
		return nil, fmt.Errorf("db: list ping_history partitions: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("db: scan partition name: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: list ping_history partitions rows: %w", err)
	}

	cutoff := now.UTC().Add(-time.Duration(thinAfterHours) * time.Hour)
	var candidates []CompactionCandidate
	for _, name := range names {
		_, weekEnd, ok := parsePingHistoryPartitionName(name)
		if !ok || weekEnd.After(cutoff) {
			continue
		}
		marked, err := s.isCompactionMarked(ctx, name)
		if err != nil {
			return nil, err
		}
		if marked {
			continue
		}
		blocked, err := s.isCompactionBlocked(ctx, name)
		if err != nil {
			return nil, err
		}
		if blocked {
			continue
		}
		totalBytes, err := s.partitionTotalBytes(ctx, name)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, CompactionCandidate{Name: name, WeekEnd: weekEnd, TotalBytes: totalBytes})
	}

	// Oldest first: compact the partition that has been carrying bloat
	// longest before a newer one.
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].WeekEnd.Before(candidates[j].WeekEnd) })
	return candidates, nil
}

func (s *Store) isCompactionMarked(ctx context.Context, partitionName string) (bool, error) {
	var count int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM ping_history_compactions WHERE partition_name = $1 AND schema_version = $2`,
		partitionName, CompactionSchemaEpoch,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("db: check compaction marker for %s: %w", partitionName, err)
	}
	return count > 0, nil
}

func (s *Store) isCompactionBlocked(ctx context.Context, partitionName string) (bool, error) {
	var blocked bool
	err := s.pool.QueryRow(ctx,
		`SELECT blocked_at IS NOT NULL FROM ping_history_compaction_attempts WHERE partition_name = $1 AND schema_version = $2`,
		partitionName, CompactionSchemaEpoch,
	).Scan(&blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("db: check compaction block state for %s: %w", partitionName, err)
	}
	return blocked, nil
}

func (s *Store) partitionTotalBytes(ctx context.Context, partitionName string) (int64, error) {
	return s.PartitionTotalBytes(ctx, partitionName)
}

// PartitionTotalBytes measures pg_total_relation_size (heap + indexes +
// toast) for partitionName. Exported so callers can log before/after sizes
// around a compaction.
func (s *Store) PartitionTotalBytes(ctx context.Context, partitionName string) (int64, error) {
	var bytes int64
	if err := s.pool.QueryRow(ctx, `SELECT pg_total_relation_size($1::regclass)`, partitionName).Scan(&bytes); err != nil {
		return 0, fmt.Errorf("db: measure %s size: %w", partitionName, err)
	}
	return bytes, nil
}

// MeasuredDatabaseAndWALBytes returns Σ pg_database_size() across all
// databases plus the current WAL directory size (pg_ls_waldir()) — the
// "Used" side of the compaction disk-space gate. pg_ls_waldir requires the
// pg_monitor role (or superuser, which the docker-image POSTGRES_USER has by
// default in dev/compose/k8s); a permission error here means the gate cannot
// run and compaction must refuse (see rollup.CompactionJob).
func (s *Store) MeasuredDatabaseAndWALBytes(ctx context.Context) (int64, error) {
	var dbBytes int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(pg_database_size(datname)), 0) FROM pg_database`).Scan(&dbBytes); err != nil {
		return 0, fmt.Errorf("db: measure database sizes: %w", err)
	}
	var walBytes int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(size), 0) FROM pg_ls_waldir()`).Scan(&walBytes); err != nil {
		return 0, fmt.Errorf("db: measure WAL directory size (requires pg_monitor or superuser): %w", err)
	}
	return dbBytes + walBytes, nil
}

// MaxWalSizeBytes returns the server's configured max_wal_size in bytes —
// used as the compaction gate's WAL-growth allowance (2x, since max_wal_size
// is a soft checkpoint target VACUUM FULL can overshoot).
func (s *Store) MaxWalSizeBytes(ctx context.Context) (int64, error) {
	var mb int64
	if err := s.pool.QueryRow(ctx, `SELECT setting::bigint FROM pg_settings WHERE name = 'max_wal_size'`).Scan(&mb); err != nil {
		return 0, fmt.Errorf("db: read max_wal_size: %w", err)
	}
	return mb * 1024 * 1024, nil
}

// HasMaintainPrivilege checks the connected role can VACUUM the given
// partition — as owner, superuser, or (PostgreSQL 17+ only) the MAINTAIN
// privilege. This project pins postgres:16 (deploy/docker-compose.dev.yml,
// k8s/postgres.yaml) — MAINTAIN does not exist as a privilege type before
// PG17 and querying has_table_privilege(..., 'MAINTAIN') raises "unrecognized
// privilege type" there (caught by this package's compaction_test.go
// integration test against a real PG16 server), so it is deliberately not
// referenced. Re-add a MAINTAIN check if this project's pinned Postgres
// version ever moves to 17+. VACUUM silently no-ops on a table the role
// lacks permission on, so this must be checked explicitly rather than
// trusting a clean VACUUM exit code.
func (s *Store) HasMaintainPrivilege(ctx context.Context, partitionName string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `
		SELECT pg_has_role(current_user, (SELECT relowner FROM pg_class WHERE oid = $1::regclass), 'USAGE')
			OR (SELECT rolsuper FROM pg_roles WHERE rolname = current_user)`,
		partitionName,
	).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("db: check maintenance privilege on %s: %w", partitionName, err)
	}
	return ok, nil
}

// CompactionLock holds a session-scoped advisory lock and its dedicated
// connection. The lock is released and the connection returned to the pool
// by Release. Because PostgreSQL session advisory locks are tied to the
// connection that took them, this must be the same *pgxpool.Conn used for
// TryLockPartition, the VACUUM, and UnlockPartition/Release.
type CompactionLock struct {
	conn   *pgxpool.Conn
	oid    uint32
	locked bool
}

// TryLockPartition acquires the connection-scoped advisory lock for
// partitionName if it is not already held elsewhere (another instance/run
// compacting the same partition), returning ok=false without blocking if
// not. The lock is released by CompactionLock.Release.
func (s *Store) TryLockPartition(ctx context.Context, partitionName string) (*CompactionLock, bool, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("db: acquire conn for compaction lock: %w", err)
	}

	var oid uint32
	if err := conn.QueryRow(ctx, `SELECT $1::regclass::oid`, partitionName).Scan(&oid); err != nil {
		conn.Release()
		return nil, false, fmt.Errorf("db: resolve oid for %s: %w", partitionName, err)
	}

	var acquired bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1, $2)`, compactionAdvisoryLockClass, int32(oid)).Scan(&acquired); err != nil {
		conn.Release()
		return nil, false, fmt.Errorf("db: try advisory lock for %s: %w", partitionName, err)
	}
	if !acquired {
		conn.Release()
		return nil, false, nil
	}
	return &CompactionLock{conn: conn, oid: oid, locked: true}, true, nil
}

// Release unlocks the advisory lock (if held) and returns the connection to
// the pool. Safe to call once; subsequent calls are no-ops.
func (l *CompactionLock) Release(ctx context.Context) {
	if l == nil || l.conn == nil {
		return
	}
	if l.locked {
		var unlocked bool
		if err := l.conn.QueryRow(ctx, `SELECT pg_advisory_unlock($1, $2)`, compactionAdvisoryLockClass, int32(l.oid)).Scan(&unlocked); err != nil {
			// The connection is being released to the pool regardless; log at
			// the call site via the returned error semantics of the caller.
			_ = err
		}
		l.locked = false
	}
	l.conn.Release()
	l.conn = nil
}

// VacuumFullAnalyzePartition runs VACUUM (FULL, ANALYZE) on partitionName
// using the lock's dedicated connection with lock_timeout set, so a
// contended lock fails fast instead of queueing behind stragglers. VACUUM
// cannot run inside a transaction block, so this issues a plain autocommit
// Exec — never wrapped in BEGIN/COMMIT. lock_timeout is a session GUC on a
// connection borrowed from the pool: it is explicitly RESET afterward so it
// can never leak into a later pooled use of this connection.
func (l *CompactionLock) VacuumFullAnalyzePartition(ctx context.Context, partitionName string, lockTimeout time.Duration) error {
	if _, err := l.conn.Exec(ctx, fmt.Sprintf("SET lock_timeout = '%dms'", lockTimeout.Milliseconds())); err != nil {
		return fmt.Errorf("db: set lock_timeout: %w", err)
	}
	defer l.conn.Exec(context.Background(), "RESET lock_timeout") //nolint:errcheck

	identifier := pgx.Identifier{partitionName}.Sanitize()
	if _, err := l.conn.Exec(ctx, fmt.Sprintf("VACUUM (FULL, ANALYZE) %s", identifier)); err != nil {
		return fmt.Errorf("db: vacuum full analyze %s: %w", partitionName, err)
	}
	return nil
}

// MarkCompactionComplete inserts the ping_history_compactions row for
// partitionName at CompactionSchemaEpoch. Call only after a successful
// VACUUM. Uses the pool (not the lock's connection) since it is fine for
// this to run on any connection.
func (s *Store) MarkCompactionComplete(ctx context.Context, partitionName string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO ping_history_compactions (partition_name, schema_version, compacted_at) VALUES ($1, $2, now())`,
		partitionName, CompactionSchemaEpoch,
	)
	if err != nil {
		return fmt.Errorf("db: mark compaction complete for %s: %w", partitionName, err)
	}
	return nil
}

// RecordCompactionOutcome persists the attempt in the database (never
// in-memory — an in-memory counter resets on restart and re-enables another
// round of expensive rewrites). On success it clears the failure streak. On
// failure it increments consecutive_failures and, at MaxCompactionFailures,
// sets blocked_at. lastError should distinguish "vacuum failed" from "vacuum
// succeeded but marker write failed" at the call site.
func (s *Store) RecordCompactionOutcome(ctx context.Context, partitionName string, success bool, lastError string) error {
	if success {
		_, err := s.pool.Exec(ctx, `
			INSERT INTO ping_history_compaction_attempts (partition_name, schema_version, consecutive_failures, last_error, last_attempt_at, blocked_at)
			VALUES ($1, $2, 0, NULL, now(), NULL)
			ON CONFLICT (partition_name, schema_version) DO UPDATE
				SET consecutive_failures = 0, last_error = NULL, last_attempt_at = now(), blocked_at = NULL`,
			partitionName, CompactionSchemaEpoch,
		)
		if err != nil {
			return fmt.Errorf("db: record compaction success for %s: %w", partitionName, err)
		}
		return nil
	}

	_, err := s.pool.Exec(ctx, `
		INSERT INTO ping_history_compaction_attempts (partition_name, schema_version, consecutive_failures, last_error, last_attempt_at, blocked_at)
		VALUES ($1, $2, 1, $3, now(), NULL)
		ON CONFLICT (partition_name, schema_version) DO UPDATE
			SET consecutive_failures = ping_history_compaction_attempts.consecutive_failures + 1,
				last_error = $3,
				last_attempt_at = now(),
				blocked_at = CASE
					WHEN ping_history_compaction_attempts.consecutive_failures + 1 >= $4 THEN now()
					ELSE ping_history_compaction_attempts.blocked_at
				END`,
		partitionName, CompactionSchemaEpoch, lastError, MaxCompactionFailures,
	)
	if err != nil {
		return fmt.Errorf("db: record compaction failure for %s: %w", partitionName, err)
	}
	return nil
}

// BlockedCompactionCount returns the current number of partitions blocked
// after MaxCompactionFailures consecutive failures, for the
// pinger_partition_compactions_blocked gauge (a counter cannot represent
// current blocked state — a reset must be able to bring it back down).
func (s *Store) BlockedCompactionCount(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM ping_history_compaction_attempts WHERE schema_version = $1 AND blocked_at IS NOT NULL`,
		CompactionSchemaEpoch,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("db: count blocked compactions: %w", err)
	}
	return count, nil
}
