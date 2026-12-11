package domain

import "time"

// HourlyRollup is one row of target_hourly_rollup: a versioned sub-day
// analytics aggregate computed by the analytics engine for a single hour.
// Pointer fields are nil when the underlying metric was unavailable for the
// entire hour (e.g. no valid latency samples → all latency fields nil).
type HourlyRollup struct {
	TargetID           int64
	Hour               time.Time
	AggregationVersion int

	// Time accounting (seconds); nil means not yet computed.
	StatusUpSeconds         *float64
	StatusFlickeringSeconds *float64
	StatusDownSeconds       *float64
	StatusUnknownSeconds    *float64
	QualityGoodSeconds      *float64
	QualityDegradedSeconds  *float64
	QualityBadSeconds       *float64
	ObservedSeconds         *float64
	NoDataSeconds           *float64
	CoverageRatio           *float64

	// Sample boundaries.
	SampleCount   *int
	FirstSampleAt *time.Time
	LastSampleAt  *time.Time

	// Latency percentiles / maxima (ms); nil when no valid latency samples (§11).
	AvgLatencyMs *float64
	P50LatencyMs *int
	P95LatencyMs *int
	MaxLatencyMs *int

	// Loss stats; nil when all samples had unknown loss.
	AvgLossPct *float64
	MaxLossPct *float64

	// Jitter stats; nil when all samples had unknown jitter.
	AvgJitterMs *float64
	MaxJitterMs *float64

	// Threshold-breach counts / seconds; nil when all samples had unknown thresholds (§13).
	BreachCount   *int
	BreachSeconds *float64
}

// DailyRollupV2 carries the versioned analytics columns added to
// target_daily_rollup by migration 018.  The legacy DailyRollup (uptime_pct,
// avg_latency_ms, flicker_minutes, down_minutes, up_minutes) is preserved
// alongside this struct until Prompt 21.  Pointer fields are nil when the
// versioned analytics have not yet been computed for this day.
type DailyRollupV2 struct {
	TargetID           int64
	Day                time.Time
	AggregationVersion *int

	// Time accounting (seconds).
	StatusUpSeconds         *float64
	StatusFlickeringSeconds *float64
	StatusDownSeconds       *float64
	StatusUnknownSeconds    *float64
	QualityGoodSeconds      *float64
	QualityDegradedSeconds  *float64
	QualityBadSeconds       *float64
	ObservedSeconds         *float64
	NoDataSeconds           *float64
	CoverageRatio           *float64

	// Sample boundaries.
	SampleCount   *int
	FirstSampleAt *time.Time
	LastSampleAt  *time.Time

	// Latency percentiles / maxima (ms).
	P50LatencyMs *int
	P95LatencyMs *int
	MaxLatencyMs *int

	// Loss stats.
	AvgLossPct *float64
	MaxLossPct *float64

	// Jitter stats.
	AvgJitterMs *float64
	MaxJitterMs *float64

	// Threshold-breach counts / seconds.
	BreachCount   *int
	BreachSeconds *float64

	// Incident summary.
	IncidentCount          *int
	LongestIncidentSeconds *float64
	// ClosedIncidentCount and ClosedIncidentDurationSeconds carry the raw fields
	// needed for true MTTR = ClosedIncidentDurationSeconds / ClosedIncidentCount.
	// Using raw fields (not the derived ratio) allows correct multi-day aggregation
	// in Grafana via sum_over_time on both and dividing at query time.
	ClosedIncidentCount           *int
	ClosedIncidentDurationSeconds *float64
	// LongestClosedIncidentSeconds is the longest single CLOSED incident's
	// duration that day (nil when none closed) — unlike
	// LongestIncidentSeconds, it never reflects a still-open outage's
	// partial-so-far duration. See migration 044.
	LongestClosedIncidentSeconds *float64

	// IncidentBucket* count closed incidents by wall-clock duration, for
	// building a network-wide "how long do outages last" distribution
	// without re-scanning raw ping_history. See migrations 038, 039.
	IncidentBucketUnder1m   *int
	IncidentBucket1To5m     *int
	IncidentBucket5To15m    *int
	IncidentBucket15To60m   *int
	IncidentBucket60To120m  *int
	IncidentBucket120To180m *int
	IncidentBucketOver180m  *int

	// IncidentStartCount counts incidents that began with a genuine
	// UP→DOWN/FLICKERING transition that day, whether or not they've since
	// recovered — excludes outages already underway at day start. See
	// migration 040.
	IncidentStartCount *int
	// IncidentStartCountDown and IncidentStartCountFlickering split
	// IncidentStartCount by the incident's dominant status. See migration 042.
	IncidentStartCountDown       *int
	IncidentStartCountFlickering *int

	// Instability score (composite, in [0,1]).
	InstabilityScore *float64
}

// ---------------------------------------------------------------------------
// Analytics API types — used by GET /api/analytics/*
// ---------------------------------------------------------------------------

// Resolution is the time-bucket granularity for a timeseries response.
type Resolution string

const (
	ResolutionRaw    Resolution = "raw"
	ResolutionHourly Resolution = "hourly"
	ResolutionDaily  Resolution = "daily"
)

// AnalyticsPoint is one bucket in a timeseries response.
type AnalyticsPoint struct {
	Timestamp     time.Time `json:"ts"`
	Status        string    `json:"status"`
	Quality       string    `json:"quality"`
	RttAvgMs      *float64  `json:"rtt_avg_ms,omitempty"`
	RttP50Ms      *int      `json:"rtt_p50_ms,omitempty"`
	RttP95Ms      *int      `json:"rtt_p95_ms,omitempty"`
	RttMaxMs      *int      `json:"rtt_max_ms,omitempty"`
	LossPct       *float64  `json:"loss_pct,omitempty"`
	JitterMs      *float64  `json:"jitter_ms,omitempty"`
	CoverageRatio float64   `json:"coverage"`
	NoData        bool      `json:"no_data"`
	BreachCount   *int      `json:"breach_count,omitempty"`
	BreachSeconds *float64  `json:"breach_seconds,omitempty"`
}

// AnalyticsAnnotation is a visible config-change event in the analytics range.
type AnalyticsAnnotation struct {
	Timestamp  time.Time `json:"ts"`
	ActionType string    `json:"action_type"` // create, update, delete
	EntityType string    `json:"entity_type"` // device, panel, dashboard
}

// AnalyticsIncident is one incident record in an analytics API response.
type AnalyticsIncident struct {
	StartedAt       time.Time  `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	Status          string     `json:"status"`
	DurationSeconds float64    `json:"duration_seconds"`
	SampleCount     int        `json:"sample_count"`
	IsOpen          bool       `json:"is_open"`
}

// PeriodAggregate is a condensed aggregate summary for API responses.
type PeriodAggregate struct {
	UpSeconds       float64  `json:"up_seconds"`
	DownSeconds     float64  `json:"down_seconds"`
	FlickerSeconds  float64  `json:"flicker_seconds"`
	UnknownSeconds  float64  `json:"unknown_seconds"`
	ObservedSeconds float64  `json:"observed_seconds"`
	NoDataSeconds   float64  `json:"no_data_seconds"`
	CoverageRatio   float64  `json:"coverage_ratio"`
	Availability    float64  `json:"availability"` // fraction [0,1]; -1 = NO_DATA
	GoodSeconds     float64  `json:"good_seconds"`
	DegradedSeconds float64  `json:"degraded_seconds"`
	BadSeconds      float64  `json:"bad_seconds"`
	SampleCount     int      `json:"sample_count"`
	AvgRttMs        *float64 `json:"avg_rtt_ms,omitempty"`
	P50RttMs        *int     `json:"p50_rtt_ms,omitempty"`
	P95RttMs        *int     `json:"p95_rtt_ms,omitempty"`
	MaxRttMs        *int     `json:"max_rtt_ms,omitempty"`
	AvgLossPct      *float64 `json:"avg_loss_pct,omitempty"`
	MaxLossPct      *float64 `json:"max_loss_pct,omitempty"`
	AvgJitterMs     *float64 `json:"avg_jitter_ms,omitempty"`
	MaxJitterMs     *float64 `json:"max_jitter_ms,omitempty"`
	BreachCount     *int     `json:"breach_count,omitempty"`
	BreachSeconds   *float64 `json:"breach_seconds,omitempty"`
}

// BaselineStatus classifies a device's performance against its rolling baseline.
type BaselineStatus string

const (
	BaselineStatusInsufficient BaselineStatus = "INSUFFICIENT_BASELINE"
	BaselineStatusNormal       BaselineStatus = "NORMAL"
	BaselineStatusDegraded     BaselineStatus = "DEGRADED"
	BaselineStatusImproved     BaselineStatus = "IMPROVED"
)

// BaselineResult compares current-period metrics to the 30-day rolling baseline.
type BaselineResult struct {
	Status           BaselineStatus `json:"status"`
	BaselineAvailPct *float64       `json:"baseline_avail_pct,omitempty"`
	CurrentAvailPct  *float64       `json:"current_avail_pct,omitempty"`
	AvailDeltaPct    *float64       `json:"avail_delta_pct,omitempty"`
}

// PrevPeriodResult compares the current period to the equivalent preceding period.
type PrevPeriodResult struct {
	From          time.Time        `json:"from"`
	To            time.Time        `json:"to"`
	Aggregate     *PeriodAggregate `json:"aggregate,omitempty"`
	AvailDeltaPct *float64         `json:"avail_delta_pct,omitempty"`
}

// TimeseriesMeta carries the request context echoed back in a timeseries response.
type TimeseriesMeta struct {
	DeviceID           int64      `json:"device_id"`
	TargetID           int64      `json:"target_id"`
	DeviceIP           string     `json:"device_ip"`
	From               time.Time  `json:"from"`
	To                 time.Time  `json:"to"`
	Timezone           string     `json:"timezone"`
	Resolution         Resolution `json:"resolution"`
	AggregationVersion int        `json:"aggregation_version"`
	PointCount         int        `json:"point_count"`
}

// TimeseriesResponse is the response for GET /api/analytics/timeseries.
type TimeseriesResponse struct {
	Meta        TimeseriesMeta        `json:"meta"`
	Points      []AnalyticsPoint      `json:"points"`
	Incidents   []AnalyticsIncident   `json:"incidents"`
	Annotations []AnalyticsAnnotation `json:"annotations"`
	Comparison  *PrevPeriodResult     `json:"comparison,omitempty"`
	Baseline    *BaselineResult       `json:"baseline,omitempty"`
}

// IncidentSummary is incident statistics for the device summary endpoint.
type IncidentSummary struct {
	Count              int      `json:"count"`
	ClosedCount        int      `json:"closed_count"`
	LongestSeconds     float64  `json:"longest_seconds"`
	TotalSeconds       float64  `json:"total_seconds"`
	AvgDurationSeconds *float64 `json:"avg_duration_seconds,omitempty"`
	MTTR               *float64 `json:"mttr_seconds,omitempty"`
	IsOpen             bool     `json:"is_open"`
}

// InstabilityResult is the instability score for the device summary endpoint.
type InstabilityResult struct {
	Total           float64 `json:"total"`
	TransitionScore float64 `json:"transition"`
	DownScore       float64 `json:"down"`
	FlickerScore    float64 `json:"flicker"`
	DegradedScore   float64 `json:"degraded"`
	LowCovScore     float64 `json:"low_coverage"`
}

// DeviceSummaryResponse is the response for GET /api/analytics/device/:id/summary.
type DeviceSummaryResponse struct {
	DeviceID    int64             `json:"device_id"`
	TargetID    int64             `json:"target_id"`
	From        time.Time         `json:"from"`
	To          time.Time         `json:"to"`
	Timezone    string            `json:"timezone"`
	Aggregate   PeriodAggregate   `json:"aggregate"`
	Incidents   IncidentSummary   `json:"incidents"`
	Instability InstabilityResult `json:"instability"`
	Comparison  *PrevPeriodResult `json:"comparison,omitempty"`
	Baseline    *BaselineResult   `json:"baseline,omitempty"`
}
