package analytics

import (
	"math"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// DefaultWeights
// ---------------------------------------------------------------------------

func TestDefaultWeights_SumToOne(t *testing.T) {
	t.Parallel()
	w := DefaultWeights()
	sum := w.Transition + w.Down + w.Flicker + w.Degraded + w.LowCoverage
	if math.Abs(sum-1.0) > 1e-9 {
		t.Errorf("DefaultWeights sum = %.9f, want 1.0", sum)
	}
}

// ---------------------------------------------------------------------------
// ScoreInstability components
// ---------------------------------------------------------------------------

func TestScoreInstability_ZeroIncidents_AllUp(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(24 * time.Hour)
	// Perfect day: all observed UP, full coverage, zero incidents.
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 86400,
		NoDataSeconds:   0,
		UpSeconds:       86400,
	}
	score := ScoreInstability(agg, IncidentStats{}, DefaultWeights())

	if score.Total != 0 {
		t.Errorf("Total = %.4f, want 0 for perfect day", score.Total)
	}
	if score.DownScore != 0 || score.FlickerScore != 0 || score.TransitionScore != 0 {
		t.Errorf("component scores should all be 0 for perfect day: %+v", score)
	}
}

func TestScoreInstability_AllDown(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(24 * time.Hour)
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 86400,
		DownSeconds:     86400,
	}
	incidents := IncidentStats{Count: 1, ClosedCount: 0}
	score := ScoreInstability(agg, incidents, DefaultWeights())

	if score.DownScore != 1.0 {
		t.Errorf("DownScore = %.4f, want 1.0 for full-day DOWN", score.DownScore)
	}
	if score.Total <= 0 {
		t.Error("Total should be > 0 for full-day DOWN")
	}
}

func TestScoreInstability_LowCoverage(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(24 * time.Hour)
	// Only 10% of the day observed (very low coverage).
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 8640,  // 10%
		NoDataSeconds:   77760, // 90%
		UpSeconds:       8640,
	}
	score := ScoreInstability(agg, IncidentStats{}, DefaultWeights())

	if score.LowCovScore <= 0 {
		t.Error("LowCovScore should be > 0 when coverage < 50%")
	}
	// At coverage=0.10: penalty = 1 - 0.10*2 = 0.80.
	wantLow := 0.80
	if math.Abs(score.LowCovScore-wantLow) > 1e-9 {
		t.Errorf("LowCovScore = %.4f, want %.4f", score.LowCovScore, wantLow)
	}
}

func TestScoreInstability_FullCoverageNoLowCovPenalty(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 3600,
		UpSeconds:       3600,
	}
	score := ScoreInstability(agg, IncidentStats{}, DefaultWeights())
	if score.LowCovScore != 0 {
		t.Errorf("LowCovScore = %.4f, want 0 for full coverage", score.LowCovScore)
	}
}

func TestScoreInstability_HighTransitionRate(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 3600,
		UpSeconds:       3000,
		DownSeconds:     600,
	}
	// 12 incidents in 1 hour → saturates the transition cap of 6/h.
	incidents := IncidentStats{Count: 12}
	score := ScoreInstability(agg, incidents, DefaultWeights())
	if score.TransitionScore != 1.0 {
		t.Errorf("TransitionScore = %.4f, want 1.0 at 2× rate cap", score.TransitionScore)
	}
}

func TestScoreInstability_CustomWeightsAffectTotal(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 3600,
		DownSeconds:     1800, // 50% down
	}
	incidents := IncidentStats{Count: 1}

	// Weight that heavily penalises DOWN.
	heavyDown := ScoreWeights{Down: 0.90, Transition: 0.05, Flicker: 0.03, Degraded: 0.01, LowCoverage: 0.01}
	highScore := ScoreInstability(agg, incidents, heavyDown)

	// Weight that ignores DOWN.
	noDown := ScoreWeights{Down: 0.0, Transition: 0.40, Flicker: 0.30, Degraded: 0.20, LowCoverage: 0.10}
	lowScore := ScoreInstability(agg, incidents, noDown)

	if highScore.Total <= lowScore.Total {
		t.Errorf("heavy-DOWN weight should produce higher total: heavy=%.4f, no-down=%.4f",
			highScore.Total, lowScore.Total)
	}
}

func TestScoreInstability_DegradedQuality(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	agg := Aggregate{
		PeriodStart:     base,
		PeriodEnd:       end,
		ObservedSeconds: 3600,
		UpSeconds:       3600,
		DegradedSeconds: 1800,
		BadSeconds:      900,
	}
	score := ScoreInstability(agg, IncidentStats{}, DefaultWeights())
	// Degraded fraction = (1800+900)/3600 = 0.75
	wantDeg := 0.75
	if math.Abs(score.DegradedScore-wantDeg) > 1e-9 {
		t.Errorf("DegradedScore = %.4f, want %.4f", score.DegradedScore, wantDeg)
	}
}

func TestScoreInstability_ZeroPeriod(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	agg := Aggregate{PeriodStart: ts, PeriodEnd: ts}
	score := ScoreInstability(agg, IncidentStats{}, DefaultWeights())
	if score.Total != 0 {
		t.Errorf("zero-duration period: Total = %.4f, want 0", score.Total)
	}
}
