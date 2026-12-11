package db

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// legacyISOWeekPartitionNameRe matches the OLD (pre-Sunday-week-convention)
// ping_history partition naming scheme: ping_history_<ISOyear>w<ISOweek>,
// Monday-anchored (Go's t.ISOWeek()). This project uses Israel's calendar
// convention (weeks run Sunday->Saturday, see domain.StartOfSundayWeek) - no
// exceptions. This regex, and everything else in this file, exists solely to
// find and convert any partitions still using the old scheme; nothing else
// in the codebase should ever produce a name matching it again.
var legacyISOWeekPartitionNameRe = regexp.MustCompile(`^ping_history_(\d{4})w(\d{2})$`)

// sqlExecer is the minimal surface both *pgxpool.Pool and pgx.Tx implement,
// letting ensurePartitionOn create a partition either standalone (normal
// startup path) or as part of a larger transaction (the migration below).
type sqlExecer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// MigrateISOWeekPartitions finds any ping_history partitions still using the
// legacy ISO-week (Monday-Sunday) naming/boundaries and converts them to the
// current Sunday-Saturday scheme, preserving every row. Idempotent and safe
// to call unconditionally on every boot: a single catalog query determines
// whether any legacy partitions remain, and if none do this is a fast no-op.
// Must run before EnsureCurrentAndNextPartitions and before the scheduler
// starts writing, so no in-flight insert can ever target a partition that is
// mid-migration.
//
// Since ISO weeks start Monday and Sunday weeks start one day earlier, every
// legacy partition's data spans parts of two Sunday-weeks, and adjacent
// legacy partitions' date ranges are adjacent to each other - so the Sunday
// partitions that replace any one legacy partition necessarily overlap its
// still-attached neighbor. Postgres forbids overlapping partition bounds on
// one parent, so this must detach every legacy partition first (freeing the
// whole date range) before creating any new Sunday partition, rather than
// converting them one at a time. The whole operation runs in a single
// transaction: a row-count mismatch (or any other error) aborts with the
// original ISO-week partitions fully intact, never a half-migrated state.
func (s *Store) MigrateISOWeekPartitions(ctx context.Context) error {
	legacyNames, err := s.listLegacyISOWeekPartitions(ctx)
	if err != nil {
		return err
	}
	if len(legacyNames) == 0 {
		return nil
	}
	sort.Strings(legacyNames) // stable, readable processing/log order only

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("db: begin ISO-week partition migration tx: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	type legacyPartition struct {
		name               string
		weekStart, weekEnd time.Time
		rowsBefore         int64
	}
	legacy := make([]legacyPartition, 0, len(legacyNames))

	// Phase 1: detach every legacy partition, capturing its row count and
	// date range first.
	for _, name := range legacyNames {
		weekStart, weekEnd, ok := parseLegacyISOWeekPartitionName(name)
		if !ok {
			return fmt.Errorf("db: could not parse legacy partition name %s", name)
		}
		identifier := pgx.Identifier{name}.Sanitize()

		var rowsBefore int64
		if err := tx.QueryRow(ctx, fmt.Sprintf("SELECT count(*) FROM %s", identifier)).Scan(&rowsBefore); err != nil {
			return fmt.Errorf("db: count rows in legacy partition %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf("ALTER TABLE ping_history DETACH PARTITION %s", identifier)); err != nil {
			return fmt.Errorf("db: detach legacy partition %s: %w", name, err)
		}
		legacy = append(legacy, legacyPartition{name: name, weekStart: weekStart, weekEnd: weekEnd, rowsBefore: rowsBefore})
	}

	// Phase 2: now that the whole combined date range is free, create every
	// Sunday-week partition needed to cover it. Steps one day at a time,
	// not seven: a legacy ISO week (Mon-Sun) always overlaps exactly two
	// Sunday-weeks (Sunday-Saturday starts one day earlier), and the second
	// one is touched only by the legacy range's very last day (its own
	// Sunday) - a 7-day stride from weekStart would skip it entirely.
	// ensurePartitionOn is CREATE TABLE IF NOT EXISTS, so redundant calls
	// for days within the same Sunday-week are cheap no-ops.
	for _, lp := range legacy {
		for t := lp.weekStart; t.Before(lp.weekEnd); t = t.AddDate(0, 0, 1) {
			if err := ensurePartitionOn(ctx, tx, t); err != nil {
				return fmt.Errorf("db: ensure Sunday partition covering %s: %w", t.Format("2006-01-02"), err)
			}
		}
	}

	// Phase 3: re-insert every legacy partition's rows into the parent -
	// each row auto-routes to the correct new Sunday-week child by
	// checked_at - and verify no row was lost or duplicated.
	var totalRows int64
	for _, lp := range legacy {
		identifier := pgx.Identifier{lp.name}.Sanitize()
		if _, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO ping_history SELECT * FROM %s", identifier)); err != nil {
			return fmt.Errorf("db: reinsert rows from legacy partition %s: %w", lp.name, err)
		}
		var rowsAfter int64
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM ping_history WHERE checked_at >= $1 AND checked_at < $2`,
			lp.weekStart, lp.weekEnd,
		).Scan(&rowsAfter); err != nil {
			return fmt.Errorf("db: count reinserted rows for legacy partition %s: %w", lp.name, err)
		}
		if rowsAfter != lp.rowsBefore {
			return fmt.Errorf("db: row count mismatch migrating legacy partition %s: before=%d after=%d",
				lp.name, lp.rowsBefore, rowsAfter)
		}
		totalRows += rowsAfter
	}

	// Phase 4: drop the now-empty legacy tables.
	for _, lp := range legacy {
		identifier := pgx.Identifier{lp.name}.Sanitize()
		if _, err := tx.Exec(ctx, fmt.Sprintf("DROP TABLE %s", identifier)); err != nil {
			return fmt.Errorf("db: drop emptied legacy partition %s: %w", lp.name, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("db: commit ISO-week partition migration: %w", err)
	}
	log.Printf("db: migrated %d legacy ISO-week ping_history partition(s) to the Sunday-week scheme (%d rows total)",
		len(legacy), totalRows)
	return nil
}

func (s *Store) listLegacyISOWeekPartitions(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT child.relname
		FROM pg_inherits
		JOIN pg_class parent ON parent.oid = pg_inherits.inhparent
		JOIN pg_class child ON child.oid = pg_inherits.inhrelid
		WHERE parent.oid = 'ping_history'::regclass
	`)
	if err != nil {
		return nil, fmt.Errorf("db: list ping_history partitions for ISO-week migration: %w", err)
	}
	defer rows.Close()

	var legacyNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("db: scan partition name for ISO-week migration: %w", err)
		}
		if legacyISOWeekPartitionNameRe.MatchString(name) {
			legacyNames = append(legacyNames, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: list ping_history partitions rows for ISO-week migration: %w", err)
	}
	return legacyNames, nil
}

func parseLegacyISOWeekPartitionName(name string) (time.Time, time.Time, bool) {
	matches := legacyISOWeekPartitionNameRe.FindStringSubmatch(name)
	if matches == nil {
		return time.Time{}, time.Time{}, false
	}
	year, err := strconv.Atoi(matches[1])
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	week, err := strconv.Atoi(matches[2])
	if err != nil || week < 1 || week > 53 {
		return time.Time{}, time.Time{}, false
	}
	weekStart := legacyISOWeekStart(year, week)
	if actualYear, actualWeek := weekStart.ISOWeek(); actualYear != year || actualWeek != week {
		return time.Time{}, time.Time{}, false
	}
	return weekStart, weekStart.AddDate(0, 0, 7), true
}

func legacyISOWeekStart(isoYear, isoWeek int) time.Time {
	jan4 := time.Date(isoYear, time.January, 4, 0, 0, 0, 0, time.UTC)
	weekday := jan4.Weekday()
	if weekday == time.Sunday {
		weekday = 7
	}
	monday := jan4.AddDate(0, 0, -int(weekday-time.Monday))
	return monday.AddDate(0, 0, (isoWeek-1)*7)
}
