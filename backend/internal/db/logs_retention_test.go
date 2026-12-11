package db

import (
	"context"
	"testing"
	"time"
)

// TestPurgeStatusChangeLogsBatchKeepsNewestPerEntity is the keep-newest-guard
// regression test called for by mem-reduction-plan.md Step 6: readers
// (devices.go, targets.go, dashboard_snapshot.go, status_history.go) depend
// on every entity always having at least its latest status_change row, even
// when that row is itself older than the retention cutoff.
func TestPurgeStatusChangeLogsBatchKeepsNewestPerEntity(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	// Distinct entity_id values unlikely to collide with other tests sharing this DB.
	const entityA, entityB int64 = 987650001, 987650002
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM logs WHERE entity_id IN ($1, $2)`, entityA, entityB) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM logs WHERE entity_id IN ($1, $2)`, entityA, entityB); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	now := time.Now().UTC()
	veryOld := now.AddDate(0, 0, -400)
	old := now.AddDate(0, 0, -300)   // past a 180d cutoff
	recent := now.AddDate(0, 0, -10) // within a 180d cutoff

	insert := func(entityID int64, ts time.Time) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO logs (entity_type, entity_id, action_type, timestamp)
			VALUES ('target', $1, 'status_change', $2)`, entityID, ts,
		); err != nil {
			t.Fatalf("insert log row: %v", err)
		}
	}

	// Entity A: two old rows past cutoff (the newest of these two must
	// survive as A's only status_change row) plus nothing recent.
	insert(entityA, veryOld)
	insert(entityA, old)
	// Entity B: one old row past cutoff (would be "newest" and protected)
	// plus one recent row (also protected, and additionally not even past
	// cutoff) — the old row here must be deleted since it is NOT B's newest.
	insert(entityB, old)
	insert(entityB, recent)

	cutoff := now.AddDate(0, 0, -180)

	countForEntity := func(entityID int64) int {
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM logs WHERE entity_id = $1 AND action_type = 'status_change'`, entityID).Scan(&n); err != nil {
			t.Fatalf("count rows for entity %d: %v", entityID, err)
		}
		return n
	}

	if got := countForEntity(entityA); got != 2 {
		t.Fatalf("entity A pre-purge row count = %d, want 2", got)
	}
	if got := countForEntity(entityB); got != 2 {
		t.Fatalf("entity B pre-purge row count = %d, want 2", got)
	}

	// Purge in a loop until nothing more is eligible (batch size is large
	// relative to this test's tiny row count, so one call suffices, but
	// looping matches how the worker actually drives this).
	for {
		deleted, err := s.PurgeStatusChangeLogsBatch(ctx, cutoff, 1000)
		if err != nil {
			t.Fatalf("PurgeStatusChangeLogsBatch: %v", err)
		}
		if deleted == 0 {
			break
		}
	}

	if got := countForEntity(entityA); got != 1 {
		t.Errorf("entity A post-purge row count = %d, want 1 (only its newest row kept, even though it is itself past cutoff)", got)
	}
	if got := countForEntity(entityB); got != 1 {
		t.Errorf("entity B post-purge row count = %d, want 1 (the old non-newest row deleted, the recent newest row kept)", got)
	}

	// Verify it was specifically the NEWEST row that survived for entity A.
	var survivingTS time.Time
	if err := s.pool.QueryRow(ctx, `SELECT timestamp FROM logs WHERE entity_id = $1 AND action_type = 'status_change'`, entityA).Scan(&survivingTS); err != nil {
		t.Fatalf("query surviving row for entity A: %v", err)
	}
	if !survivingTS.Equal(old.Truncate(time.Microsecond)) {
		t.Errorf("entity A surviving row timestamp = %v, want the newest (%v), not the oldest (%v)", survivingTS, old, veryOld)
	}
}

// TestPurgeAuditLogsBatchExcludesStatusChange verifies the null-safe audit
// predicate (action_type IS DISTINCT FROM 'status_change') purges old
// non-status_change rows while never touching status_change rows, even ones
// long past the audit cutoff.
func TestPurgeAuditLogsBatchExcludesStatusChange(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	const entityID int64 = 987650003
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM logs WHERE entity_id = $1`, entityID) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM logs WHERE entity_id = $1`, entityID); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	now := time.Now().UTC()
	old := now.AddDate(0, 0, -200) // past a 90d audit cutoff

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO logs (entity_type, entity_id, action_type, timestamp) VALUES
		('device', $1, 'update', $2),
		('target', $1, 'status_change', $2)`, entityID, old,
	); err != nil {
		t.Fatalf("seed rows: %v", err)
	}

	cutoff := now.AddDate(0, 0, -90)
	deleted, err := s.PurgeAuditLogsBatch(ctx, cutoff, 1000)
	if err != nil {
		t.Fatalf("PurgeAuditLogsBatch: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("PurgeAuditLogsBatch deleted = %d, want 1 (only the 'update' row)", deleted)
	}

	var remainingActionType string
	if err := s.pool.QueryRow(ctx, `SELECT action_type FROM logs WHERE entity_id = $1`, entityID).Scan(&remainingActionType); err != nil {
		t.Fatalf("query remaining row: %v", err)
	}
	if remainingActionType != "status_change" {
		t.Errorf("remaining row action_type = %q, want status_change (audit purge must never touch status_change rows)", remainingActionType)
	}
}

// TestCountEligibleLogsMatchesPurgeBehavior verifies the purge-lag gauge
// queries agree with what the purge batches actually delete — an
// intentionally-retained newest-per-entity row must not count as eligible
// (otherwise the gauge would stay permanently positive).
func TestCountEligibleLogsMatchesPurgeBehavior(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	const entityID int64 = 987650004
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM logs WHERE entity_id = $1`, entityID) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM logs WHERE entity_id = $1`, entityID); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	now := time.Now().UTC()
	old := now.AddDate(0, 0, -300)

	// Single old row: it is the entity's newest (and only) status_change
	// row, so it must be protected and NOT counted as eligible.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO logs (entity_type, entity_id, action_type, timestamp)
		VALUES ('target', $1, 'status_change', $2)`, entityID, old,
	); err != nil {
		t.Fatalf("seed row: %v", err)
	}

	cutoff := now.AddDate(0, 0, -180)
	before, err := s.CountEligibleStatusChangeLogs(ctx, cutoff)
	if err != nil {
		t.Fatalf("CountEligibleStatusChangeLogs: %v", err)
	}

	// Add a newer row for the same entity — now the old row is no longer
	// the newest and must become eligible.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO logs (entity_type, entity_id, action_type, timestamp)
		VALUES ('target', $1, 'status_change', $2)`, entityID, now,
	); err != nil {
		t.Fatalf("seed newer row: %v", err)
	}
	after, err := s.CountEligibleStatusChangeLogs(ctx, cutoff)
	if err != nil {
		t.Fatalf("CountEligibleStatusChangeLogs (after): %v", err)
	}

	if after != before+1 {
		t.Errorf("eligible count after adding a newer row = %d, want %d (the old row should have become eligible once it was no longer the newest)", after, before+1)
	}
}
