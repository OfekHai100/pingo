package analytics

// SelectResolution returns "raw", "hourly", or "daily" based on range duration
// and the maximum point budget. The result guarantees that the point count for
// the chosen resolution never exceeds pointBudget:
//
//   - raw:    durationSeconds / 60  ≤ pointBudget  (one point per ~minute)
//   - hourly: durationSeconds / 3600 ≤ pointBudget (one point per hour)
//   - daily:  otherwise              (one point per day)
func SelectResolution(durationSeconds float64, pointBudget int) string {
	budget := float64(pointBudget)
	switch {
	case durationSeconds/60 <= budget:
		return "raw"
	case durationSeconds/3600 <= budget:
		return "hourly"
	default:
		return "daily"
	}
}

// DominantStatus returns the status with the most observed seconds in an
// Aggregate. When all status durations are zero, "UNKNOWN" is returned.
func DominantStatus(agg Aggregate) string {
	best := agg.UnknownSeconds
	status := "UNKNOWN"
	if agg.UpSeconds > best {
		best = agg.UpSeconds
		status = "UP"
	}
	if agg.DownSeconds > best {
		best = agg.DownSeconds
		status = "DOWN"
	}
	if agg.FlickerSeconds > best {
		status = "FLICKERING"
	}
	return status
}

// DominantQuality returns the dominant quality classification for an Aggregate.
// BAD when >50 % of observed seconds are BAD; DEGRADED when >50 % are
// BAD+DEGRADED combined; GOOD otherwise.
func DominantQuality(agg Aggregate) string {
	if agg.ObservedSeconds <= 0 {
		return "GOOD"
	}
	if agg.BadSeconds/agg.ObservedSeconds > 0.5 {
		return "BAD"
	}
	if (agg.DegradedSeconds+agg.BadSeconds)/agg.ObservedSeconds > 0.5 {
		return "DEGRADED"
	}
	return "GOOD"
}
