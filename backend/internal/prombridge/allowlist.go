// Package prombridge implements a PostgreSQL-backed Prometheus remote-read
// bridge and a permission-aware Grafana→Prometheus query proxy.
package prombridge

import "strings"

// MetricResolution controls which PostgreSQL table backs a metric.
type MetricResolution int

const (
	ResolutionRaw    MetricResolution = iota // ping_history
	ResolutionHourly                         // target_hourly_rollup
	ResolutionDaily                          // target_daily_rollup
	ResolutionAny                            // chooses based on step hint
)

// MetricDef describes one allowlisted pingo metric.
type MetricDef struct {
	// Name is the exact Prometheus metric name.
	Name string
	// Help is the human-readable description.
	Help string
	// Resolution is the preferred source; ResolutionAny defers to step hint.
	Resolution MetricResolution
	// RawCol is the column in ping_history (used when resolution = Raw or Any with fine step).
	RawCol string
	// HourlyCol is the column in target_hourly_rollup.
	HourlyCol string
	// DailyCol is the column in target_daily_rollup (v2 columns only).
	DailyCol string
	// ValueEncoder converts a nullable float64 from the DB to a Prometheus float.
	// nil means identity; a NaN signals no-data.
	ValueEncoder func(v *float64) float64
}

const (
	fleetRecordingRulePrefix  = "pingo:fleet:"
	targetRecordingRulePrefix = "pingo:target:"
)

// adminMetricPrefixes are pinger_* metric name prefixes that only admins may query.
// All non-listed pinger_* and all unknown namespaces are rejected for regular users.
var adminMetricPrefixes = []string{
	"pinger_rollup_",
	"pinger_websocket_",
	"pinger_sweep_",
	"pinger_probe_", // probe_attempts_total, probe_outcomes_total, probe_interval_seconds
	"pinger_overdue_",
	"pinger_transition_",
	"pinger_active_", // pinger_active_targets (fleet-level, not per-device)
}

// userPingerMetrics are pinger_* metrics that regular (non-admin) users may query.
// The proxy injects a target_id selector for every metric in this map so that
// users can only see data for their own visible devices.
var userPingerMetrics = map[string]bool{
	// Legacy ip-labeled metrics (deprecated; kept for one compatibility release).
	"pinger_rtt_ms":          true,
	"pinger_packet_loss_pct": true,
	"pinger_jitter_ms":       true,
	"pinger_status":          true,
	"pinger_quality":         true,
	"pinger_last_check_unix": true,

	// Stable-identity per-target metrics (target_id label only, no ip).
	"pinger_target_rtt_ms":                   true,
	"pinger_target_loss_pct":                 true,
	"pinger_target_jitter_ms":                true,
	"pinger_target_status":                   true,
	"pinger_target_quality":                  true,
	"pinger_target_last_check_unix":          true,
	"pinger_target_next_check_unix":          true,
	"pinger_target_no_data":                  true,
	"pinger_target_breach_count_last":        true,
	"pinger_target_breach_seconds_last":      true,
	"pinger_target_incident_count_last":      true,
	"pinger_target_instability_score_last":   true,
	"pinger_target_avail_baseline_delta_pct": true,
	"pinger_target_avail_prev_day_delta_pct": true,
}

// Allowlist is the complete set of pingo_* metrics served from PostgreSQL.
var Allowlist = map[string]MetricDef{
	"pingo_target_status": {
		Name:       "pingo_target_status",
		Help:       "Dominant status for the period: 2=UP 1=FLICKERING 0=DOWN -1=UNKNOWN",
		Resolution: ResolutionAny,
		RawCol:     "status",
		// Hourly/daily rollup: return 2/1/0 based on dominant-seconds so that
		// dashboard expressions like (metric == bool 2) work correctly.
		HourlyCol: "CASE WHEN COALESCE(status_up_seconds,0) >= COALESCE(status_flickering_seconds,0)" +
			" AND COALESCE(status_up_seconds,0) >= COALESCE(status_down_seconds,0) THEN 2.0" +
			" WHEN COALESCE(status_flickering_seconds,0) >= COALESCE(status_down_seconds,0) THEN 1.0" +
			" ELSE 0.0 END",
		DailyCol: "CASE WHEN COALESCE(status_up_seconds,0) >= COALESCE(status_flickering_seconds,0)" +
			" AND COALESCE(status_up_seconds,0) >= COALESCE(status_down_seconds,0) THEN 2.0" +
			" WHEN COALESCE(status_flickering_seconds,0) >= COALESCE(status_down_seconds,0) THEN 1.0" +
			" ELSE 0.0 END",
	},
	"pingo_target_quality": {
		Name:       "pingo_target_quality",
		Help:       "Dominant quality for the period: 2=GOOD 1=DEGRADED 0=BAD",
		Resolution: ResolutionAny,
		RawCol:     "quality",
		HourlyCol: "CASE WHEN COALESCE(quality_good_seconds,0) >= COALESCE(quality_degraded_seconds,0)" +
			" AND COALESCE(quality_good_seconds,0) >= COALESCE(quality_bad_seconds,0) THEN 2.0" +
			" WHEN COALESCE(quality_degraded_seconds,0) >= COALESCE(quality_bad_seconds,0) THEN 1.0" +
			" ELSE 0.0 END",
		DailyCol: "CASE WHEN COALESCE(quality_good_seconds,0) >= COALESCE(quality_degraded_seconds,0)" +
			" AND COALESCE(quality_good_seconds,0) >= COALESCE(quality_bad_seconds,0) THEN 2.0" +
			" WHEN COALESCE(quality_degraded_seconds,0) >= COALESCE(quality_bad_seconds,0) THEN 1.0" +
			" ELSE 0.0 END",
	},
	"pingo_target_rtt_avg_ms": {
		Name:       "pingo_target_rtt_avg_ms",
		Help:       "Average round-trip time in milliseconds",
		Resolution: ResolutionAny,
		RawCol:     "latency_ms",
		HourlyCol:  "avg_latency_ms",
		DailyCol:   "",
	},
	"pingo_target_rtt_p50_ms": {
		Name:       "pingo_target_rtt_p50_ms",
		Help:       "P50 round-trip time in milliseconds",
		Resolution: ResolutionAny,
		RawCol:     "latency_ms", // avg RTT per burst; true P50 requires hourly/daily rollup
		HourlyCol:  "p50_latency_ms",
		DailyCol:   "p50_latency_ms",
	},
	"pingo_target_rtt_p95_ms": {
		Name:       "pingo_target_rtt_p95_ms",
		Help:       "P95 round-trip time in milliseconds",
		Resolution: ResolutionAny,
		RawCol:     "latency_ms", // avg RTT per burst; true P95 requires hourly/daily rollup
		HourlyCol:  "p95_latency_ms",
		DailyCol:   "p95_latency_ms",
	},
	"pingo_target_rtt_max_ms": {
		Name:       "pingo_target_rtt_max_ms",
		Help:       "Maximum round-trip time in milliseconds",
		Resolution: ResolutionAny,
		RawCol:     "latency_ms", // avg RTT per burst; true max requires hourly/daily rollup
		HourlyCol:  "max_latency_ms",
		DailyCol:   "max_latency_ms",
	},
	"pingo_target_loss_pct": {
		Name:       "pingo_target_loss_pct",
		Help:       "Average packet loss percentage",
		Resolution: ResolutionAny,
		RawCol:     "packet_loss_pct",
		HourlyCol:  "avg_loss_pct",
		DailyCol:   "avg_loss_pct",
	},
	"pingo_target_jitter_ms": {
		Name:       "pingo_target_jitter_ms",
		Help:       "Average jitter in milliseconds",
		Resolution: ResolutionAny,
		RawCol:     "jitter_ms",
		HourlyCol:  "avg_jitter_ms",
		DailyCol:   "avg_jitter_ms",
	},
	"pingo_target_coverage": {
		Name:       "pingo_target_coverage",
		Help:       "Fraction of the period with observed samples [0,1]",
		Resolution: ResolutionAny,
		HourlyCol:  "coverage_ratio",
		DailyCol:   "coverage_ratio",
	},
	"pingo_target_no_data_seconds": {
		Name:       "pingo_target_no_data_seconds",
		Help:       "Seconds with no monitoring data in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "no_data_seconds",
		DailyCol:   "no_data_seconds",
	},
	"pingo_target_availability_pct": {
		Name:       "pingo_target_availability_pct",
		Help:       "Availability percentage (UP seconds / observed seconds × 100)",
		Resolution: ResolutionAny,
		HourlyCol:  "status_up_seconds",
		DailyCol:   "status_up_seconds",
	},
	"pingo_target_up_seconds": {
		Name:       "pingo_target_up_seconds",
		Help:       "Seconds with UP status in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "status_up_seconds",
		DailyCol:   "status_up_seconds",
	},
	"pingo_target_down_seconds": {
		Name:       "pingo_target_down_seconds",
		Help:       "Seconds with DOWN status in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "status_down_seconds",
		DailyCol:   "status_down_seconds",
	},
	"pingo_target_flicker_seconds": {
		Name:       "pingo_target_flicker_seconds",
		Help:       "Seconds with FLICKERING status in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "status_flickering_seconds",
		DailyCol:   "status_flickering_seconds",
	},
	"pingo_target_breach_count": {
		Name:       "pingo_target_breach_count",
		Help:       "Number of threshold-breach events in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "breach_count",
		DailyCol:   "breach_count",
	},
	"pingo_target_breach_seconds": {
		Name:       "pingo_target_breach_seconds",
		Help:       "Total seconds above threshold in the period",
		Resolution: ResolutionAny,
		HourlyCol:  "breach_seconds",
		DailyCol:   "breach_seconds",
	},
	"pingo_target_incident_count": {
		Name:       "pingo_target_incident_count",
		Help:       "Number of DOWN/FLICKERING incidents in the period",
		Resolution: ResolutionDaily,
		DailyCol:   "incident_count",
	},
	"pingo_target_longest_incident_seconds": {
		Name:       "pingo_target_longest_incident_seconds",
		Help:       "Duration of the longest incident in the period",
		Resolution: ResolutionDaily,
		DailyCol:   "longest_incident_seconds",
	},
	"pingo_target_closed_incident_count": {
		Name:       "pingo_target_closed_incident_count",
		Help:       "Number of incidents that closed (recovered) within the period",
		Resolution: ResolutionDaily,
		DailyCol:   "closed_incident_count",
	},
	"pingo_target_closed_incident_duration_seconds": {
		Name:       "pingo_target_closed_incident_duration_seconds",
		Help:       "Total DOWN+FLICKERING duration of closed incidents in the period (seconds); divide by closed_incident_count for true MTTR",
		Resolution: ResolutionDaily,
		DailyCol:   "closed_incident_duration_seconds",
	},
	"pingo_target_instability_score": {
		Name:       "pingo_target_instability_score",
		Help:       "Composite instability score in [0,1]; computed nightly",
		Resolution: ResolutionDaily,
		DailyCol:   "instability_score",
	},
}

// IsKnownMetric reports whether name is a metric the proxy may handle.
// Returns (allowed, isAdmin) where isAdmin means the metric is restricted to admin users.
func IsKnownMetric(name string) (known bool, adminOnly bool) {
	if _, ok := Allowlist[name]; ok {
		return true, false
	}
	if userPingerMetrics[name] {
		return true, false
	}
	if strings.HasPrefix(name, targetRecordingRulePrefix) {
		return true, false
	}
	if strings.HasPrefix(name, fleetRecordingRulePrefix) {
		return true, true
	}
	for _, pfx := range adminMetricPrefixes {
		if strings.HasPrefix(name, pfx) {
			return true, true
		}
	}
	return false, false
}

// NeedsTargetID reports whether a metric requires a target_id label to be
// injected by the proxy. pingo_target_*, pingo:target:* recording rules,
// and user-visible pinger_* metrics do; fleet/admin-only metrics do not.
func NeedsTargetID(name string) bool {
	if _, ok := Allowlist[name]; ok {
		return true
	}
	if strings.HasPrefix(name, targetRecordingRulePrefix) {
		return true
	}
	return userPingerMetrics[name]
}

// ChooseResolution selects raw/hourly/daily based on the Prometheus step hint.
// stepMs=0 (instant queries and unset hints) uses Raw so that current ping_history
// data is served; fetchTimeSeries falls back to Hourly when the metric has no RawCol.
func ChooseResolution(def MetricDef, stepMs int64) MetricResolution {
	if def.Resolution != ResolutionAny {
		return def.Resolution
	}
	const hourMs = int64(3_600_000)
	const dayMs = int64(86_400_000)
	switch {
	case stepMs < hourMs: // includes stepMs=0 (instant queries)
		return ResolutionRaw
	case stepMs >= dayMs:
		return ResolutionDaily
	default:
		return ResolutionHourly
	}
}
