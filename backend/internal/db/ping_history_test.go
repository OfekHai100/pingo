package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWritePingHistoryBatchSkipsEmptyBatch(t *testing.T) {
	t.Parallel()

	if err := (&Store{}).WritePingHistoryBatch(context.Background(), nil); err != nil {
		t.Fatalf("WritePingHistoryBatch(nil) error = %v, want nil", err)
	}
}

// TestWritePingHistoryBatchRejectsConflictingThresholdTuples verifies the
// intra-batch validation runs (and fails loudly) before ever touching the DB
// pool — a conflicting batch on a Store with a nil pool must return an error,
// not panic, proving validation genuinely happens first.
func TestWritePingHistoryBatchRejectsConflictingThresholdTuples(t *testing.T) {
	t.Parallel()

	rows := []PingSample{
		{TargetID: 1, Status: "UP", CheckedAt: time.Now(), ThresholdVersion: 7, EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
		{TargetID: 2, Status: "UP", CheckedAt: time.Now(), ThresholdVersion: 7, EffLossPct: 20, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
	}

	err := (&Store{}).WritePingHistoryBatch(context.Background(), rows)
	if err == nil {
		t.Fatal("expected an error for two samples sharing version 7 with different eff_loss_pct, got nil")
	}
	if !strings.Contains(err.Error(), "conflicting threshold tuples") {
		t.Errorf("error = %v, want it to mention conflicting threshold tuples", err)
	}
}

func TestValidateBatchThresholdTuplesSkipsZeroVersion(t *testing.T) {
	t.Parallel()

	rows := []PingSample{
		{TargetID: 1, Status: "UP", CheckedAt: time.Now()}, // ThresholdVersion 0 (NULL)
	}
	versions, _, err := validateBatchThresholdTuples(rows)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(versions) != 0 {
		t.Errorf("versions = %v, want empty (zero version must not be tracked)", versions)
	}
}

func TestValidateBatchThresholdTuplesAllowsSameVersionSameTuple(t *testing.T) {
	t.Parallel()

	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC) // earlier — should win as first_seen_at
	rows := []PingSample{
		{TargetID: 1, CheckedAt: t1, ThresholdVersion: 3, EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
		{TargetID: 2, CheckedAt: t2, ThresholdVersion: 3, EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
	}
	versions, firstSeenAt, err := validateBatchThresholdTuples(rows)
	if err != nil {
		t.Fatalf("unexpected error for identical tuples sharing a version: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions = %v, want exactly 1 entry", versions)
	}
	if !firstSeenAt[3].Equal(t2) {
		t.Errorf("firstSeenAt[3] = %v, want the earlier timestamp %v", firstSeenAt[3], t2)
	}
}

func TestValidateBatchThresholdTuplesRejectsConflict(t *testing.T) {
	t.Parallel()

	rows := []PingSample{
		{TargetID: 1, CheckedAt: time.Now(), ThresholdVersion: 5, EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 250, EffSuccessPct: 80},
		{TargetID: 2, CheckedAt: time.Now(), ThresholdVersion: 5, EffLossPct: 10, EffBadLossPct: 50, EffJitterMs: 100, EffBadJitterMs: 999, EffSuccessPct: 80}, // eff_bad_jitter_ms differs
	}
	_, _, err := validateBatchThresholdTuples(rows)
	if err == nil {
		t.Fatal("expected an error for conflicting eff_bad_jitter_ms under the same version")
	}
}

func TestPingSampleToCopyRowUsesAllSchemaColumns(t *testing.T) {
	t.Parallel()

	checkedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	row := pingSampleToCopyRow(PingSample{
		TargetID:         42,
		Status:           "UP",
		LatencyMs:        12,
		PacketLossPct:    1.5,
		JitterMs:         3,
		CheckedAt:        checkedAt,
		Quality:          "GOOD",
		ReasonCode:       "clean",
		ThresholdVersion: 7,
		EffLossPct:       20,
		EffBadLossPct:    50,
		EffJitterMs:      100,
		EffBadJitterMs:   250,
		EffSuccessPct:    80,
	})

	// mem-reduction-plan.md Step 4: eff_* columns dropped from the
	// ping_history COPY (migration 055) — they live in threshold_versions
	// now, upserted separately by WritePingHistoryBatch. 9 columns remain:
	// target_id, status, latency_ms, packet_loss_pct, jitter_ms, checked_at,
	// quality, reason_code, threshold_version.
	if len(row) != 9 {
		t.Fatalf("copy column count = %d, want 9", len(row))
	}
	// Legacy columns
	if row[0] != int64(42) {
		t.Fatalf("target_id = %v, want 42", row[0])
	}
	if row[1] != "UP" {
		t.Fatalf("status = %v, want UP", row[1])
	}
	if row[2] != 12 {
		t.Fatalf("latency_ms = %v, want 12", row[2])
	}
	if row[3] != float32(1.5) {
		t.Fatalf("packet_loss_pct = %v, want 1.5", row[3])
	}
	if row[4] != 3 {
		t.Fatalf("jitter_ms = %v, want 3", row[4])
	}
	if row[5] != checkedAt {
		t.Fatalf("checked_at = %v, want %v", row[5], checkedAt)
	}
	// Evidence columns
	if row[6] != "GOOD" {
		t.Fatalf("quality = %v, want GOOD", row[6])
	}
	if row[7] != "clean" {
		t.Fatalf("reason_code = %v, want clean", row[7])
	}
	if row[8] != int32(7) {
		t.Fatalf("threshold_version = %v, want 7", row[8])
	}
}

func TestPingSampleToCopyRowNullsZeroEvidenceFields(t *testing.T) {
	t.Parallel()

	// A sample with no evidence fields set (zero/empty) must produce NULLs.
	row := pingSampleToCopyRow(PingSample{TargetID: 1, Status: "DOWN", CheckedAt: time.Now()})

	if len(row) != 9 {
		t.Fatalf("unexpected row shape: cols=%d", len(row))
	}
	for _, col := range []int{6, 7, 8} {
		if row[col] != nil {
			t.Errorf("evidence column (index %d) = %v, want nil", col, row[col])
		}
	}
}
