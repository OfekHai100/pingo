// Package reports implements the canonical analysis engine for report jobs.
// All renderers (Excel, PDF, Grafana) must consume the output of RunAnalysis
// without recalculating any metric formula. This package reuses the analytics
// engine (Prompts 3, 7, 8) for every computation.
package reports

import "time"

// BucketClass classifies a calendar bucket's temporal / data-availability status.
// The four non-complete classes are the primary classification outputs mandated
// by the report spec.
type BucketClass string

const (
	// BucketClassFuture: the bucket has not started yet.
	BucketClassFuture BucketClass = "future"
	// BucketClassInProgress: the bucket has started but not ended.
	BucketClassInProgress BucketClass = "in_progress"
	// BucketClassNoData: the bucket has ended with zero samples (no monitoring data).
	BucketClassNoData BucketClass = "no_data"
	// BucketClassCollectionGap: the bucket has ended but coverage is below the
	// minimum threshold; the aggregate exists but may be unreliable.
	BucketClassCollectionGap BucketClass = "collection_gap"
	// BucketClassComplete: the bucket is finished with adequate coverage.
	BucketClassComplete BucketClass = "complete"
)

// IncidentRecord is a JSON-serialisable copy of analytics.RawIncident.
type IncidentRecord struct {
	StartedAt       time.Time  `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	Status          string     `json:"status"`
	DurationSeconds float64    `json:"duration_seconds"`
	SampleCount     int        `json:"sample_count"`
	IsOpen          bool       `json:"is_open"`
}

// CorrelationEvidenceRecord is a JSON-serialisable copy of analytics.CorrelationEvidence.
type CorrelationEvidenceRecord struct {
	Kind        string  `json:"kind"`
	Description string  `json:"description"`
	Weight      float64 `json:"weight"`
}

// IncidentCorrelation holds the correlation result for one incident.
type IncidentCorrelation struct {
	IncidentStartedAt time.Time                   `json:"incident_started_at"`
	RelatedTargetIDs  []int64                     `json:"related_target_ids,omitempty"`
	Evidence          []CorrelationEvidenceRecord `json:"evidence,omitempty"`
	Confidence        float64                     `json:"confidence"`
}

// RawSampleRecord is one ping_history sample (optional output).
type RawSampleRecord struct {
	At        time.Time `json:"at"`
	Status    string    `json:"status"`
	Quality   string    `json:"quality"`
	LatencyMs *int      `json:"latency_ms,omitempty"`
	LossPct   *float64  `json:"loss_pct,omitempty"`
	JitterMs  *float64  `json:"jitter_ms,omitempty"`
}

// DayResult is the canonical analysis for one calendar day within the report period.
type DayResult struct {
	Day             time.Time        `json:"day"` // midnight in the report timezone
	Class           BucketClass      `json:"class"`
	CoverageRatio   float64          `json:"coverage_ratio"`
	Availability    float64          `json:"availability"` // fraction [0,1]; -1 = NO_DATA
	UpSeconds       float64          `json:"up_seconds"`
	DownSeconds     float64          `json:"down_seconds"`
	FlickerSeconds  float64          `json:"flicker_seconds"`
	UnknownSeconds  float64          `json:"unknown_seconds"`
	ObservedSeconds float64          `json:"observed_seconds"`
	NoDataSeconds   float64          `json:"no_data_seconds"`
	GoodSeconds     float64          `json:"good_seconds"`
	DegradedSeconds float64          `json:"degraded_seconds"`
	BadSeconds      float64          `json:"bad_seconds"`
	BreachCount     *int             `json:"breach_count,omitempty"`
	BreachSeconds   *float64         `json:"breach_seconds,omitempty"`
	Incidents       []IncidentRecord `json:"incidents,omitempty"`
}

// TargetAnalysis is the full canonical analysis for one monitored target.
// IsCritical and IsMuted are aggregated across all device aliases for this target
// (IsCritical = any alias is critical; IsMuted = all aliases are muted).
type TargetAnalysis struct {
	TargetID           int64  `json:"target_id"`
	Address            string `json:"address,omitempty"` // host/IP shown to humans instead of TargetID
	AggregationVersion int    `json:"aggregation_version"`
	IsCritical         bool   `json:"is_critical"`
	IsMuted            bool   `json:"is_muted"`

	// MeetsTarget reports whether Availability >= the report's availability target.
	// nil when availability is unknown (NO_DATA) so renderers can show "—".
	MeetsTarget *bool `json:"meets_target,omitempty"`

	// Overall period aggregate.
	CoverageRatio   float64 `json:"coverage_ratio"`
	Availability    float64 `json:"availability"` // -1 = NO_DATA
	UpSeconds       float64 `json:"up_seconds"`
	DownSeconds     float64 `json:"down_seconds"`
	FlickerSeconds  float64 `json:"flicker_seconds"`
	UnknownSeconds  float64 `json:"unknown_seconds"`
	ObservedSeconds float64 `json:"observed_seconds"`
	NoDataSeconds   float64 `json:"no_data_seconds"`
	GoodSeconds     float64 `json:"good_seconds"`
	DegradedSeconds float64 `json:"degraded_seconds"`
	BadSeconds      float64 `json:"bad_seconds"`
	SampleCount     int     `json:"sample_count"`

	// Latency (nil when no valid latency samples).
	AvgLatencyMs *float64 `json:"avg_latency_ms,omitempty"`
	P50LatencyMs *int     `json:"p50_latency_ms,omitempty"`
	P95LatencyMs *int     `json:"p95_latency_ms,omitempty"`
	MaxLatencyMs *int     `json:"max_latency_ms,omitempty"`

	// Loss / jitter.
	AvgLossPct  *float64 `json:"avg_loss_pct,omitempty"`
	MaxLossPct  *float64 `json:"max_loss_pct,omitempty"`
	AvgJitterMs *float64 `json:"avg_jitter_ms,omitempty"`
	MaxJitterMs *float64 `json:"max_jitter_ms,omitempty"`

	// Threshold-breach metrics (nil when all samples had unknown thresholds).
	BreachCount   *int     `json:"breach_count,omitempty"`
	BreachSeconds *float64 `json:"breach_seconds,omitempty"`

	// Incident metrics.
	IncidentCount       int      `json:"incident_count"`
	ClosedIncidentCount int      `json:"closed_incident_count"`
	LongestIncidentSecs float64  `json:"longest_incident_seconds"`
	TotalIncidentSecs   float64  `json:"total_incident_seconds"`
	MTTR                *float64 `json:"mttr_seconds,omitempty"`
	HasOpenIncident     bool     `json:"has_open_incident"`

	// Instability score components (Prompt 7).
	InstabilityTotal      float64 `json:"instability_total"`
	InstabilityTransition float64 `json:"instability_transition"`
	InstabilityDown       float64 `json:"instability_down"`
	InstabilityFlicker    float64 `json:"instability_flicker"`
	InstabilityDegraded   float64 `json:"instability_degraded"`
	InstabilityLowCov     float64 `json:"instability_low_cov"`

	// Previous-period comparison (nil when not requested or unavailable).
	PrevPeriodFrom   *time.Time `json:"prev_period_from,omitempty"`
	PrevPeriodTo     *time.Time `json:"prev_period_to,omitempty"`
	PrevAvailability *float64   `json:"prev_availability,omitempty"`
	AvailDeltaPct    *float64   `json:"avail_delta_pct,omitempty"`

	// Rolling 30-day baseline (Prompt 8).
	// BaselineStatus is always set; other fields are non-nil only when adequate.
	BaselineStatus   string   `json:"baseline_status"` // INSUFFICIENT_BASELINE | NORMAL | DEGRADED | IMPROVED
	BaselineAvailPct *float64 `json:"baseline_avail_pct,omitempty"`
	CurrentAvailPct  *float64 `json:"current_avail_pct,omitempty"`
	BaselineDeltaPct *float64 `json:"baseline_delta_pct,omitempty"`

	// Per-day breakdown (chart data for renderers).
	Days []DayResult `json:"days"`

	// MorningStatuses holds this target's status at 08:00 (report timezone) for
	// each day in ReportAnalysis.SnapshotDays, aligned 1:1 by index. Each value is
	// a status token (UP/DOWN/FLICKERING/UNKNOWN), or "" when no monitoring data
	// existed near 08:00 that day. Drives the morning-snapshot matrix in the XLSX.
	MorningStatuses []string `json:"morning_statuses,omitempty"`

	// EveningStatuses mirrors MorningStatuses for 20:00, aligned 1:1 by index
	// to ReportAnalysis.EveningSnapshotDays (its own day list — not necessarily
	// identical to SnapshotDays for a period that starts/ends mid-day). Drives
	// the evening-snapshot matrix in the XLSX.
	EveningStatuses []string `json:"evening_statuses,omitempty"`

	// MorningStatusChanged flags whether the morning snapshot shows a real
	// status change: for daily reports, vs. yesterday's 08:00 (outside the
	// period — see RunAnalysis); for every other report type, across any two
	// days within MorningStatuses. nil when there isn't enough data to judge
	// (fewer than two comparable, non-empty readings).
	MorningStatusChanged *bool `json:"morning_status_changed,omitempty"`
	// EveningStatusChanged mirrors MorningStatusChanged for the 20:00 snapshot.
	EveningStatusChanged *bool `json:"evening_status_changed,omitempty"`

	// All incidents within the period.
	Incidents []IncidentRecord `json:"incidents,omitempty"`

	// Incident correlations across visible targets in the same scope.
	Correlations []IncidentCorrelation `json:"correlations,omitempty"`

	// Raw samples (only populated when IncludeRawSamples is true).
	RawSamples []RawSampleRecord `json:"raw_samples,omitempty"`
}

// NetworkAggregate is the scope-wide summary across all analysed targets.
type NetworkAggregate struct {
	AvgAvailability   float64 `json:"avg_availability"` // arithmetic mean, -1 if no targets
	MinAvailability   float64 `json:"min_availability"`
	MaxAvailability   float64 `json:"max_availability"`
	TotalTargets      int     `json:"total_targets"`
	TargetsUp         int     `json:"targets_up"` // dominant status UP at period end
	TargetsDown       int     `json:"targets_down"`
	TargetsFlickering int     `json:"targets_flickering"`
	CriticalDown      int     `json:"critical_down"`
	// Availability-target verdict counts (against ReportAnalysis.AvailabilityTargetPct).
	TargetsMeetingTarget int `json:"targets_meeting_target"`
	TargetsBelowTarget   int `json:"targets_below_target"`
	// TargetsAvailableBelowTarget is the subset of TargetsBelowTarget that was
	// reachable at least some of the time (Availability > 0) — i.e. excludes
	// addresses that were completely down the whole period, which are already
	// obvious from TargetsDown/CriticalDown.
	TargetsAvailableBelowTarget int `json:"targets_available_below_target"`
	TotalIncidents    int     `json:"total_incidents"`
	AvgInstability    float64 `json:"avg_instability"`
	TotalDownSeconds  float64 `json:"total_down_seconds"`
	TotalBreachCount  int     `json:"total_breach_count"`
}

// CoverageSummary summarises data-coverage quality for the scope.
type CoverageSummary struct {
	AggregationVersion  int     `json:"aggregation_version"`
	TargetsWithData     int     `json:"targets_with_data"`
	TargetsInsufficient int     `json:"targets_insufficient_baseline"`
	AvgCoverageRatio    float64 `json:"avg_coverage_ratio"`
	MinCoverageRatio    float64 `json:"min_coverage_ratio"`
}

// ReportAnalysis is the top-level canonical result stored in report_jobs.analysis.
// All fields that a renderer needs to produce the report without recalculating
// any formula are present in this struct.
type ReportAnalysis struct {
	ReportType         string    `json:"report_type"`
	AggregationVersion int       `json:"aggregation_version"`
	PeriodStart        time.Time `json:"period_start"`
	PeriodEnd          time.Time `json:"period_end"`
	Timezone           string    `json:"timezone"`
	IsPartial          bool      `json:"is_partial"`
	GeneratedAt        time.Time `json:"generated_at"`

	// AvailabilityTargetPct is the availability goal (e.g. 99) each address is
	// judged against. Replaces the old, unclear "SLA" concept.
	AvailabilityTargetPct float64 `json:"availability_target_pct"`
	// WeekNumber is the Sunday-based week-of-year for weekly reports (nil otherwise).
	WeekNumber *int `json:"week_number,omitempty"`

	// Scope metadata.
	TotalTargets    int `json:"total_targets"`
	CriticalTargets int `json:"critical_targets"`
	MutedTargets    int `json:"muted_targets"`

	// Period class for the whole period.
	PeriodClass BucketClass `json:"period_class"`

	// SnapshotDays lists each calendar day (midnight in the report timezone) whose
	// 08:00 falls within the period. Each TargetAnalysis.MorningStatuses entry
	// aligns to this list by index; it drives the daily 08:00 snapshot matrix.
	SnapshotDays []time.Time `json:"snapshot_days,omitempty"`

	// EveningSnapshotDays mirrors SnapshotDays for 20:00 — computed separately
	// since a period that starts/ends mid-day can include one hour's day but
	// not the other's. Each TargetAnalysis.EveningStatuses entry aligns to this
	// list by index.
	EveningSnapshotDays []time.Time `json:"evening_snapshot_days,omitempty"`

	// Scope-wide summary (nil for zero-target scopes).
	NetworkAggregate *NetworkAggregate `json:"network_aggregate,omitempty"`

	// Per-target canonical analysis.
	Targets []TargetAnalysis `json:"targets"`

	// Coverage quality.
	CoverageSummary CoverageSummary `json:"coverage_summary"`
}
