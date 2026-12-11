package db

import (
	"context"
	"testing"
	"time"
)

// TestMigrateISOWeekPartitionsSplitsIntoSundayWeeks exercises the real
// live-data risk this migration exists to handle: since ISO weeks start
// Monday and Sunday weeks start one day earlier, a legacy ISO-week
// partition's rows must split across two new Sunday-week partitions, with
// zero rows lost or duplicated, and the legacy partition removed.
//
// Legacy ISO week 2021w23 runs Mon 2021-06-07 to Sun 2021-06-13 (exclusive
// upper bound 2021-06-14). It should split into:
//   - Sunday-week ping_history_20210606 (Sun 2021-06-06 .. Sat 2021-06-12)
//   - Sunday-week ping_history_20210613 (Sun 2021-06-13 .. Sat 2021-06-19)
func TestMigrateISOWeekPartitionsSplitsIntoSundayWeeks(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	const legacyName = "ping_history_2021w23"
	const sundayA = "ping_history_20210606"
	const sundayB = "ping_history_20210613"

	t.Cleanup(func() {
		ctx := context.Background()
		s.pool.Exec(ctx, `DROP TABLE IF EXISTS `+legacyName) //nolint:errcheck
		s.pool.Exec(ctx, `DROP TABLE IF EXISTS `+sundayA)     //nolint:errcheck
		s.pool.Exec(ctx, `DROP TABLE IF EXISTS `+sundayB)     //nolint:errcheck
	})

	// Seed a legacy ISO-week partition directly - EnsurePartition only
	// produces the current Sunday-week scheme now, so the old scheme has to
	// be recreated by hand to test migrating away from it.
	if _, err := s.pool.Exec(ctx, `
		CREATE TABLE `+legacyName+` PARTITION OF ping_history
		FOR VALUES FROM ('2021-06-07') TO ('2021-06-14')
	`); err != nil {
		t.Fatalf("seed legacy partition: %v", err)
	}

	rows := []PingSample{
		{TargetID: 900001, Status: "UP", CheckedAt: time.Date(2021, 6, 7, 10, 0, 0, 0, time.UTC)},  // Monday -> Sunday-week A
		{TargetID: 900001, Status: "UP", CheckedAt: time.Date(2021, 6, 12, 23, 0, 0, 0, time.UTC)}, // Saturday -> Sunday-week A
		{TargetID: 900001, Status: "UP", CheckedAt: time.Date(2021, 6, 13, 5, 0, 0, 0, time.UTC)},  // Sunday -> Sunday-week B
	}
	if err := s.WritePingHistoryBatch(ctx, rows); err != nil {
		t.Fatalf("seed rows into legacy partition: %v", err)
	}

	if err := s.MigrateISOWeekPartitions(ctx); err != nil {
		t.Fatalf("MigrateISOWeekPartitions: %v", err)
	}

	var legacyExists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_class WHERE relname = $1)`, legacyName,
	).Scan(&legacyExists); err != nil {
		t.Fatalf("check legacy partition gone: %v", err)
	}
	if legacyExists {
		t.Fatal("legacy partition still exists after migration")
	}

	var countA, countB int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+sundayA).Scan(&countA); err != nil {
		t.Fatalf("count new Sunday-week-A partition: %v", err)
	}
	if countA != 2 {
		t.Errorf("Sunday-week-A (%s) row count = %d, want 2", sundayA, countA)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+sundayB).Scan(&countB); err != nil {
		t.Fatalf("count new Sunday-week-B partition: %v", err)
	}
	if countB != 1 {
		t.Errorf("Sunday-week-B (%s) row count = %d, want 1", sundayB, countB)
	}

	// A second call must be a clean, fast no-op - no legacy partitions
	// remain, so nothing should change and nothing should error.
	if err := s.MigrateISOWeekPartitions(ctx); err != nil {
		t.Fatalf("second MigrateISOWeekPartitions call (expected no-op): %v", err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+sundayA).Scan(&countA); err != nil {
		t.Fatalf("re-count Sunday-week-A after no-op migration: %v", err)
	}
	if countA != 2 {
		t.Errorf("Sunday-week-A row count changed after no-op migration: got %d, want 2", countA)
	}
}

// TestMigrateISOWeekPartitionsNoLegacyPartitionsIsNoop covers the steady
// state every boot after the one real migration: no legacy-named partitions
// exist, so the function must return immediately without touching anything.
func TestMigrateISOWeekPartitionsNoLegacyPartitionsIsNoop(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	if err := s.MigrateISOWeekPartitions(ctx); err != nil {
		t.Fatalf("MigrateISOWeekPartitions with no legacy partitions: %v", err)
	}
}
