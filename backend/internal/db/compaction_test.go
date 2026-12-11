package db

import (
	"context"
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

// TestCompactionLifecycle exercises the full partition-compaction primitive
// set against real Postgres (mem-reduction-plan.md Step 1): eligibility
// listing, the session advisory lock, VACUUM FULL, the marker table, and the
// 3-strike failure-backoff block — the riskiest new code in this session
// (advisory locks and VACUUM FULL are new patterns in this codebase).
func TestCompactionLifecycle(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	// An old partition, far enough in the past to be compaction-eligible
	// with a 1-hour thinAfterHours, that no other test touches.
	oldWeek := time.Date(2020, 3, 2, 0, 0, 0, 0, time.UTC) // an arbitrary Monday
	if err := s.EnsurePartition(ctx, oldWeek); err != nil {
		t.Fatalf("EnsurePartition: %v", err)
	}
	_, dateKey := domain.SundayWeekBounds(oldWeek)
	partitionName := partitionNameFor(dateKey)

	t.Cleanup(func() {
		ctx := context.Background()
		s.pool.Exec(ctx, `DELETE FROM ping_history_compactions WHERE partition_name = $1`, partitionName)         //nolint:errcheck
		s.pool.Exec(ctx, `DELETE FROM ping_history_compaction_attempts WHERE partition_name = $1`, partitionName) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM ping_history_compactions WHERE partition_name = $1`, partitionName); err != nil {
		t.Fatalf("cleanup marker: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM ping_history_compaction_attempts WHERE partition_name = $1`, partitionName); err != nil {
		t.Fatalf("cleanup attempts: %v", err)
	}

	// Seed one row so the partition is non-trivially sized.
	if err := s.WritePingHistoryBatch(ctx, []PingSample{
		{TargetID: 424242, Status: "UP", CheckedAt: oldWeek.Add(1 * time.Hour)},
	}); err != nil {
		t.Fatalf("seed ping_history: %v", err)
	}
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM ping_history WHERE target_id = 424242`) //nolint:errcheck
	})

	// ── Eligibility: the old partition must show up (age-eligible, unmarked, unblocked). ──
	candidates, err := s.EligibleCompactionPartitions(ctx, 1, time.Now())
	if err != nil {
		t.Fatalf("EligibleCompactionPartitions: %v", err)
	}
	if !containsPartition(candidates, partitionName) {
		t.Fatalf("expected %s to be eligible, candidates = %+v", partitionName, candidates)
	}

	// ── MAINTAIN privilege: the seeding role owns everything in this test DB. ──
	hasPriv, err := s.HasMaintainPrivilege(ctx, partitionName)
	if err != nil {
		t.Fatalf("HasMaintainPrivilege: %v", err)
	}
	if !hasPriv {
		t.Fatal("expected the test role to have MAINTAIN/owner privilege on its own partition")
	}

	// ── Advisory lock: acquire, verify a second attempt is refused, release, re-acquire. ──
	lock, acquired, err := s.TryLockPartition(ctx, partitionName)
	if err != nil {
		t.Fatalf("TryLockPartition: %v", err)
	}
	if !acquired {
		t.Fatal("expected the first TryLockPartition to succeed")
	}

	_, acquiredAgain, err := s.TryLockPartition(ctx, partitionName)
	if err != nil {
		t.Fatalf("second TryLockPartition: %v", err)
	}
	if acquiredAgain {
		t.Fatal("expected a second concurrent TryLockPartition on the same partition to be refused")
	}

	// ── VACUUM FULL through the held lock's connection. ──
	if err := lock.VacuumFullAnalyzePartition(ctx, partitionName, 5*time.Second); err != nil {
		t.Fatalf("VacuumFullAnalyzePartition: %v", err)
	}

	if err := s.MarkCompactionComplete(ctx, partitionName); err != nil {
		t.Fatalf("MarkCompactionComplete: %v", err)
	}
	if err := s.RecordCompactionOutcome(ctx, partitionName, true, ""); err != nil {
		t.Fatalf("RecordCompactionOutcome(success): %v", err)
	}
	lock.Release(ctx)

	// ── Eligibility again: the now-marked partition must be excluded. ──
	candidates, err = s.EligibleCompactionPartitions(ctx, 1, time.Now())
	if err != nil {
		t.Fatalf("EligibleCompactionPartitions after marking: %v", err)
	}
	if containsPartition(candidates, partitionName) {
		t.Fatalf("expected %s to be excluded after marking compacted, candidates = %+v", partitionName, candidates)
	}

	// ── Failure backoff: 3 consecutive failures must block the partition. ──
	for i := 0; i < MaxCompactionFailures; i++ {
		if err := s.RecordCompactionOutcome(ctx, partitionName, false, "synthetic test failure"); err != nil {
			t.Fatalf("RecordCompactionOutcome(failure #%d): %v", i+1, err)
		}
	}
	blockedCount, err := s.BlockedCompactionCount(ctx)
	if err != nil {
		t.Fatalf("BlockedCompactionCount: %v", err)
	}
	if blockedCount < 1 {
		t.Errorf("BlockedCompactionCount = %d, want >= 1 after %d consecutive failures", blockedCount, MaxCompactionFailures)
	}

	blocked, err := s.isCompactionBlocked(ctx, partitionName)
	if err != nil {
		t.Fatalf("isCompactionBlocked: %v", err)
	}
	if !blocked {
		t.Errorf("expected %s to be blocked after %d consecutive failures", partitionName, MaxCompactionFailures)
	}

	// A success resets the streak and clears the block.
	if err := s.RecordCompactionOutcome(ctx, partitionName, true, ""); err != nil {
		t.Fatalf("RecordCompactionOutcome(reset): %v", err)
	}
	blocked, err = s.isCompactionBlocked(ctx, partitionName)
	if err != nil {
		t.Fatalf("isCompactionBlocked after reset: %v", err)
	}
	if blocked {
		t.Error("expected a subsequent success to clear the block")
	}
}

// TestMeasuredDatabaseAndWALBytesAndMaxWalSize verifies the two disk-space-
// gate measurement queries (pg_database_size/pg_ls_waldir and
// pg_settings.max_wal_size) actually execute against real Postgres and
// return plausible positive values — pg_ls_waldir in particular requires
// pg_monitor/superuser and is easy to get wrong without a live check (see
// the MAINTAIN-privilege bug this same integration-testing approach already
// caught above).
func TestMeasuredDatabaseAndWALBytesAndMaxWalSize(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	used, err := s.MeasuredDatabaseAndWALBytes(ctx)
	if err != nil {
		t.Fatalf("MeasuredDatabaseAndWALBytes: %v", err)
	}
	if used <= 0 {
		t.Errorf("MeasuredDatabaseAndWALBytes = %d, want > 0", used)
	}

	maxWAL, err := s.MaxWalSizeBytes(ctx)
	if err != nil {
		t.Fatalf("MaxWalSizeBytes: %v", err)
	}
	if maxWAL <= 0 {
		t.Errorf("MaxWalSizeBytes = %d, want > 0", maxWAL)
	}
}

func containsPartition(candidates []CompactionCandidate, name string) bool {
	for _, c := range candidates {
		if c.Name == name {
			return true
		}
	}
	return false
}

func partitionNameFor(dateKey string) string {
	return "ping_history_" + dateKey
}
