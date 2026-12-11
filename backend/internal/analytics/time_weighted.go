// Package analytics provides a pure time-weighted analytics engine for ping
// sample data. It has no dependencies on SQL, Gin, or Excel.
//
// Each probe cycle produces a Sample. The sample "owns" a time slice that
// begins at its timestamp and ends at the earlier of (a) the next sample's
// timestamp or (b) the deterministic maximum interval for the sample's status
// (derived from scheduler config without using the scheduler's random jitter).
// Any remaining gap before the next sample is classified as NO_DATA. Gaps
// before the first sample and after the last sample are also NO_DATA.
package analytics

import (
	"math"
	"sort"
	"time"
)

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

// Sample is one probe-cycle observation. Nil pointer fields mean unknown.
type Sample struct {
	At         time.Time
	Status     string      // UP, DOWN, FLICKERING, UNKNOWN
	Quality    string      // GOOD, DEGRADED, BAD, "" → treated as GOOD (§5)
	LatencyMs  *int        // nil or 0 excluded from latency stats (§11)
	LossPct    *float64    // nil → unknown
	JitterMs   *float64    // nil → unknown
	Thresholds *Thresholds // nil → unknown; breach metrics stay nil for all-unknown samples
}

// Thresholds are the effective degraded-level thresholds active when a sample
// was collected. Carrying them per-sample handles config changes over time.
type Thresholds struct {
	LossPct     float64 // degraded loss threshold (%)
	BadLossPct  float64 // bad loss threshold (%)
	JitterMs    float64 // degraded jitter threshold (ms)
	BadJitterMs float64 // bad jitter threshold (ms)
	SuccessPct  float64 // minimum success-rate threshold (%)
}

// SchedulerCaps holds the deterministic per-status duration upper bounds
// derived from PingConfig without calling the scheduler's random function.
//
// Derivation from sched.go:260-277:
//
//	UP/UNKNOWN:   base × 1.1  (base + worst-case ±10 % jitter)
//	FLICKERING:   base × 1.1
//	DOWN:         IntervalDownMaxSeconds (hard upper bound of [min,max])
type SchedulerCaps struct {
	MaxUpSeconds         float64
	MaxFlickeringSeconds float64
	MaxDownSeconds       float64
}

// CapsFromConfig builds SchedulerCaps from raw config interval fields.
// Zero or negative values fall back to up_seconds (or 30 s as last resort).
func CapsFromConfig(intervalUpSeconds, intervalFlickeringSeconds, intervalDownMaxSeconds int) SchedulerCaps {
	up := float64(intervalUpSeconds)
	if up <= 0 {
		up = 30
	}
	flick := float64(intervalFlickeringSeconds)
	if flick <= 0 {
		flick = up
	}
	down := float64(intervalDownMaxSeconds)
	if down <= 0 {
		down = up * 1.1
	}
	return SchedulerCaps{
		MaxUpSeconds:         up * 1.1,
		MaxFlickeringSeconds: flick * 1.1,
		MaxDownSeconds:       down,
	}
}

func (c SchedulerCaps) capDuration(status string) time.Duration {
	var secs float64
	switch status {
	case "FLICKERING":
		secs = c.MaxFlickeringSeconds
	case "DOWN":
		secs = c.MaxDownSeconds
	default: // UP, UNKNOWN
		secs = c.MaxUpSeconds
	}
	if secs <= 0 {
		secs = 30
	}
	return time.Duration(float64(time.Second) * secs)
}

// Aggregate is the time-weighted result for a period.
// Nil pointer fields mean the underlying metric was unavailable for the entire period.
type Aggregate struct {
	PeriodStart time.Time
	PeriodEnd   time.Time

	// Time accounting. ObservedSeconds + NoDataSeconds == period length.
	ObservedSeconds float64
	NoDataSeconds   float64

	// Status durations (sum == ObservedSeconds, §5 invariant).
	UpSeconds      float64
	DownSeconds    float64
	FlickerSeconds float64
	UnknownSeconds float64

	// Quality durations (sum == ObservedSeconds; empty quality treated as GOOD).
	GoodSeconds     float64
	DegradedSeconds float64
	BadSeconds      float64

	// Sample count and temporal extent.
	SampleCount int
	FirstSample *time.Time
	LastSample  *time.Time

	// Latency stats (only from samples with LatencyMs > 0, §11).
	AvgLatencyMs *float64
	P50LatencyMs *int
	P95LatencyMs *int
	MaxLatencyMs *int

	// Loss stats.
	AvgLossPct *float64
	MaxLossPct *float64

	// Jitter stats.
	AvgJitterMs *float64
	MaxJitterMs *float64

	// Threshold breach metrics.
	// Both nil when ALL samples had nil Thresholds (unknown historical thresholds
	// must not produce invented defaults per §13).
	BreachCount    *int
	BreachDuration *float64 // seconds
}

// CoverageRatio returns ObservedSeconds / period_length, or 0 for empty periods.
func (a Aggregate) CoverageRatio() float64 {
	total := a.PeriodEnd.Sub(a.PeriodStart).Seconds()
	if total <= 0 {
		return 0
	}
	return a.ObservedSeconds / total
}

// Availability returns up_seconds / observed_seconds, or -1 (NO_DATA) when
// observed_seconds == 0 (§3).
func (a Aggregate) Availability() float64 {
	if a.ObservedSeconds <= 0 {
		return -1
	}
	return a.UpSeconds / a.ObservedSeconds
}

// ---------------------------------------------------------------------------
// Public entry points
// ---------------------------------------------------------------------------

// Analyze computes a single time-weighted Aggregate over [rangeStart, rangeEnd).
func Analyze(samples []Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time) Aggregate {
	if !rangeEnd.After(rangeStart) {
		return Aggregate{PeriodStart: rangeStart, PeriodEnd: rangeEnd}
	}
	ivs := buildIntervals(filterSort(samples, rangeStart, rangeEnd), caps, rangeStart, rangeEnd)
	return doAggregate(ivs, rangeStart, rangeEnd)
}

// AnalyzeByDay returns one Aggregate per calendar day within [rangeStart, rangeEnd)
// using loc for midnight boundaries. DST transitions are handled via AddDate.
func AnalyzeByDay(samples []Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time, loc *time.Location) []Aggregate {
	if loc == nil {
		loc = time.UTC
	}
	return analyzeByBuckets(samples, caps, dayBoundaries(rangeStart, rangeEnd, loc))
}

// AnalyzeByHour returns one Aggregate per clock hour within [rangeStart, rangeEnd)
// using loc. A DST transition hour may be 0 or 2 hours wide in wall-clock terms.
func AnalyzeByHour(samples []Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time, loc *time.Location) []Aggregate {
	if loc == nil {
		loc = time.UTC
	}
	return analyzeByBuckets(samples, caps, hourBoundaries(rangeStart, rangeEnd, loc))
}

// ---------------------------------------------------------------------------
// Internal interval type
// ---------------------------------------------------------------------------

// interval is the unexported building block that carries one continuous slice
// of time together with the metrics of its source sample.
type interval struct {
	start, end time.Time
	isNoData   bool

	// sampleAt is the original sample.At. Zero for no-data gaps and for
	// sub-intervals produced by splitting that do not contain sampleAt.
	// aggregation uses this to count a sample exactly once per bucket.
	sampleAt   time.Time
	status     string
	quality    string
	latencyMs  *int
	lossPct    *float64
	jitterMs   *float64
	thresholds *Thresholds
}

func (i interval) durSecs() float64 { return i.end.Sub(i.start).Seconds() }

// ---------------------------------------------------------------------------
// Interval builder
// ---------------------------------------------------------------------------

func buildIntervals(sorted []Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time) []interval {
	var out []interval
	cursor := rangeStart

	for i, s := range sorted {
		// NO_DATA gap before this sample
		if s.At.After(cursor) {
			out = append(out, interval{start: cursor, end: s.At, isNoData: true})
		}

		// Candidate end: next sample timestamp or range end
		candidateEnd := rangeEnd
		if i+1 < len(sorted) && sorted[i+1].At.Before(rangeEnd) {
			candidateEnd = sorted[i+1].At
		}

		// Observed end: capped by scheduler maximum for this status
		observedEnd := minTime(s.At.Add(caps.capDuration(s.Status)), candidateEnd)

		if observedEnd.After(s.At) {
			out = append(out, interval{
				start:      s.At,
				end:        observedEnd,
				sampleAt:   s.At,
				status:     s.Status,
				quality:    s.Quality,
				latencyMs:  s.LatencyMs,
				lossPct:    s.LossPct,
				jitterMs:   s.JitterMs,
				thresholds: s.Thresholds,
			})
		}

		// NO_DATA between cap-end and next sample
		if observedEnd.Before(candidateEnd) {
			out = append(out, interval{start: observedEnd, end: candidateEnd, isNoData: true})
		}

		cursor = candidateEnd
	}

	// Trailing NO_DATA after all samples
	if cursor.Before(rangeEnd) {
		out = append(out, interval{start: cursor, end: rangeEnd, isNoData: true})
	}
	return out
}

// filterSort filters samples to [rangeStart, rangeEnd), sorts ascending, and
// removes same-second duplicates (keeping the earliest-inserted occurrence).
func filterSort(samples []Sample, rangeStart, rangeEnd time.Time) []Sample {
	var f []Sample
	for _, s := range samples {
		if !s.At.Before(rangeStart) && s.At.Before(rangeEnd) {
			f = append(f, s)
		}
	}
	sort.Slice(f, func(i, j int) bool { return f[i].At.Before(f[j].At) })
	if len(f) <= 1 {
		return f
	}
	out := f[:1]
	for _, s := range f[1:] {
		if !s.At.Equal(out[len(out)-1].At) {
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Aggregation
// ---------------------------------------------------------------------------

func doAggregate(ivs []interval, rangeStart, rangeEnd time.Time) Aggregate {
	agg := Aggregate{PeriodStart: rangeStart, PeriodEnd: rangeEnd}

	var latencies []int
	var losses, jitters []float64
	var breachCount int
	var breachSecs float64
	anyThresholdKnown := false

	for _, iv := range ivs {
		d := iv.durSecs()
		if d <= 0 {
			continue
		}

		if iv.isNoData {
			agg.NoDataSeconds += d
			continue
		}

		agg.ObservedSeconds += d

		// Count the sample only when its original timestamp belongs here
		// (sampleAt is zero for split-off sub-intervals in bucketed mode).
		if !iv.sampleAt.IsZero() {
			agg.SampleCount++
			t := iv.sampleAt
			if agg.FirstSample == nil || t.Before(*agg.FirstSample) {
				tc := t
				agg.FirstSample = &tc
			}
			if agg.LastSample == nil || t.After(*agg.LastSample) {
				tc := t
				agg.LastSample = &tc
			}
		}

		switch iv.status {
		case "UP":
			agg.UpSeconds += d
		case "DOWN":
			agg.DownSeconds += d
		case "FLICKERING":
			agg.FlickerSeconds += d
		default:
			agg.UnknownSeconds += d
		}

		q := iv.quality
		if q == "" {
			q = "GOOD"
		}
		switch q {
		case "DEGRADED":
			agg.DegradedSeconds += d
		case "BAD":
			agg.BadSeconds += d
		default:
			agg.GoodSeconds += d
		}

		if iv.latencyMs != nil && *iv.latencyMs > 0 {
			latencies = append(latencies, *iv.latencyMs)
		}
		if iv.lossPct != nil {
			losses = append(losses, *iv.lossPct)
		}
		if iv.jitterMs != nil {
			jitters = append(jitters, *iv.jitterMs)
		}
		if iv.thresholds != nil {
			anyThresholdKnown = true
			if isBreach(iv) {
				breachCount++
				breachSecs += d
			}
		}
	}

	if len(latencies) > 0 {
		sort.Ints(latencies)
		sum := 0
		for _, v := range latencies {
			sum += v
		}
		avg := float64(sum) / float64(len(latencies))
		agg.AvgLatencyMs = &avg
		p50 := percentileIdx(latencies, 0.50)
		p95 := percentileIdx(latencies, 0.95)
		maxL := latencies[len(latencies)-1]
		agg.P50LatencyMs = &p50
		agg.P95LatencyMs = &p95
		agg.MaxLatencyMs = &maxL
	}
	if len(losses) > 0 {
		avg, maxV := meanAndMax(losses)
		agg.AvgLossPct = &avg
		agg.MaxLossPct = &maxV
	}
	if len(jitters) > 0 {
		avg, maxV := meanAndMax(jitters)
		agg.AvgJitterMs = &avg
		agg.MaxJitterMs = &maxV
	}
	if anyThresholdKnown {
		agg.BreachCount = &breachCount
		agg.BreachDuration = &breachSecs
	}
	return agg
}

// isBreach returns true when an interval's metrics exceed its degraded-level
// thresholds (loss ≥ LossPct OR jitter ≥ JitterMs).
func isBreach(iv interval) bool {
	if iv.thresholds == nil {
		return false
	}
	if iv.lossPct != nil && *iv.lossPct >= iv.thresholds.LossPct {
		return true
	}
	if iv.jitterMs != nil && *iv.jitterMs >= iv.thresholds.JitterMs {
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Bucketed analysis
// ---------------------------------------------------------------------------

func analyzeByBuckets(samples []Sample, caps SchedulerCaps, boundaries []time.Time) []Aggregate {
	if len(boundaries) < 2 {
		return nil
	}
	rangeStart := boundaries[0]
	rangeEnd := boundaries[len(boundaries)-1]
	sorted := filterSort(samples, rangeStart, rangeEnd)
	allIvs := buildIntervals(sorted, caps, rangeStart, rangeEnd)

	result := make([]Aggregate, 0, len(boundaries)-1)
	for b := 0; b+1 < len(boundaries); b++ {
		clipped := clipToWindow(allIvs, boundaries[b], boundaries[b+1])
		result = append(result, doAggregate(clipped, boundaries[b], boundaries[b+1]))
	}
	return result
}

// clipToWindow returns the parts of ivs that overlap [wStart, wEnd), trimmed
// to that window. For non-no-data intervals whose sampleAt falls outside
// [wStart, wEnd), sampleAt is zeroed so they contribute time but not sample count.
func clipToWindow(ivs []interval, wStart, wEnd time.Time) []interval {
	var out []interval
	for _, iv := range ivs {
		if !iv.end.After(wStart) || !iv.start.Before(wEnd) {
			continue
		}
		ci := iv
		if ci.start.Before(wStart) {
			ci.start = wStart
		}
		if ci.end.After(wEnd) {
			ci.end = wEnd
		}
		// Zero sampleAt when the original sample timestamp is outside this window
		if !ci.isNoData && !ci.sampleAt.IsZero() {
			if ci.sampleAt.Before(wStart) || !ci.sampleAt.Before(wEnd) {
				ci.sampleAt = time.Time{}
			}
		}
		out = append(out, ci)
	}
	return out
}

// ---------------------------------------------------------------------------
// Boundary helpers
// ---------------------------------------------------------------------------

// dayBoundaries returns a slice of time.Time such that consecutive pairs
// define calendar-day buckets covering [start, end). Uses AddDate for DST safety.
func dayBoundaries(start, end time.Time, loc *time.Location) []time.Time {
	if !end.After(start) {
		return nil
	}
	// Find the midnight on or before start in loc
	sl := start.In(loc)
	midnight := time.Date(sl.Year(), sl.Month(), sl.Day(), 0, 0, 0, 0, loc)

	var out []time.Time
	out = append(out, start)

	for {
		next := midnight.AddDate(0, 0, 1)
		if !next.After(start) {
			midnight = next
			continue
		}
		if !next.Before(end) {
			break
		}
		out = append(out, next)
		midnight = next
	}
	out = append(out, end)
	return out
}

// hourBoundaries returns a slice of time.Time such that consecutive pairs
// define clock-hour buckets covering [start, end).
func hourBoundaries(start, end time.Time, loc *time.Location) []time.Time {
	if !end.After(start) {
		return nil
	}
	sl := start.In(loc)
	topOfHour := time.Date(sl.Year(), sl.Month(), sl.Day(), sl.Hour(), 0, 0, 0, loc)

	var out []time.Time
	out = append(out, start)

	for {
		next := topOfHour.Add(time.Hour)
		if !next.After(start) {
			topOfHour = next
			continue
		}
		if !next.Before(end) {
			break
		}
		out = append(out, next)
		topOfHour = next
	}
	out = append(out, end)
	return out
}

// ---------------------------------------------------------------------------
// Math helpers
// ---------------------------------------------------------------------------

// percentileIdx returns the value at rank frac (0–1) in a sorted integer slice
// using nearest-rank (ceiling) interpolation.
func percentileIdx(sorted []int, frac float64) int {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	idx := int(math.Ceil(frac*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return sorted[idx]
}

func meanAndMax(vals []float64) (mean, max float64) {
	if len(vals) == 0 {
		return 0, 0
	}
	sum := 0.0
	max = vals[0]
	for _, v := range vals {
		sum += v
		if v > max {
			max = v
		}
	}
	return sum / float64(len(vals)), max
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// Pre-sample variants — correct first-interval clipping
// ---------------------------------------------------------------------------

// AnalyzeWithPreSample is like Analyze but accepts an optional sample whose At
// is before rangeStart. The pre-sample correctly clips the first observed
// interval and is never counted in SampleCount.
func AnalyzeWithPreSample(samples []Sample, preSample *Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time) Aggregate {
	if !rangeEnd.After(rangeStart) {
		return Aggregate{PeriodStart: rangeStart, PeriodEnd: rangeEnd}
	}
	all, effectiveStart := withPreSample(samples, preSample, rangeStart)
	sorted := filterSort(all, effectiveStart, rangeEnd)
	ivs := buildIntervals(sorted, caps, effectiveStart, rangeEnd)
	clipped := clipToWindow(ivs, rangeStart, rangeEnd)
	return doAggregate(clipped, rangeStart, rangeEnd)
}

// AnalyzeByHourWithPreSample is like AnalyzeByHour but accepts an optional
// pre-range sample for correct first-bucket clipping.
func AnalyzeByHourWithPreSample(samples []Sample, preSample *Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time, loc *time.Location) []Aggregate {
	if loc == nil {
		loc = time.UTC
	}
	boundaries := hourBoundaries(rangeStart, rangeEnd, loc)
	if len(boundaries) < 2 {
		return nil
	}
	all, effectiveStart := withPreSample(samples, preSample, rangeStart)
	sorted := filterSort(all, effectiveStart, rangeEnd)
	allIvs := buildIntervals(sorted, caps, effectiveStart, rangeEnd)
	result := make([]Aggregate, 0, len(boundaries)-1)
	for b := 0; b+1 < len(boundaries); b++ {
		clipped := clipToWindow(allIvs, boundaries[b], boundaries[b+1])
		result = append(result, doAggregate(clipped, boundaries[b], boundaries[b+1]))
	}
	return result
}

// withPreSample prepends preSample to samples when its At precedes rangeStart,
// and returns the extended effective start for interval building.
func withPreSample(samples []Sample, pre *Sample, rangeStart time.Time) ([]Sample, time.Time) {
	if pre == nil || !pre.At.Before(rangeStart) {
		return samples, rangeStart
	}
	all := make([]Sample, 0, len(samples)+1)
	all = append(all, *pre)
	all = append(all, samples...)
	return all, pre.At
}

// AnalyzeByDayWithPreSample is like AnalyzeByDay but accepts an optional
// pre-range sample for correct first-bucket clipping.
func AnalyzeByDayWithPreSample(samples []Sample, preSample *Sample, caps SchedulerCaps, rangeStart, rangeEnd time.Time, loc *time.Location) []Aggregate {
	if loc == nil {
		loc = time.UTC
	}
	boundaries := dayBoundaries(rangeStart, rangeEnd, loc)
	if len(boundaries) < 2 {
		return nil
	}
	all, effectiveStart := withPreSample(samples, preSample, rangeStart)
	sorted := filterSort(all, effectiveStart, rangeEnd)
	allIvs := buildIntervals(sorted, caps, effectiveStart, rangeEnd)
	result := make([]Aggregate, 0, len(boundaries)-1)
	for b := 0; b+1 < len(boundaries); b++ {
		clipped := clipToWindow(allIvs, boundaries[b], boundaries[b+1])
		result = append(result, doAggregate(clipped, boundaries[b], boundaries[b+1]))
	}
	return result
}
