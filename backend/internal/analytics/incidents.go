// Package analytics materializes incident records from persisted status
// samples. All callers must use these functions so incident definitions remain
// identical across Device Insights, Network Health, and reports.
//
// When incidents are persisted, recomputation must preserve fields written by
// technicians such as acknowledgement, notes, resolution, and confirmed cause.
package analytics

import (
	"strings"
	"time"
)

// IncidentAlgorithmVersion is incremented whenever detection changes in a way
// that can produce different results for the same input.
const IncidentAlgorithmVersion = 2

// RawIncident is one continuous DOWN or FLICKERING status period.
// Missing probe samples do not imply that the device recovered.
type RawIncident struct {
	AlgorithmVersion int
	StartedAt        time.Time
	EndedAt          *time.Time // nil means still open at rangeEnd
	Status           string     // DOWN if any DOWN sample occurred, otherwise FLICKERING
	DurationSeconds  float64    // wall-clock duration of the status period
	SampleCount      int        // in-range problem samples; pre-range sample excluded
	// StartedFromUp is true only when this incident began with an observed
	// UP→DOWN/FLICKERING transition (the last known status immediately
	// before StartedAt was UP). It is false when the incident was already
	// underway at rangeStart (carried over from the pre-range sample) or
	// when there's no prior sample at all to confirm the device was ever
	// UP — i.e. it excludes "device found already down" continuations from
	// counting as a fresh event.
	StartedFromUp bool
}

// IsOpen reports whether the incident had not recovered by rangeEnd.
func (r RawIncident) IsOpen() bool { return r.EndedAt == nil }

// IncidentStats summarises a set of incidents for a period.
type IncidentStats struct {
	Count       int
	ClosedCount int
	// StartedFromUpCount is the number of incidents that began with a
	// genuine UP→DOWN/FLICKERING transition — i.e. real "תקלה" events —
	// counted whether or not they've since recovered. Unlike Count, it
	// excludes outages that were already underway at rangeStart (or that
	// began with no prior sample to confirm the device was ever UP), so a
	// device that's continuously or permanently down doesn't get re-counted
	// once per day it stays down.
	StartedFromUpCount int
	// StartedFromUpDownCount and StartedFromUpFlickeringCount split
	// StartedFromUpCount by the incident's dominant status (RawIncident.Status).
	StartedFromUpDownCount       int
	StartedFromUpFlickeringCount int
	// LongestSeconds is the longest single incident duration.
	LongestSeconds float64
	// TotalSeconds is the sum of all incident durations.
	TotalSeconds float64
	// ClosedDurationSeconds is the sum of wall-clock durations for closed
	// incidents only. Zero when ClosedCount is zero.
	ClosedDurationSeconds float64
	// AvgDurationSeconds is nil when Count is zero.
	AvgDurationSeconds *float64
	// MTTR is the mean wall-clock duration of closed incidents.
	MTTR *float64
	// OpenIncident is non-nil when the period ends inside an active incident.
	OpenIncident *RawIncident
}

// ExtractIncidents materialises incidents from explicit status samples.
//
// A pre-range sample may be supplied so the state at rangeStart is known.
// Only an explicit non-problem sample closes an incident. Scheduler gaps and
// missing samples therefore cannot split one unchanged status period.
func ExtractIncidents(
	samples []Sample,
	preSample *Sample,
	_ SchedulerCaps,
	rangeStart, rangeEnd time.Time,
) []RawIncident {
	if !rangeEnd.After(rangeStart) {
		return nil
	}

	sorted := filterSort(samples, rangeStart, rangeEnd)
	result := make([]RawIncident, 0)

	var (
		inIncident    bool
		startedAt     time.Time
		status        string
		sampleCount   int
		startedFromUp bool
		lastStatus    string // normalized status of the last known sample; "" means unknown
	)

	closeIncident := func(endedAt time.Time) {
		if !inIncident {
			return
		}
		end := endedAt
		result = append(result, RawIncident{
			AlgorithmVersion: IncidentAlgorithmVersion,
			StartedAt:        startedAt,
			EndedAt:          &end,
			Status:           status,
			DurationSeconds:  endedAt.Sub(startedAt).Seconds(),
			SampleCount:      sampleCount,
			StartedFromUp:    startedFromUp,
		})
		inIncident = false
	}

	if preSample != nil {
		lastStatus = normalizeTransitionStatus(preSample.Status)
	}
	if preSample != nil && preSample.At.Before(rangeStart) {
		if isProblemStatus(normalizeIncidentStatus(preSample.Status)) {
			inIncident = true
			startedAt = rangeStart
			status = normalizeIncidentStatus(preSample.Status)
			startedFromUp = false // continuing an outage that predates this range, not a fresh transition
		}
	}

	for _, sample := range sorted {
		sampleStatus := normalizeIncidentStatus(sample.Status)
		if isProblemStatus(sampleStatus) {
			if !inIncident {
				inIncident = true
				startedAt = sample.At
				status = sampleStatus
				sampleCount = 0
				startedFromUp = lastStatus == "UP"
			}
			sampleCount++
			if sampleStatus == "DOWN" {
				status = "DOWN"
			}
			lastStatus = normalizeTransitionStatus(sample.Status)
			continue
		}
		closeIncident(sample.At)
		lastStatus = normalizeTransitionStatus(sample.Status)
	}

	if inIncident {
		result = append(result, RawIncident{
			AlgorithmVersion: IncidentAlgorithmVersion,
			StartedAt:        startedAt,
			Status:           status,
			DurationSeconds:  rangeEnd.Sub(startedAt).Seconds(),
			SampleCount:      sampleCount,
			StartedFromUp:    startedFromUp,
		})
	}

	return result
}

func normalizeIncidentStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "DOWN":
		return "DOWN"
	case "FLICKERING":
		return "FLICKERING"
	default:
		return "UNKNOWN"
	}
}

func isProblemStatus(status string) bool {
	return status == "DOWN" || status == "FLICKERING"
}

// normalizeTransitionStatus is like normalizeIncidentStatus but preserves UP
// as its own value (normalizeIncidentStatus collapses UP into "UNKNOWN"
// since it only ever needed to distinguish problem vs. non-problem status).
// Used to track the last known status for detecting a genuine UP→problem
// transition.
func normalizeTransitionStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "UP":
		return "UP"
	case "DOWN":
		return "DOWN"
	case "FLICKERING":
		return "FLICKERING"
	default:
		return "UNKNOWN"
	}
}

// SummarizeIncidents computes aggregate statistics for a slice of incidents.
func SummarizeIncidents(incidents []RawIncident) IncidentStats {
	stats := IncidentStats{Count: len(incidents)}
	var mttrSum float64

	for i := range incidents {
		inc := &incidents[i]
		stats.TotalSeconds += inc.DurationSeconds
		if inc.DurationSeconds > stats.LongestSeconds {
			stats.LongestSeconds = inc.DurationSeconds
		}
		if inc.StartedFromUp {
			stats.StartedFromUpCount++
			if inc.Status == "DOWN" {
				stats.StartedFromUpDownCount++
			} else {
				stats.StartedFromUpFlickeringCount++
			}
		}
		if inc.IsOpen() {
			stats.OpenIncident = inc
		} else {
			stats.ClosedCount++
			if inc.EndedAt != nil {
				d := inc.EndedAt.Sub(inc.StartedAt).Seconds()
				mttrSum += d
				stats.ClosedDurationSeconds += d
			}
		}
	}

	if stats.Count > 0 {
		avg := stats.TotalSeconds / float64(stats.Count)
		stats.AvgDurationSeconds = &avg
	}
	if stats.ClosedCount > 0 {
		mttr := mttrSum / float64(stats.ClosedCount)
		stats.MTTR = &mttr
	}
	return stats
}

// DurationBuckets counts closed incidents by wall-clock duration into fixed
// buckets: <1m, 1-5m, 5-15m, 15-60m, 1-2h, 2-3h, >=3h. Open incidents (still
// ongoing at rangeEnd) are excluded since their final duration isn't known yet.
type DurationBuckets struct {
	Under1m       int
	From1To5m     int
	From5To15m    int
	From15To60m   int
	From60To120m  int
	From120To180m int
	Over180m      int
}

// BucketClosedDurations classifies each closed incident's duration into a
// DurationBuckets bucket.
func BucketClosedDurations(incidents []RawIncident) DurationBuckets {
	var b DurationBuckets
	for _, inc := range incidents {
		if inc.IsOpen() {
			continue
		}
		switch d := inc.DurationSeconds; {
		case d < 60:
			b.Under1m++
		case d < 300:
			b.From1To5m++
		case d < 900:
			b.From5To15m++
		case d < 3600:
			b.From15To60m++
		case d < 7200:
			b.From60To120m++
		case d < 10800:
			b.From120To180m++
		default:
			b.Over180m++
		}
	}
	return b
}
