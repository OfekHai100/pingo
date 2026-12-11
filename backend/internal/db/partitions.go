package db

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

// pingHistoryPartitionNameRe matches the current Sunday-week partition
// naming scheme: ping_history_<YYYYMMDD>, where YYYYMMDD is the Sunday that
// starts the partition's week (Israel's calendar convention - see
// domain.StartOfSundayWeek). Naming by explicit date, rather than by a
// week-of-year number, sidesteps any "which year does this week belong to"
// ambiguity entirely - there is nothing to get wrong at a Dec/Jan boundary.
var pingHistoryPartitionNameRe = regexp.MustCompile(`^ping_history_(\d{8})$`)

func (s *Store) EnsurePartition(ctx context.Context, t time.Time) error {
	return ensurePartitionOn(ctx, s.pool, t)
}

// ensurePartitionOn does the real work of EnsurePartition against any
// sqlExecer (the pool for normal use, or a transaction - see
// MigrateISOWeekPartitions in partitions_migrate.go, which must create new
// Sunday partitions as part of the same atomic transaction that detaches the
// legacy partitions they replace).
func ensurePartitionOn(ctx context.Context, exec sqlExecer, t time.Time) error {
	weekStart, dateKey := domain.SundayWeekBounds(t)
	partName := fmt.Sprintf("ping_history_%s", dateKey)
	weekEnd := weekStart.AddDate(0, 0, 7)

	sql := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s PARTITION OF ping_history
		FOR VALUES FROM ('%s') TO ('%s')
	`, partName, weekStart.Format("2006-01-02"), weekEnd.Format("2006-01-02"))

	_, err := exec.Exec(ctx, sql)
	if err != nil {
		return fmt.Errorf("db: failed to create partition %s: %w", partName, err)
	}
	log.Printf("db: ensured partition %s", partName)
	return nil
}

func (s *Store) EnsureCurrentAndNextPartitions(ctx context.Context) error {
	now := time.Now()
	if err := s.EnsurePartition(ctx, now); err != nil {
		return err
	}
	return s.EnsurePartition(ctx, now.AddDate(0, 0, 7))
}

func (s *Store) DropPartitionsOlderThanDays(ctx context.Context, days int) error {
	if days <= 0 {
		return nil
	}

	return s.dropPartitionsOlderThanDays(ctx, days, time.Now().UTC())
}

func (s *Store) dropPartitionsOlderThanDays(ctx context.Context, days int, now time.Time) error {
	cutoff := now.UTC().AddDate(0, 0, -days)

	rows, err := s.pool.Query(ctx, `
		SELECT child_ns.nspname, child.relname
		FROM pg_inherits
		JOIN pg_class parent ON parent.oid = pg_inherits.inhparent
		JOIN pg_class child ON child.oid = pg_inherits.inhrelid
		JOIN pg_namespace child_ns ON child_ns.oid = child.relnamespace
		WHERE parent.oid = 'ping_history'::regclass
	`)
	if err != nil {
		return fmt.Errorf("db: failed to list ping_history partitions: %w", err)
	}
	defer rows.Close()

	type partitionRef struct {
		schema string
		name   string
	}

	var expired []partitionRef
	for rows.Next() {
		var schema, name string
		if err := rows.Scan(&schema, &name); err != nil {
			return fmt.Errorf("db: failed to read ping_history partition row: %w", err)
		}
		if pingHistoryPartitionOlderThan(name, cutoff) {
			expired = append(expired, partitionRef{schema: schema, name: name})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("db: failed while listing ping_history partitions: %w", err)
	}

	for _, part := range expired {
		identifier := pgx.Identifier{part.schema, part.name}.Sanitize()
		if _, err := s.pool.Exec(ctx, fmt.Sprintf("DROP TABLE IF EXISTS %s", identifier)); err != nil {
			return fmt.Errorf("db: failed to drop old ping_history partition %s.%s: %w", part.schema, part.name, err)
		}
		log.Printf("db: dropped old ping_history partition %s.%s", part.schema, part.name)
	}

	if len(expired) > 0 {
		log.Printf("db: dropped %d ping_history partitions older than %s", len(expired), cutoff.Format("2006-01-02"))
	}
	return nil
}

func pingHistoryPartitionOlderThan(name string, cutoff time.Time) bool {
	_, weekEnd, ok := parsePingHistoryPartitionName(name)
	return ok && !weekEnd.After(cutoff.UTC())
}

func parsePingHistoryPartitionName(name string) (time.Time, time.Time, bool) {
	matches := pingHistoryPartitionNameRe.FindStringSubmatch(name)
	if matches == nil {
		return time.Time{}, time.Time{}, false
	}

	weekStart, err := time.Parse("20060102", matches[1])
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	// A valid partition name's date key is always itself a Sunday - anything
	// else could not have been produced by EnsurePartition/SundayWeekBounds.
	if weekStart.Weekday() != time.Sunday {
		return time.Time{}, time.Time{}, false
	}
	return weekStart, weekStart.AddDate(0, 0, 7), true
}
