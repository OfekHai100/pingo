package analytics

import "math"

// ScoreWeights holds the documented, normalised weights for the instability
// score.  The weights must sum to 1.0 so the total score stays in [0, 1].
//
// Weight rationale (production defaults):
//
//	Transition  0.30 — transition rate is the strongest instability signal
//	Down        0.35 — DOWN duration has the greatest user-visible impact
//	Flicker     0.15 — FLICKERING is less severe but still impactful
//	Degraded    0.10 — quality degradation is an early-warning signal
//	LowCoverage 0.10 — sparse monitoring inflates all other metrics
//
// Sum = 1.00
type ScoreWeights struct {
	Transition  float64
	Down        float64
	Flicker     float64
	Degraded    float64
	LowCoverage float64
}

// DefaultWeights returns the documented production instability weights.
func DefaultWeights() ScoreWeights {
	return ScoreWeights{
		Transition:  0.30,
		Down:        0.35,
		Flicker:     0.15,
		Degraded:    0.10,
		LowCoverage: 0.10,
	}
}

// InstabilityScore holds the per-component and total score.
// All fields are in [0, 1]; higher values indicate more instability.
type InstabilityScore struct {
	Total float64

	// Component scores (each in [0, 1]).
	TransitionScore float64 // normalised incident rate
	DownScore       float64 // DOWN fraction of total period
	FlickerScore    float64 // FLICKERING fraction of total period
	DegradedScore   float64 // (degraded+bad) quality fraction of observed time
	LowCovScore     float64 // low-coverage penalty
}

// clamp01 clamps v to [0, 1].
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ScoreInstability computes the instability score for a period from an
// Aggregate and the incident statistics derived from the same interval data.
//
// Component definitions:
//
//   - Transition: incidents_per_hour / maxTransitionsPerHour, capped at 1.
//   - Down:       downSeconds / periodSeconds.
//   - Flicker:    flickerSeconds / periodSeconds.
//   - Degraded:   (degradedSeconds+badSeconds) / observedSeconds (0 when no observed time).
//   - LowCoverage: linear penalty rising from 0 at coverage=0.5 to 1 at coverage=0.
//
// The total is the weighted sum, clamped to [0, 1].
func ScoreInstability(agg Aggregate, incidents IncidentStats, weights ScoreWeights) InstabilityScore {
	// maxTransitionsPerHour is the incident rate that saturates the transition
	// component.  Six incidents per hour ≈ one every 10 minutes.
	const maxTransitionsPerHour = 6.0

	periodSecs := agg.PeriodEnd.Sub(agg.PeriodStart).Seconds()
	if periodSecs <= 0 {
		return InstabilityScore{}
	}

	// Transition rate.
	periodHours := periodSecs / 3600.0
	transRate := float64(incidents.Count) / math.Max(periodHours, 1e-9)
	transScore := clamp01(transRate / maxTransitionsPerHour)

	// DOWN and FLICKERING fractions.
	downScore := clamp01(agg.DownSeconds / periodSecs)
	flickScore := clamp01(agg.FlickerSeconds / periodSecs)

	// Degraded/bad quality fraction.
	var degradedScore float64
	if agg.ObservedSeconds > 0 {
		degradedScore = clamp01((agg.DegradedSeconds + agg.BadSeconds) / agg.ObservedSeconds)
	}

	// Low-coverage penalty: 0 at coverage≥0.5, rising linearly to 1 at coverage=0.
	cr := agg.CoverageRatio()
	var lowCovScore float64
	if cr < 0.5 {
		lowCovScore = 1.0 - cr*2.0
	}

	total := weights.Transition*transScore +
		weights.Down*downScore +
		weights.Flicker*flickScore +
		weights.Degraded*degradedScore +
		weights.LowCoverage*lowCovScore

	return InstabilityScore{
		Total:           clamp01(total),
		TransitionScore: transScore,
		DownScore:       downScore,
		FlickerScore:    flickScore,
		DegradedScore:   degradedScore,
		LowCovScore:     lowCovScore,
	}
}
