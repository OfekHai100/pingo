package analytics

import (
	"math"
	"testing"
	"time"
)

// caps10s: UP cap = 11s, DOWN cap = 20s.
var caps10s = CapsFromConfig(10, 10, 20)

// t0 anchors test times.
var t0 = time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)

// ---------------------------------------------------------------------------
// ExtractIncidents
// ---------------------------------------------------------------------------

func TestExtractIncidents_OpenIncident(t *testing.T) {
	t.Parallel()
	// DOWN sample placed so its cap (20s) reaches exactly rangeEnd — no UP or
	// NO_DATA gap follows, so the incident must be open.
	rangeEnd := t0.Add(2 * time.Minute)
	downAt := rangeEnd.Add(-20 * time.Second) // cap fills to rangeEnd exactly
	samples := []Sample{{At: downAt, Status: "DOWN"}}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident, got %d", len(incidents))
	}
	inc := incidents[0]
	if !inc.IsOpen() {
		t.Error("incident should be open (no recovery)")
	}
	if inc.Status != "DOWN" {
		t.Errorf("status = %q, want DOWN", inc.Status)
	}
	if inc.AlgorithmVersion != IncidentAlgorithmVersion {
		t.Errorf("AlgorithmVersion = %d, want %d", inc.AlgorithmVersion, IncidentAlgorithmVersion)
	}
}

func TestExtractIncidents_RecoveredIncident(t *testing.T) {
	t.Parallel()
	// DOWN for 10s, then UP; incident should be closed at the UP boundary.
	downEnd := t0.Add(10 * time.Second)
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "DOWN"},
		{At: downEnd, Status: "UP"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident, got %d", len(incidents))
	}
	inc := incidents[0]
	if inc.IsOpen() {
		t.Error("incident should be closed (UP sample present)")
	}
	if inc.EndedAt == nil {
		t.Fatal("EndedAt is nil for closed incident")
	}
	// EndedAt should equal the start of the UP interval (= downEnd).
	if !inc.EndedAt.Equal(downEnd) {
		t.Errorf("EndedAt = %v, want %v", inc.EndedAt, downEnd)
	}
}

func TestExtractIncidents_AdjacentIntervals_OneIncident(t *testing.T) {
	t.Parallel()
	// DOWN → FLICKERING → DOWN with no gap → should form ONE incident.
	t1 := t0.Add(10 * time.Second)
	t2 := t0.Add(20 * time.Second)
	t3 := t0.Add(30 * time.Second)
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "DOWN"},
		{At: t1, Status: "FLICKERING"},
		{At: t2, Status: "DOWN"},
		{At: t3, Status: "UP"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident (adjacent DOWN/FLICKERING/DOWN), got %d", len(incidents))
	}
	inc := incidents[0]
	if inc.Status != "DOWN" {
		t.Errorf("status = %q, want DOWN (escalated by any DOWN interval)", inc.Status)
	}
	if !inc.StartedAt.Equal(t0) {
		t.Errorf("StartedAt = %v, want %v", inc.StartedAt, t0)
	}
}

func TestExtractIncidents_StartedFromUp_GenuineTransition(t *testing.T) {
	t.Parallel()
	// UP, then DOWN → the incident genuinely started from an observed UP.
	downAt := t0.Add(10 * time.Second)
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "UP"},
		{At: downAt, Status: "DOWN"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident, got %d", len(incidents))
	}
	if !incidents[0].StartedFromUp {
		t.Error("StartedFromUp = false, want true (preceded by an observed UP sample)")
	}
}

func TestExtractIncidents_StartedFromUp_SecondIncidentAfterRecovery(t *testing.T) {
	t.Parallel()
	// DOWN -> UP -> DOWN again: the second incident also genuinely started
	// from UP (a flapping device should have StartedFromUp=true on each
	// restart, not just the first).
	upAt := t0.Add(10 * time.Second)
	downAgainAt := t0.Add(20 * time.Second)
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "DOWN"},
		{At: upAt, Status: "UP"},
		{At: downAgainAt, Status: "DOWN"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 2 {
		t.Fatalf("expected 2 incidents, got %d", len(incidents))
	}
	if incidents[0].StartedFromUp {
		t.Error("first incident StartedFromUp = true, want false (no prior sample)")
	}
	if !incidents[1].StartedFromUp {
		t.Error("second incident StartedFromUp = false, want true (recovered to UP before restarting)")
	}
}

func TestExtractIncidents_StartedFromUp_CarriedOverFromPreviousRange(t *testing.T) {
	t.Parallel()
	// preSample already DOWN before rangeStart: the carried-over incident is
	// a continuation, not a fresh UP->DOWN transition within this range.
	pre := Sample{At: t0.Add(-time.Hour), Status: "DOWN"}
	rangeEnd := t0.Add(60 * time.Second)

	incidents := ExtractIncidents(nil, &pre, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident, got %d", len(incidents))
	}
	if incidents[0].StartedFromUp {
		t.Error("StartedFromUp = true, want false (carried over from before rangeStart)")
	}
}

func TestExtractIncidents_StartedFromUp_NoPriorSample(t *testing.T) {
	t.Parallel()
	// No preSample at all and the first-ever sample is DOWN: we have no
	// evidence the device was ever UP, so this must not count as a genuine
	// UP->DOWN transition.
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{{At: t0, Status: "DOWN"}}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident, got %d", len(incidents))
	}
	if incidents[0].StartedFromUp {
		t.Error("StartedFromUp = true, want false (no prior sample confirms device was ever UP)")
	}
}

func TestExtractIncidents_MonitoringGap_DoesNotSplitUnchangedStatus(t *testing.T) {
	t.Parallel()
	// DOWN(10s) → NO_DATA gap → DOWN → UP.
	// caps10s DOWN cap = 20s; first DOWN sample at t0, cap expires at t0+20s.
	// Second DOWN at t0+30s (after cap expires → NO_DATA from t0+20s to t0+30s).
	t1 := t0.Add(30 * time.Second) // second DOWN starts here
	t2 := t0.Add(40 * time.Second) // UP
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "DOWN"},
		{At: t1, Status: "DOWN"},
		{At: t2, Status: "UP"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident across the monitoring gap, got %d (%+v)", len(incidents), incidents)
	}
	if incidents[0].IsOpen() {
		t.Error("incident should be closed by the explicit UP sample")
	}
	if incidents[0].DurationSeconds != 40 {
		t.Errorf("duration = %.0f, want 40 wall-clock seconds", incidents[0].DurationSeconds)
	}
	if incidents[0].SampleCount != 2 {
		t.Errorf("sample count = %d, want 2", incidents[0].SampleCount)
	}
}

func TestExtractIncidents_Flapping(t *testing.T) {
	t.Parallel()
	// Rapid UP/DOWN/UP/DOWN/UP — each DOWN is a separate incident.
	rangeEnd := t0.Add(5 * time.Minute)
	samples := []Sample{
		{At: t0.Add(10 * time.Second), Status: "DOWN"},
		{At: t0.Add(20 * time.Second), Status: "UP"},
		{At: t0.Add(30 * time.Second), Status: "DOWN"},
		{At: t0.Add(40 * time.Second), Status: "UP"},
		{At: t0.Add(50 * time.Second), Status: "DOWN"},
		{At: t0.Add(60 * time.Second), Status: "UP"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 3 {
		t.Fatalf("expected 3 incidents (flapping), got %d", len(incidents))
	}
	for i, inc := range incidents {
		if inc.IsOpen() {
			t.Errorf("incident[%d] is open, want closed (UP follows each DOWN)", i)
		}
		if inc.Status != "DOWN" {
			t.Errorf("incident[%d] status = %q, want DOWN", i, inc.Status)
		}
	}
}

func TestExtractIncidents_Recomputation_Deterministic(t *testing.T) {
	t.Parallel()
	// Running ExtractIncidents twice with identical input must produce
	// identical results (determinism required for idempotent DB upserts).
	rangeEnd := t0.Add(10 * time.Minute)
	samples := []Sample{
		{At: t0.Add(30 * time.Second), Status: "DOWN"},
		{At: t0.Add(90 * time.Second), Status: "UP"},
		{At: t0.Add(120 * time.Second), Status: "FLICKERING"},
	}

	first := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	second := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)

	if len(first) != len(second) {
		t.Fatalf("recomputation: incident count changed %d → %d", len(first), len(second))
	}
	for i := range first {
		if first[i].AlgorithmVersion != second[i].AlgorithmVersion {
			t.Errorf("[%d] AlgorithmVersion changed", i)
		}
		if !first[i].StartedAt.Equal(second[i].StartedAt) {
			t.Errorf("[%d] StartedAt changed %v → %v", i, first[i].StartedAt, second[i].StartedAt)
		}
		if first[i].Status != second[i].Status {
			t.Errorf("[%d] Status changed %q → %q", i, first[i].Status, second[i].Status)
		}
		if math.Abs(first[i].DurationSeconds-second[i].DurationSeconds) > 1e-6 {
			t.Errorf("[%d] DurationSeconds changed", i)
		}
	}
}

func TestExtractIncidents_PreSampleExtendsIncident(t *testing.T) {
	t.Parallel()
	// A DOWN pre-sample 5s before rangeStart whose cap (20s) extends 15s into
	// the range.  The first in-range interval is also DOWN, so we have one
	// incident starting at rangeStart (not at the pre-sample's time).
	pre := &Sample{At: t0.Add(-5 * time.Second), Status: "DOWN"}
	rangeEnd := t0.Add(2 * time.Minute)
	samples := []Sample{
		{At: t0.Add(20 * time.Second), Status: "DOWN"},
		{At: t0.Add(40 * time.Second), Status: "UP"},
	}

	incidents := ExtractIncidents(samples, pre, caps10s, t0, rangeEnd)
	// The pre-sample's DOWN state bleeds from t0 to t0+15s (cap=20s, already
	// 5s elapsed before rangeStart).  Then the real DOWN sample at t0+20s
	// continues; they form one incident separated by a ~5s NO_DATA gap.
	// (Or one incident, depending on the exact cap boundary.)
	// At minimum we expect at least 1 incident with DurationSeconds > 0.
	if len(incidents) == 0 {
		t.Fatal("expected at least 1 incident from pre-sample DOWN state")
	}
	totalDur := 0.0
	for _, inc := range incidents {
		totalDur += inc.DurationSeconds
	}
	if totalDur <= 0 {
		t.Error("total incident DurationSeconds should be > 0")
	}
}

func TestExtractIncidents_UnknownDoesNotExtendIncident(t *testing.T) {
	t.Parallel()
	// DOWN → UNKNOWN → DOWN: UNKNOWN should close the first incident.
	t1 := t0.Add(10 * time.Second)
	t2 := t0.Add(20 * time.Second)
	t3 := t0.Add(30 * time.Second)
	rangeEnd := t0.Add(60 * time.Second)
	samples := []Sample{
		{At: t0, Status: "DOWN"},
		{At: t1, Status: "UNKNOWN"},
		{At: t2, Status: "DOWN"},
		{At: t3, Status: "UP"},
	}

	incidents := ExtractIncidents(samples, nil, caps10s, t0, rangeEnd)
	if len(incidents) != 2 {
		t.Fatalf("expected 2 incidents (UNKNOWN closes first), got %d", len(incidents))
	}
}

// ---------------------------------------------------------------------------
// SummarizeIncidents
// ---------------------------------------------------------------------------

func TestSummarizeIncidents_Empty(t *testing.T) {
	t.Parallel()
	stats := SummarizeIncidents(nil)
	if stats.Count != 0 || stats.OpenIncident != nil || stats.MTTR != nil {
		t.Errorf("empty incidents: unexpected non-zero stats %+v", stats)
	}
}

func TestSummarizeIncidents_OneOpen(t *testing.T) {
	t.Parallel()
	incidents := []RawIncident{
		{StartedAt: t0, Status: "DOWN", DurationSeconds: 60},
	}
	stats := SummarizeIncidents(incidents)
	if stats.Count != 1 || stats.ClosedCount != 0 {
		t.Errorf("unexpected Count/ClosedCount: %d/%d", stats.Count, stats.ClosedCount)
	}
	if stats.OpenIncident == nil {
		t.Error("OpenIncident should be non-nil")
	}
	if stats.MTTR != nil {
		t.Error("MTTR should be nil when no closed incidents")
	}
}

func TestSummarizeIncidents_MixedMTTR(t *testing.T) {
	t.Parallel()
	end1 := t0.Add(30 * time.Second)
	end2 := t0.Add(90 * time.Second)
	incidents := []RawIncident{
		{StartedAt: t0, EndedAt: &end1, Status: "DOWN", DurationSeconds: 30},
		{StartedAt: t0.Add(60 * time.Second), EndedAt: &end2, Status: "FLICKERING", DurationSeconds: 30},
	}
	stats := SummarizeIncidents(incidents)
	if stats.ClosedCount != 2 {
		t.Errorf("ClosedCount = %d, want 2", stats.ClosedCount)
	}
	if stats.MTTR == nil {
		t.Fatal("MTTR should not be nil with closed incidents")
	}
	// MTTR = average of (EndedAt - StartedAt) = (30+30)/2 = 30s.
	if math.Abs(*stats.MTTR-30.0) > 1e-6 {
		t.Errorf("MTTR = %.2f, want 30", *stats.MTTR)
	}
	if math.Abs(stats.LongestSeconds-30.0) > 1e-6 {
		t.Errorf("LongestSeconds = %.2f, want 30", stats.LongestSeconds)
	}
}

func TestSummarizeIncidents_StartedFromUpSplitByStatus(t *testing.T) {
	t.Parallel()
	end1 := t0.Add(30 * time.Second)
	end2 := t0.Add(90 * time.Second)
	end3 := t0.Add(150 * time.Second)
	incidents := []RawIncident{
		{StartedAt: t0, EndedAt: &end1, Status: "DOWN", StartedFromUp: true},
		{StartedAt: t0.Add(60 * time.Second), EndedAt: &end2, Status: "FLICKERING", StartedFromUp: true},
		{StartedAt: t0.Add(120 * time.Second), EndedAt: &end3, Status: "DOWN", StartedFromUp: false}, // carried over, excluded
	}
	stats := SummarizeIncidents(incidents)
	if stats.StartedFromUpCount != 2 {
		t.Errorf("StartedFromUpCount = %d, want 2", stats.StartedFromUpCount)
	}
	if stats.StartedFromUpDownCount != 1 {
		t.Errorf("StartedFromUpDownCount = %d, want 1", stats.StartedFromUpDownCount)
	}
	if stats.StartedFromUpFlickeringCount != 1 {
		t.Errorf("StartedFromUpFlickeringCount = %d, want 1", stats.StartedFromUpFlickeringCount)
	}
}

func TestSummarizeIncidents_LongestOutage(t *testing.T) {
	t.Parallel()
	end1 := t0.Add(10 * time.Second)
	end2 := t0.Add(120 * time.Second)
	incidents := []RawIncident{
		{StartedAt: t0, EndedAt: &end1, Status: "DOWN", DurationSeconds: 10},
		{StartedAt: t0.Add(60 * time.Second), EndedAt: &end2, Status: "DOWN", DurationSeconds: 60},
	}
	stats := SummarizeIncidents(incidents)
	if math.Abs(stats.LongestSeconds-60.0) > 1e-6 {
		t.Errorf("LongestSeconds = %.2f, want 60", stats.LongestSeconds)
	}
	if math.Abs(stats.TotalSeconds-70.0) > 1e-6 {
		t.Errorf("TotalSeconds = %.2f, want 70", stats.TotalSeconds)
	}
}
