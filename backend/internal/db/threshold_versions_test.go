package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestFetchPingHistorySamplesThresholdJoinSemantics is the backfill+join
// equivalence test called for by mem-reduction-plan.md Step 4: verifies the
// LEFT JOIN threshold_versions read path against real Postgres for all three
// cases — NULL threshold_version, a version with a matching lookup row, and
// (the integrity-error case) a version with no matching row.
func TestFetchPingHistorySamplesThresholdJoinSemantics(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	if err := s.EnsureCurrentAndNextPartitions(ctx); err != nil {
		t.Fatalf("EnsureCurrentAndNextPartitions: %v", err)
	}

	// Use a target_id unlikely to collide with other tests sharing this DB.
	const targetID int64 = 987654321
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM ping_history WHERE target_id = $1`, targetID)    //nolint:errcheck
		s.pool.Exec(context.Background(), `DELETE FROM threshold_versions WHERE version IN (555, 556)`) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM ping_history WHERE target_id = $1`, targetID); err != nil {
		t.Fatalf("cleanup ping_history: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM threshold_versions WHERE version IN (555, 556)`); err != nil {
		t.Fatalf("cleanup threshold_versions: %v", err)
	}

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO threshold_versions (version, eff_loss_pct, eff_bad_loss_pct, eff_jitter_ms, eff_bad_jitter_ms, eff_success_pct, first_seen_at)
		VALUES (555, 10, 50, 100, 250, 80, now())`); err != nil {
		t.Fatalf("seed threshold_versions: %v", err)
	}

	base := time.Now().UTC().Add(-1 * time.Hour).Truncate(time.Second)
	rows := []PingSample{
		// NULL threshold_version — must yield Thresholds == nil.
		{TargetID: targetID, Status: "UP", LatencyMs: 5, CheckedAt: base},
		// Valid version with a matching threshold_versions row.
		{TargetID: targetID, Status: "UP", LatencyMs: 6, CheckedAt: base.Add(1 * time.Minute), ThresholdVersion: 555,
			EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
	}
	if err := s.WritePingHistoryBatch(ctx, rows); err != nil {
		t.Fatalf("WritePingHistoryBatch: %v", err)
	}

	from := base.Add(-1 * time.Minute)
	to := base.Add(10 * time.Minute)
	_, samples, err := s.FetchPingHistorySamples(ctx, targetID, from, to)
	if err != nil {
		t.Fatalf("FetchPingHistorySamples: %v", err)
	}
	if len(samples) != 2 {
		t.Fatalf("samples = %d, want 2", len(samples))
	}
	if samples[0].Thresholds != nil {
		t.Errorf("sample with NULL threshold_version: Thresholds = %+v, want nil", samples[0].Thresholds)
	}
	if samples[1].Thresholds == nil {
		t.Fatal("sample with threshold_version=555: Thresholds = nil, want a populated struct")
	}
	if samples[1].Thresholds.LossPct != 10 || samples[1].Thresholds.BadLossPct != 50 ||
		samples[1].Thresholds.JitterMs != 100 || samples[1].Thresholds.BadJitterMs != 250 || samples[1].Thresholds.SuccessPct != 80 {
		t.Errorf("sample Thresholds = %+v, want {10 50 100 250 80}", samples[1].Thresholds)
	}

	// Integrity-error case: a threshold_version with no matching
	// threshold_versions row must surface as an error, not silently
	// degrade to nil. Insert directly (bypassing WritePingHistoryBatch's
	// own upsert-and-verify, which would itself refuse this) to simulate
	// data corruption / an out-of-band write.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO ping_history (target_id, status, latency_ms, packet_loss_pct, jitter_ms, checked_at, threshold_version)
		VALUES ($1, 'UP', 7, 0, 0, $2, 556)`, targetID, base.Add(2*time.Minute)); err != nil {
		t.Fatalf("seed orphaned threshold_version row: %v", err)
	}

	_, _, err = s.FetchPingHistorySamples(ctx, targetID, from, to)
	if err == nil {
		t.Fatal("expected an integrity error for threshold_version=556 with no matching threshold_versions row")
	}
	if !strings.Contains(err.Error(), "integrity error") {
		t.Errorf("error = %v, want it to mention 'integrity error'", err)
	}
}
