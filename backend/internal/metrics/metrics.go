package metrics

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// registerOnce makes MustRegister safe to call multiple times (e.g., in test
// suites that initialise multiple packages referencing this one).
var registerOnce sync.Once

// probeProtocols and probeOutcomes enumerate every possible label value for the
// probe counters.  They are used by DeleteTargetMetrics to remove all series
// without iterating the entire registry.
var (
	probeProtocols = []string{"icmp", "tcp"}
	probeOutcomes  = []string{"success", "failed"}
)

var (
	// -----------------------------------------------------------------------
	// Rollup health metrics.
	// -----------------------------------------------------------------------

	RollupRunsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "pinger_rollup_runs_total", Help: "Daily rollup runs by outcome"},
		[]string{"outcome"},
	)
	RollupTargetFailuresTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "pinger_rollup_target_failures_total", Help: "Per-target rollup failures by stage"},
		[]string{"stage"},
	)
	RollupLastRunUnix = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_rollup_last_run_unix", Help: "Unix timestamp of the last completed rollup run"},
	)
	RollupLastRunTargets = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_rollup_last_run_targets", Help: "Number of targets processed in the last rollup run"},
	)
	RollupLastRunFailures = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_rollup_last_run_failures", Help: "Number of target failures in the last rollup run"},
	)
	RollupLastRunFailureRatio = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_rollup_last_run_failure_ratio", Help: "Failure ratio in the last rollup run"},
	)
	RollupLastRunSuccessful = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_rollup_last_run_successful", Help: "1 when the last rollup run completed without target failures, 0 otherwise"},
	)
	DatabaseSizeBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_database_size_bytes", Help: "Current PostgreSQL database size in bytes"},
	)
	PingHistorySizeBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_size_bytes", Help: "Total size of all ping_history partitions in bytes, including indexes"},
	)
	PingHistoryLargestPartitionBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_largest_partition_bytes", Help: "Size of the largest ping_history partition in bytes, including indexes"},
	)
	PingHistoryOldestSampleUnix = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_oldest_sample_unix", Help: "Unix timestamp of the oldest retained raw ping sample, or 0 when empty"},
	)
	PingHistoryRetentionDays = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_retention_days", Help: "Configured raw ping history retention period in days"},
	)
	EffectiveIntervalUpSeconds = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_effective_interval_up_seconds", Help: "Effective probe interval for UP and UNKNOWN targets"},
	)
	EffectiveIntervalFlickeringSeconds = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_effective_interval_flickering_seconds", Help: "Effective probe interval for FLICKERING targets"},
	)
	EffectiveIntervalDownMinSeconds = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_effective_interval_down_min_seconds", Help: "Effective minimum randomized probe interval for DOWN targets"},
	)
	EffectiveIntervalDownMaxSeconds = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_effective_interval_down_max_seconds", Help: "Effective maximum randomized probe interval for DOWN targets"},
	)
	EstimatedBusyWorkers = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_estimated_busy_workers", Help: "Estimated average workers occupied by the current target status mix"},
	)
	AdaptiveHeadroomRatio = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_adaptive_headroom_ratio", Help: "Estimated busy-worker ratio: estimated busy workers divided by configured workers"},
	)
	AdaptiveAtCeiling = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "pinger_adaptive_at_ceiling", Help: "1 when an adaptive interval is clamped at a capacity ceiling"},
		[]string{"param"},
	)
	EffectiveRetentionDays = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_effective_retention_days", Help: "Effective raw ping-history retention period in days"},
	)
	AppDataBudgetBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_app_data_budget_bytes", Help: "Configured persistent-data budget for the Pingo application"},
	)
	PingHistoryBudgetBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_budget_bytes", Help: "Raw ping-history share of the application data budget"},
	)
	ProjectedPingHistoryBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_projected_retained_bytes", Help: "Projected retained raw ping-history bytes including weekly partition slack"},
	)
	RetentionBudgetRatio = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_retention_budget_ratio", Help: "Projected retained raw-history bytes divided by its storage budget"},
	)
	RetentionAtFloor = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_retention_at_floor", Help: "1 when minimum raw-history retention is projected not to fit the configured storage budget"},
	)
	PingHistoryNonHistoryBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_non_history_bytes", Help: "Measured non-ping_history database bytes (drives the dynamic storage reserve)"},
	)
	PingHistoryWritePaused = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_ping_history_write_paused", Help: "1 when raw ping_history inserts are paused because the storage budget is full"},
	)
	PingHistorySamplesDroppedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_ping_history_samples_dropped_total", Help: "Raw ping_history samples discarded because writes were paused by the storage-budget guard"},
	)
	ThresholdVersionIntegrityErrorsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_threshold_version_integrity_errors_total", Help: "ping_history rows with a non-NULL threshold_version that has no matching threshold_versions row (mem-reduction-plan.md Step 4)"},
	)
	PartitionCompactionsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_partition_compactions_total", Help: "ping_history partitions successfully VACUUM FULL compacted (mem-reduction-plan.md Step 1)"},
	)
	PartitionCompactionFailuresTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_partition_compaction_failures_total", Help: "Partition compaction attempts that failed (vacuum or marker write)"},
	)
	PartitionCompactionsBlocked = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_partition_compactions_blocked", Help: "Partitions currently blocked after 3 consecutive compaction failures"},
	)
	LogsPurgedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "pinger_logs_purged_total", Help: "logs table rows purged by the retention worker (mem-reduction-plan.md Step 6)"},
		[]string{"category"}, // "status_change" or "audit"
	)
	LogsPurgeLagRows = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "pinger_logs_purge_lag_rows", Help: "logs rows currently eligible for deletion (past cutoff, not protected by the keep-newest guard) but not yet purged"},
		[]string{"category"},
	)
	ICMPInfraErrorsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_icmp_infra_errors_total", Help: "Native ICMP echoes classified as infrastructure errors (buffer/parameter/API/unknown-status) — never counted against a target (mem-reduction-plan.md Step 7)"},
	)
	ICMPNativeActive = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_icmp_native_active", Help: "1 when the native ICMP circuit breaker is closed (native calls attempted); 0 when tripped (exec-only fallback)"},
	)

	// -----------------------------------------------------------------------
	// Host-resource sensing + the ResourceGovernor's derived budgets.
	// -----------------------------------------------------------------------

	HostTotalRAMBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_host_total_ram_bytes", Help: "Total physical RAM on the host machine"},
	)
	HostAvailableRAMBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_host_available_ram_bytes", Help: "Available physical RAM on the host machine"},
	)
	HostTotalDiskBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_host_total_disk_bytes", Help: "Total bytes on the data volume"},
	)
	HostFreeDiskBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_host_free_disk_bytes", Help: "Free bytes on the data volume available to this process"},
	)
	HostCPUCount = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_host_cpu_count", Help: "Number of logical CPUs on the host machine"},
	)
	ResourceEnabled = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_governor_enabled", Help: "1 when the resource governor is enabled"},
	)
	ResourceAppDataBudgetBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_app_data_budget_bytes", Help: "Governor-derived dynamic app-data byte budget fed to the storage guard (0 = not managed)"},
	)
	ResourceRAMBudgetBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_ram_budget_bytes", Help: "Governor-derived RAM byte budget for the process"},
	)
	ResourceGomemlimitBytes = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_gomemlimit_bytes", Help: "Soft heap ceiling applied via GOMEMLIMIT"},
	)
	ResourceEffectiveWorkers = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_effective_workers", Help: "Governor-derived effective worker concurrency"},
	)
	ResourceEffectiveBurst = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_effective_burst", Help: "Governor-derived effective probe burst (packets per probe)"},
	)
	ResourceGomaxprocs = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_gomaxprocs", Help: "Governor-derived GOMAXPROCS"},
	)
	ResourceDBMaxConns = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_db_max_conns", Help: "Host-derived DB pool size; applied at boot (pgx pools are not live-resizable), so a sustained drift from the running pool signals a restart would resize it"},
	)
	ResourceShedding = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_shedding", Help: "1 when the RAM load-shed valve is engaged (available RAM below critical margin)"},
	)
	ResourceMinViableBreached = prometheus.NewGauge(
		prometheus.GaugeOpts{Name: "pinger_resource_min_viable_breached", Help: "1 when the host is below minimum-viable resources for the current fleet"},
	)

	// -----------------------------------------------------------------------
	// WebSocket health metrics.
	// -----------------------------------------------------------------------

	WebSocketDroppedMessagesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "pinger_websocket_dropped_messages_total", Help: "WebSocket messages dropped because a client send queue was full"},
		[]string{"reason"},
	)

	// -----------------------------------------------------------------------
	// Scheduler health metrics.
	// -----------------------------------------------------------------------

	SweepDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "pinger_sweep_duration_seconds",
		Help:    "Wall-clock time to process all due targets in one scheduler iteration",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
	})
	ProbeIntervalSeconds = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "pinger_probe_interval_seconds",
			Help:    "Actual elapsed seconds between consecutive probes of the same target",
			Buckets: []float64{1, 2, 5, 10, 15, 20, 30, 60, 120},
		},
		[]string{"status"},
	)
	OverdueTargets = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "pinger_overdue_targets",
		Help: "Targets past their scheduled probe time at the start of each scheduler iteration",
	})
	TransitionLatencySeconds = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "pinger_transition_latency_seconds",
		Help:    "Time from probe result to status-change broadcast",
		Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
	})

	// -----------------------------------------------------------------------
	// Probe counters — stable identity (target_id only, no ip).
	// protocol is bounded: "icmp" on Windows, "tcp" on all other platforms.
	// outcome is bounded: "success" or "failed".
	// -----------------------------------------------------------------------

	ProbeAttemptsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "pinger_probe_attempts_total",
			Help: "Total probe packets sent; one counter per target and protocol",
		},
		[]string{"target_id", "protocol"},
	)
	ProbeOutcomesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "pinger_probe_outcomes_total",
			Help: "Individual probe outcomes; outcome is bounded to success or failed",
		},
		[]string{"target_id", "protocol", "outcome"},
	)

	// -----------------------------------------------------------------------
	// Stable-identity per-target current metrics (target_id + ip labels).
	// ip is bounded by the set of configured monitoring targets.
	// -----------------------------------------------------------------------

	TargetRTT = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_rtt_ms",
			Help: "Current average RTT in ms from the most recent probe burst",
		},
		[]string{"target_id", "ip"},
	)
	TargetLoss = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_loss_pct",
			Help: "Current packet loss percent from the most recent probe burst",
		},
		[]string{"target_id", "ip"},
	)
	TargetJitter = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_jitter_ms",
			Help: "Current jitter in ms from the most recent probe burst",
		},
		[]string{"target_id", "ip"},
	)
	TargetStatus = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_status",
			Help: "Current scheduler status: 2=UP 1=FLICKERING 0=DOWN",
		},
		[]string{"target_id", "ip"},
	)
	TargetQuality = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_quality",
			Help: "Current quality level: 2=GOOD 1=DEGRADED 0=BAD",
		},
		[]string{"target_id", "ip"},
	)
	TargetLastCheckUnix = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_last_check_unix",
			Help: "Unix timestamp of the most recently completed probe",
		},
		[]string{"target_id", "ip"},
	)
	TargetNextCheckUnix = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_next_check_unix",
			Help: "Unix timestamp of the next scheduled probe",
		},
		[]string{"target_id", "ip"},
	)
	// TargetNoData is 1 when either (a) the last nightly rollup found coverage
	// below the minimum threshold (< 50% of expected samples), or (b) the most
	// recent probe cycle produced zero usable echoes (mem-reduction-plan.md
	// Step 7 — e.g. every echo in the burst was discarded as an
	// infrastructure/unknown-status error). The scheduler resets this to 0 on
	// each probe that produces at least one usable echo, so the metric
	// reflects the most recent evidence-bearing assessment only.
	TargetNoData = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_no_data",
			Help: "1 when the last rollup period had insufficient sample coverage, or the last probe cycle had zero usable echoes; 0 otherwise",
		},
		[]string{"target_id", "ip"},
	)
	ProbeNoDataTotal = prometheus.NewCounter(
		prometheus.CounterOpts{Name: "pinger_probe_no_data_total", Help: "Probe cycles that produced zero usable echoes (mem-reduction-plan.md Step 7) — health state left unchanged"},
	)

	// -----------------------------------------------------------------------
	// Fleet-level metrics (no per-target labels).
	// -----------------------------------------------------------------------

	ActiveTargets = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "pinger_active_targets",
		Help: "Number of targets currently loaded in the scheduler",
	})

	// -----------------------------------------------------------------------
	// Analytics gauges — updated by the nightly rollup after each successful
	// daily computation.  Values represent the most recently completed rollup
	// day.  Series are absent until the first rollup run after process start.
	// -----------------------------------------------------------------------

	TargetLastBreachCount = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_breach_count_last",
			Help: "Threshold-breach events in the last completed rollup day",
		},
		[]string{"target_id"},
	)
	TargetLastBreachSeconds = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_breach_seconds_last",
			Help: "Total seconds above threshold in the last completed rollup day",
		},
		[]string{"target_id"},
	)
	TargetLastIncidentCount = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_incident_count_last",
			Help: "Number of DOWN or FLICKERING incidents in the last completed rollup day",
		},
		[]string{"target_id"},
	)
	TargetLastInstabilityScore = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_instability_score_last",
			Help: "Composite instability score [0,1] from the last completed rollup day",
		},
		[]string{"target_id"},
	)
	// TargetAvailBaselineDeltaPct and TargetAvailPrevDayDeltaPct expose the
	// comparison and baseline deltas defined in the analytics spec (§15 and §16).
	// They are populated by a future rollup enhancement that adds baseline
	// queries; until then the series are absent from scrapes.
	TargetAvailBaselineDeltaPct = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_avail_baseline_delta_pct",
			Help: "Availability delta vs 30-day rolling baseline in percentage points",
		},
		[]string{"target_id"},
	)
	TargetAvailPrevDayDeltaPct = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "pinger_target_avail_prev_day_delta_pct",
			Help: "Availability delta vs the equivalent previous day in percentage points",
		},
		[]string{"target_id"},
	)
)

// MustRegister registers all metrics with the default Prometheus registry.
// It is safe to call more than once: subsequent calls are no-ops.
func MustRegister() {
	registerOnce.Do(func() {
		prometheus.MustRegister(
			RollupRunsTotal,
			RollupTargetFailuresTotal,
			RollupLastRunUnix,
			RollupLastRunTargets,
			RollupLastRunFailures,
			RollupLastRunFailureRatio,
			RollupLastRunSuccessful,
			DatabaseSizeBytes,
			PingHistorySizeBytes,
			PingHistoryLargestPartitionBytes,
			PingHistoryOldestSampleUnix,
			PingHistoryRetentionDays,
			EffectiveIntervalUpSeconds,
			EffectiveIntervalFlickeringSeconds,
			EffectiveIntervalDownMinSeconds,
			EffectiveIntervalDownMaxSeconds,
			EstimatedBusyWorkers,
			AdaptiveHeadroomRatio,
			AdaptiveAtCeiling,
			EffectiveRetentionDays,
			AppDataBudgetBytes,
			PingHistoryBudgetBytes,
			ProjectedPingHistoryBytes,
			RetentionBudgetRatio,
			RetentionAtFloor,
			PingHistoryNonHistoryBytes,
			PingHistoryWritePaused,
			PingHistorySamplesDroppedTotal,
			ThresholdVersionIntegrityErrorsTotal,
			PartitionCompactionsTotal,
			PartitionCompactionFailuresTotal,
			PartitionCompactionsBlocked,
			LogsPurgedTotal,
			LogsPurgeLagRows,
			ICMPInfraErrorsTotal,
			ICMPNativeActive,
			HostTotalRAMBytes,
			HostAvailableRAMBytes,
			HostTotalDiskBytes,
			HostFreeDiskBytes,
			HostCPUCount,
			ResourceEnabled,
			ResourceAppDataBudgetBytes,
			ResourceRAMBudgetBytes,
			ResourceGomemlimitBytes,
			ResourceEffectiveWorkers,
			ResourceEffectiveBurst,
			ResourceGomaxprocs,
			ResourceDBMaxConns,
			ResourceShedding,
			ResourceMinViableBreached,
			WebSocketDroppedMessagesTotal,
			SweepDuration,
			ProbeIntervalSeconds,
			OverdueTargets,
			TransitionLatencySeconds,
			ProbeAttemptsTotal,
			ProbeOutcomesTotal,
			TargetRTT,
			TargetLoss,
			TargetJitter,
			TargetStatus,
			TargetQuality,
			TargetLastCheckUnix,
			TargetNextCheckUnix,
			TargetNoData,
			ProbeNoDataTotal,
			ActiveTargets,
			TargetLastBreachCount,
			TargetLastBreachSeconds,
			TargetLastIncidentCount,
			TargetLastInstabilityScore,
			TargetAvailBaselineDeltaPct,
			TargetAvailPrevDayDeltaPct,
		)
	})
}

// DeleteTargetMetrics removes all Prometheus series for the given target.
// ipLabel is the target's IP address string as it appears in the ip label.
// Returns the number of series actually deleted.
func DeleteTargetMetrics(targetIDLabel, ipLabel string) int {
	return deleteStableSeries(targetIDLabel, ipLabel)
}

// deleteStableSeries removes all stable-identity series for one target.
// Live gauges carry (target_id, ip); analytics gauges carry only target_id.
// Probe counters carry additional bounded labels; all combinations are iterated.
func deleteStableSeries(targetIDLabel, ipLabel string) int {
	deleted := 0

	// Live gauges: target_id + ip labels.
	liveGauges := []*prometheus.GaugeVec{
		TargetRTT, TargetLoss, TargetJitter, TargetStatus, TargetQuality,
		TargetLastCheckUnix, TargetNextCheckUnix, TargetNoData,
	}
	for _, g := range liveGauges {
		if g.DeleteLabelValues(targetIDLabel, ipLabel) {
			deleted++
		}
	}

	// Analytics gauges: target_id only.
	analyticsGauges := []*prometheus.GaugeVec{
		TargetLastBreachCount, TargetLastBreachSeconds,
		TargetLastIncidentCount, TargetLastInstabilityScore,
		TargetAvailBaselineDeltaPct, TargetAvailPrevDayDeltaPct,
	}
	for _, g := range analyticsGauges {
		if g.DeleteLabelValues(targetIDLabel) {
			deleted++
		}
	}

	// Probe counters carry additional bounded labels; iterate all combinations.
	for _, proto := range probeProtocols {
		if ProbeAttemptsTotal.DeleteLabelValues(targetIDLabel, proto) {
			deleted++
		}
		for _, outcome := range probeOutcomes {
			if ProbeOutcomesTotal.DeleteLabelValues(targetIDLabel, proto, outcome) {
				deleted++
			}
		}
	}

	return deleted
}
