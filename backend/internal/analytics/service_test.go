package analytics

import "testing"

// ---------------------------------------------------------------------------
// SelectResolution
// ---------------------------------------------------------------------------

func TestSelectResolution_Raw(t *testing.T) {
	t.Parallel()
	// 1 hour range → 60 points at per-minute granularity ≤ 500 → raw
	if got := SelectResolution(3600, 500); got != "raw" {
		t.Fatalf("SelectResolution(3600, 500) = %q, want raw", got)
	}
}

func TestSelectResolution_RawAtBoundary(t *testing.T) {
	t.Parallel()
	// exactly 500 minutes = 30000s → 500 raw points ≤ 500 → raw
	if got := SelectResolution(500*60, 500); got != "raw" {
		t.Fatalf("SelectResolution(30000, 500) = %q, want raw", got)
	}
}

func TestSelectResolution_Hourly(t *testing.T) {
	t.Parallel()
	// 24 hours = 86400s → 86400/60=1440 points raw (>500), but 24 hourly ≤ 500 → hourly
	if got := SelectResolution(86400, 500); got != "hourly" {
		t.Fatalf("SelectResolution(86400, 500) = %q, want hourly", got)
	}
}

func TestSelectResolution_HourlyAtBoundary(t *testing.T) {
	t.Parallel()
	// exactly 500 hours = 1800000s → 500 hourly points ≤ 500 → hourly
	if got := SelectResolution(500*3600, 500); got != "hourly" {
		t.Fatalf("SelectResolution(1800000, 500) = %q, want hourly", got)
	}
}

func TestSelectResolution_Daily(t *testing.T) {
	t.Parallel()
	// 60 days = 5184000s → 86400 raw, 1440 hourly (both >500) → daily
	if got := SelectResolution(60*86400, 500); got != "daily" {
		t.Fatalf("SelectResolution(5184000, 500) = %q, want daily", got)
	}
}

func TestSelectResolution_SmallBudget(t *testing.T) {
	t.Parallel()
	// 2h range but budget=1 → 2h/60=120 raw (>1), 2h/3600=2 hourly (>1) → daily
	if got := SelectResolution(7200, 1); got != "daily" {
		t.Fatalf("SelectResolution(7200, 1) = %q, want daily", got)
	}
}

// ---------------------------------------------------------------------------
// DominantStatus
// ---------------------------------------------------------------------------

func TestDominantStatus_AllUP(t *testing.T) {
	t.Parallel()
	agg := Aggregate{UpSeconds: 3600}
	if got := DominantStatus(agg); got != "UP" {
		t.Fatalf("DominantStatus = %q, want UP", got)
	}
}

func TestDominantStatus_AllDOWN(t *testing.T) {
	t.Parallel()
	agg := Aggregate{DownSeconds: 3600}
	if got := DominantStatus(agg); got != "DOWN" {
		t.Fatalf("DominantStatus = %q, want DOWN", got)
	}
}

func TestDominantStatus_AllFLICKERING(t *testing.T) {
	t.Parallel()
	agg := Aggregate{FlickerSeconds: 3600}
	if got := DominantStatus(agg); got != "FLICKERING" {
		t.Fatalf("DominantStatus = %q, want FLICKERING", got)
	}
}

func TestDominantStatus_UPDominatesFlicker(t *testing.T) {
	t.Parallel()
	agg := Aggregate{UpSeconds: 2000, FlickerSeconds: 1000, DownSeconds: 500}
	if got := DominantStatus(agg); got != "UP" {
		t.Fatalf("DominantStatus = %q, want UP", got)
	}
}

func TestDominantStatus_Empty(t *testing.T) {
	t.Parallel()
	if got := DominantStatus(Aggregate{}); got != "UNKNOWN" {
		t.Fatalf("DominantStatus(empty) = %q, want UNKNOWN", got)
	}
}

// ---------------------------------------------------------------------------
// DominantQuality
// ---------------------------------------------------------------------------

func TestDominantQuality_AllGood(t *testing.T) {
	t.Parallel()
	agg := Aggregate{ObservedSeconds: 3600, GoodSeconds: 3600}
	if got := DominantQuality(agg); got != "GOOD" {
		t.Fatalf("DominantQuality = %q, want GOOD", got)
	}
}

func TestDominantQuality_MostlyBad(t *testing.T) {
	t.Parallel()
	agg := Aggregate{ObservedSeconds: 1000, BadSeconds: 600, GoodSeconds: 400}
	if got := DominantQuality(agg); got != "BAD" {
		t.Fatalf("DominantQuality = %q, want BAD", got)
	}
}

func TestDominantQuality_MostlyDegraded(t *testing.T) {
	t.Parallel()
	// bad=300, degraded=300 → combined 600/1000=60% → DEGRADED
	agg := Aggregate{ObservedSeconds: 1000, BadSeconds: 300, DegradedSeconds: 300, GoodSeconds: 400}
	if got := DominantQuality(agg); got != "DEGRADED" {
		t.Fatalf("DominantQuality = %q, want DEGRADED", got)
	}
}

func TestDominantQuality_EmptyObserved(t *testing.T) {
	t.Parallel()
	agg := Aggregate{ObservedSeconds: 0}
	if got := DominantQuality(agg); got != "GOOD" {
		t.Fatalf("DominantQuality(empty) = %q, want GOOD", got)
	}
}
