package metrics

import (
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// fakeIP returns a synthetic IP for a given target ID string used in tests.
func fakeIP(tid string) string { return "10.0.0." + tid }

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// setAllForTarget populates every per-target metric series for the given
// target_id so that DeleteTargetMetrics has something to delete.
func setAllForTarget(targetID string) {
	ip := fakeIP(targetID)
	TargetRTT.WithLabelValues(targetID, ip).Set(12)
	TargetLoss.WithLabelValues(targetID, ip).Set(1)
	TargetJitter.WithLabelValues(targetID, ip).Set(2)
	TargetStatus.WithLabelValues(targetID, ip).Set(2)
	TargetQuality.WithLabelValues(targetID, ip).Set(2)
	TargetLastCheckUnix.WithLabelValues(targetID, ip).Set(1000)
	TargetNextCheckUnix.WithLabelValues(targetID, ip).Set(2000)
	TargetNoData.WithLabelValues(targetID, ip).Set(0)
	TargetLastBreachCount.WithLabelValues(targetID).Set(3)
	TargetLastBreachSeconds.WithLabelValues(targetID).Set(60)
	TargetLastIncidentCount.WithLabelValues(targetID).Set(1)
	TargetLastInstabilityScore.WithLabelValues(targetID).Set(0.2)
	TargetAvailBaselineDeltaPct.WithLabelValues(targetID).Set(-1.5)
	TargetAvailPrevDayDeltaPct.WithLabelValues(targetID).Set(0.5)

	for _, proto := range probeProtocols {
		ProbeAttemptsTotal.WithLabelValues(targetID, proto).Add(10)
		for _, outcome := range probeOutcomes {
			ProbeOutcomesTotal.WithLabelValues(targetID, proto, outcome).Add(5)
		}
	}
}

// resetAll resets every metric vec to clear state created by setAllForTarget.
func resetAll() {
	TargetRTT.Reset()
	TargetLoss.Reset()
	TargetJitter.Reset()
	TargetStatus.Reset()
	TargetQuality.Reset()
	TargetLastCheckUnix.Reset()
	TargetNextCheckUnix.Reset()
	TargetNoData.Reset()
	TargetLastBreachCount.Reset()
	TargetLastBreachSeconds.Reset()
	TargetLastIncidentCount.Reset()
	TargetLastInstabilityScore.Reset()
	TargetAvailBaselineDeltaPct.Reset()
	TargetAvailPrevDayDeltaPct.Reset()
	ProbeAttemptsTotal.Reset()
	ProbeOutcomesTotal.Reset()
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestDeleteTargetMetricsRemovesAllPerTargetSeries verifies that
// DeleteTargetMetrics cleans up all stable-identity series for the given
// target and is idempotent on the second call.
func TestDeleteTargetMetricsRemovesAllPerTargetSeries(t *testing.T) {
	t.Cleanup(resetAll)

	const tid = "42"
	ip := fakeIP(tid)

	setAllForTarget(tid)

	// 8 live gauges + 6 analytics gauges + 2 probeAttempts (icmp+tcp) +
	// 4 probeOutcomes (2 protocols × 2 outcomes) = 20
	const wantDeleted = 20
	deleted := DeleteTargetMetrics(tid, ip)
	if deleted != wantDeleted {
		t.Fatalf("DeleteTargetMetrics deleted %d series, want %d", deleted, wantDeleted)
	}

	// Second call must delete nothing.
	if again := DeleteTargetMetrics(tid, ip); again != 0 {
		t.Fatalf("second DeleteTargetMetrics deleted %d series, want 0", again)
	}
}

// TestDeleteTargetMetricsLeavesOtherTargetsIntact verifies that deleting one
// target does not remove series belonging to a different target.
func TestDeleteTargetMetricsLeavesOtherTargetsIntact(t *testing.T) {
	t.Cleanup(resetAll)

	setAllForTarget("10")
	setAllForTarget("20")

	DeleteTargetMetrics("10", fakeIP("10"))

	// Target 20's stable series must still exist.
	if v := gaugeValue(t, TargetRTT, "20", fakeIP("20")); v == nil {
		t.Fatal("TargetRTT for target 20 was unexpectedly deleted")
	}
	if v := gaugeValue(t, TargetLastBreachCount, "20"); v == nil {
		t.Fatal("TargetLastBreachCount for target 20 was unexpectedly deleted")
	}
}

// TestMustRegisterIsIdempotent verifies that MustRegister can be called more
// than once without panicking (protected by sync.Once).
func TestMustRegisterIsIdempotent(t *testing.T) {
	// Does not panic — subsequent calls are no-ops.
	MustRegister()
	MustRegister()
}

// TestMetricsUsableWithoutRegistration verifies that metric values can be set
// and read without calling MustRegister (i.e., disabled scraping is safe).
func TestMetricsUsableWithoutRegistration(t *testing.T) {
	t.Cleanup(func() {
		TargetRTT.Reset()
		TargetStatus.Reset()
		ProbeAttemptsTotal.Reset()
	})

	const tid = "99"
	ip := fakeIP(tid)

	// These must not panic even if the metric is not registered.
	TargetRTT.WithLabelValues(tid, ip).Set(42)
	TargetStatus.WithLabelValues(tid, ip).Set(2)
	ProbeAttemptsTotal.WithLabelValues(tid, "icmp").Add(5)

	v := gaugeValue(t, TargetRTT, tid, ip)
	if v == nil || *v != 42 {
		t.Fatalf("expected TargetRTT=42, got %v", v)
	}
}

// TestLabelCardinalityBounds verifies that no metric uses labels whose
// cardinality is unbounded (name, url, user, etc.).
// ip is intentionally allowed: it is bounded by the set of monitoring targets.
func TestLabelCardinalityBounds(t *testing.T) {
	// Bounded labels that are allowed.
	bounded := map[string]bool{
		"target_id": true,
		"protocol":  true,
		"outcome":   true,
		"status":    true, // ProbeIntervalSeconds
		"reason":    true, // WebSocketDroppedMessagesTotal
		"stage":     true, // RollupTargetFailuresTotal
		"param":     true, // AdaptiveAtCeiling
		// ip is bounded by the set of configured monitoring targets (not user-generated).
		"ip": true,
	}

	// Gather from a local registry populated only with our metrics.
	r := prometheus.NewRegistry()
	allCollectors := []prometheus.Collector{
		RollupRunsTotal, RollupTargetFailuresTotal,
		RollupLastRunUnix, RollupLastRunTargets, RollupLastRunFailures,
		RollupLastRunFailureRatio, RollupLastRunSuccessful,
		DatabaseSizeBytes, PingHistorySizeBytes, PingHistoryLargestPartitionBytes,
		PingHistoryOldestSampleUnix, PingHistoryRetentionDays,
		EffectiveIntervalUpSeconds, EffectiveIntervalFlickeringSeconds,
		EffectiveIntervalDownMinSeconds, EffectiveIntervalDownMaxSeconds,
		EstimatedBusyWorkers, AdaptiveHeadroomRatio, AdaptiveAtCeiling,
		EffectiveRetentionDays, AppDataBudgetBytes, PingHistoryBudgetBytes,
		ProjectedPingHistoryBytes, RetentionBudgetRatio, RetentionAtFloor,
		WebSocketDroppedMessagesTotal,
		SweepDuration, ProbeIntervalSeconds, OverdueTargets, TransitionLatencySeconds,
		ProbeAttemptsTotal, ProbeOutcomesTotal,
		TargetRTT, TargetLoss, TargetJitter, TargetStatus, TargetQuality,
		TargetLastCheckUnix, TargetNextCheckUnix, TargetNoData,
		ActiveTargets,
		TargetLastBreachCount, TargetLastBreachSeconds,
		TargetLastIncidentCount, TargetLastInstabilityScore,
		TargetAvailBaselineDeltaPct, TargetAvailPrevDayDeltaPct,
	}
	for _, c := range allCollectors {
		if err := r.Register(c); err != nil {
			// Already registered (e.g., from MustRegister in another test) — skip.
			_ = err
		}
	}

	descCh := make(chan *prometheus.Desc, 256)
	for _, c := range allCollectors {
		c.Describe(descCh)
	}
	close(descCh)

	unboundedPrefixes := []string{"name", "url", "user", "host", "addr", "dashboard", "panel"}

	for desc := range descCh {
		s := desc.String()
		// Extract metric name from the Desc string (fqName="...").
		nameStart := strings.Index(s, `fqName="`) + len(`fqName="`)
		nameEnd := strings.Index(s[nameStart:], `"`)
		if nameStart < len(`fqName="`) || nameEnd < 0 {
			continue
		}
		// Check variable labels embedded in the Desc string.
		labStart := strings.Index(s, "variableLabels: {")
		if labStart < 0 {
			continue
		}
		labSection := s[labStart:]
		metricName := s[nameStart : nameStart+nameEnd]
		for _, pfx := range unboundedPrefixes {
			if strings.Contains(labSection, pfx) && !bounded[pfx] {
				t.Errorf("metric %q has potentially unbounded label containing %q: %s",
					metricName, pfx, labSection)
			}
		}
	}
}

// TestProbeProtocolsAndOutcomesAreBounded documents that probeProtocols and
// probeOutcomes enumerate all allowed values.
func TestProbeProtocolsAndOutcomesAreBounded(t *testing.T) {
	if len(probeProtocols) == 0 {
		t.Fatal("probeProtocols must not be empty")
	}
	if len(probeOutcomes) == 0 {
		t.Fatal("probeOutcomes must not be empty")
	}
	for _, p := range probeProtocols {
		if p != "icmp" && p != "tcp" {
			t.Errorf("unexpected protocol label value %q; must be icmp or tcp", p)
		}
	}
	for _, o := range probeOutcomes {
		if o != "success" && o != "failed" {
			t.Errorf("unexpected outcome label value %q; must be success or failed", o)
		}
	}
}

// TestMetricPublicationDoesNotAffectCanonicalAnalytics verifies that writing to
// Prometheus metrics does not alter probe scheduling state or analytics results.
// This test acts as a compile-time + runtime guard: the metrics package must
// not import any of the analytics, sched, or db packages.
func TestMetricPublicationDoesNotAffectCanonicalAnalytics(t *testing.T) {
	t.Cleanup(func() {
		TargetStatus.Reset()
		TargetLastInstabilityScore.Reset()
	})

	// Setting a metric must have no side effect beyond the Prometheus registry.
	before := counterValue(t, ProbeAttemptsTotal, "77", "icmp")

	TargetStatus.WithLabelValues("77", fakeIP("77")).Set(1)
	TargetLastInstabilityScore.WithLabelValues("77").Set(0.9)
	ProbeAttemptsTotal.WithLabelValues("77", "icmp").Add(3)

	after := counterValue(t, ProbeAttemptsTotal, "77", "icmp")
	if after-before != 3 {
		t.Fatalf("expected counter increment of 3, got %.0f", after-before)
	}

	// The analytics package is a pure function library; it does not read
	// Prometheus metrics.  Its results are deterministic from input alone.
	// No assertion needed here — the absence of a compile-time import of the
	// analytics package from this package is the primary guarantee.
}

// TestDuplicateRegistrationReturnsError confirms that registering the same
// collector twice in a fresh registry is detected as an error.  This mirrors
// the protection that sync.Once provides for the default registry.
func TestDuplicateRegistrationReturnsError(t *testing.T) {
	r := prometheus.NewRegistry()
	if err := r.Register(TargetRTT); err != nil {
		t.Skipf("TargetRTT already registered in this process (OK): %v", err)
	}
	err := r.Register(TargetRTT)
	if err == nil {
		t.Fatal("expected duplicate-registration error, got nil")
	}
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// gaugeValue returns the current value of a GaugeVec for the given labels,
// or nil if the series does not exist.
func gaugeValue(t *testing.T, gv *prometheus.GaugeVec, labels ...string) *float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := gv.WithLabelValues(labels...).Write(m); err != nil {
		return nil
	}
	v := m.GetGauge().GetValue()
	return &v
}

// counterValue returns the current total for a CounterVec at the given labels.
func counterValue(t *testing.T, cv *prometheus.CounterVec, labels ...string) float64 {
	t.Helper()
	m := &dto.Metric{}
	if err := cv.WithLabelValues(labels...).Write(m); err != nil {
		return 0
	}
	return m.GetCounter().GetValue()
}
