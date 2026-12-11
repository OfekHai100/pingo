package db

import (
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

func TestParsePingHistoryPartitionName(t *testing.T) {
	t.Parallel()

	// 2026-07-12 is a Sunday.
	start, end, ok := parsePingHistoryPartitionName("ping_history_20260712")
	if !ok {
		t.Fatal("expected valid partition name")
	}
	if got := start.Format("2006-01-02"); got != "2026-07-12" {
		t.Fatalf("start = %s, want 2026-07-12", got)
	}
	if got := end.Format("2006-01-02"); got != "2026-07-19" {
		t.Fatalf("end = %s, want 2026-07-19", got)
	}
}

func TestParsePingHistoryPartitionNameRejectsInvalid(t *testing.T) {
	t.Parallel()

	// 2026-07-13 is a Monday, not a Sunday - not a valid partition date key.
	if _, _, ok := parsePingHistoryPartitionName("ping_history_20260713"); ok {
		t.Fatal("expected non-Sunday date key to be rejected")
	}
	if _, _, ok := parsePingHistoryPartitionName("ping_history_2026w03"); ok {
		t.Fatal("expected legacy ISO-week name to be rejected by the current-scheme parser")
	}
	if _, _, ok := parsePingHistoryPartitionName("unrelated_20260712"); ok {
		t.Fatal("expected unrelated table name to be rejected")
	}
	if _, _, ok := parsePingHistoryPartitionName("ping_history_notadate"); ok {
		t.Fatal("expected non-numeric key to be rejected")
	}
}

func TestPingHistoryPartitionOlderThanOnlyDropsWholeExpiredWeeks(t *testing.T) {
	t.Parallel()

	// Sundays: 2026-06-28, 2026-07-05, 2026-07-12.
	cutoff := time.Date(2026, time.July, 8, 12, 0, 0, 0, time.UTC)

	if !pingHistoryPartitionOlderThan("ping_history_20260628", cutoff) {
		t.Fatal("expected partition ending before cutoff to be expired")
	}
	if pingHistoryPartitionOlderThan("ping_history_20260705", cutoff) {
		t.Fatal("expected partition overlapping cutoff week to be kept")
	}
	if pingHistoryPartitionOlderThan("ping_history_20260712", cutoff) {
		t.Fatal("expected newer partition to be kept")
	}
}

func TestEnsurePartitionNamesBySundayDateKey(t *testing.T) {
	t.Parallel()

	// A Wednesday should be named after the Sunday that starts its week -
	// EnsurePartition/parsePingHistoryPartitionName must agree with
	// domain.SundayWeekBounds, the single canonical source for this.
	weekStart, dateKey := domain.SundayWeekBounds(time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC))
	if got := weekStart.Format("2006-01-02"); got != "2026-07-12" {
		t.Fatalf("weekStart = %s, want 2026-07-12", got)
	}
	if dateKey != "20260712" {
		t.Fatalf("dateKey = %s, want 20260712", dateKey)
	}
}
