package hostnet

import (
	"testing"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/sched"
)

func newTestMonitor(threshold int) *Monitor {
	return &Monitor{
		cfg:    config.HostNetworkConfig{FailureStreakThreshold: threshold},
		status: Status{Reason: ReasonNormal},
	}
}

// TestPushGatewayUnreachableEventuallyHardDowns is a regression test for the
// bug where a DetectGateway failure (e.g. Windows error 1168/ERROR_NOT_FOUND
// — "no matching route" — which is exactly what happens while the network
// adapter is disconnected) was silently skipped instead of being fed into
// the gateway's TargetState, leaving GatewayStatus frozen at its last "UP"
// reading for the entire outage. pushGatewayUnreachable must push real
// failure evidence so the same hard-DOWN detection any device gets applies.
func TestPushGatewayUnreachableEventuallyHardDowns(t *testing.T) {
	m := &Monitor{}
	m.gatewayState = sched.NewTargetState(0, "10.0.0.1", domain.StatusUp, domain.QualityGood, sched.Thresholds{
		WindowSize:                   10,
		SuccessPct:                   80,
		LossPct:                      20,
		StreakUpToFlick:              3,
		DownAfterConsecutiveFailures: 3,
	})

	var status string
	for i := 0; i < 3; i++ {
		status, _ = m.pushGatewayUnreachable()
	}

	if status != domain.StatusDown {
		t.Fatalf("status after 3 consecutive DetectGateway failures = %s, want %s (hard-DOWN path)", status, domain.StatusDown)
	}
}

// TestClassifyReasonPrefersGatewayOverUnconfirmedMassiveOutage is a
// regression test for the race where a real gateway outage briefly (in
// practice, for however long the gateway's own slower poll interval takes to
// accumulate its hard-DOWN hysteresis) reported as "massive outage" instead
// of "gateway unreachable": every device reads DOWN before the gateway's own
// (slower-polled) TargetState has confirmed anything at all. Only a
// *confirmed-Up* gateway should let "every device is down" read as a genuine
// downstream outage.
func TestClassifyReasonPrefersGatewayOverUnconfirmedMassiveOutage(t *testing.T) {
	cases := []struct {
		name          string
		gatewayDown   bool
		gatewayStatus string
		down, total   int
		want          Reason
	}{
		{"gateway confirmed down", true, domain.StatusDown, 5, 5, ReasonGateway},
		{"gateway unknown, all devices down", false, domain.StatusUnknown, 5, 5, ReasonGateway},
		{"gateway flickering, all devices down", false, domain.StatusFlickering, 5, 5, ReasonGateway},
		{"gateway confirmed up, all devices down -> genuine outage", false, domain.StatusUp, 5, 5, ReasonMassiveOutage},
		{"gateway confirmed up, some devices down -> normal", false, domain.StatusUp, 2, 5, ReasonNormal},
		{"no devices at all -> normal", false, domain.StatusUp, 0, 0, ReasonNormal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyReason(c.gatewayDown, false, c.gatewayStatus, c.down, c.total)
			if got != c.want {
				t.Fatalf("classifyReason(gatewayDown=%v, gatewayStatus=%s, down=%d, total=%d) = %s, want %s",
					c.gatewayDown, c.gatewayStatus, c.down, c.total, got, c.want)
			}
		})
	}
}

// tr builds a tickResult for tests, matching a "gateway up, domain not
// checked" baseline unless the candidate itself implies otherwise — callers
// needing specific gateway/domain statuses build a tickResult literal directly.
func tr(candidate Reason, gatewayIP, domainName string, down, total int) tickResult {
	gatewayStatus := domain.StatusUp
	if candidate == ReasonGateway {
		gatewayStatus = domain.StatusDown
	}
	domainStatus := domain.StatusUnknown
	if candidate == ReasonDomain {
		domainStatus = domain.StatusDown
	} else if domainName != "" {
		domainStatus = domain.StatusUp
	}
	return tickResult{
		candidate:     candidate,
		gatewayIP:     gatewayIP,
		gatewayStatus: gatewayStatus,
		domainJoined:  domainName != "",
		domainName:    domainName,
		domainChecked: domainName != "",
		domainStatus:  domainStatus,
		down:          down,
		total:         total,
	}
}

func TestCommitRequiresConsecutiveAgreement(t *testing.T) {
	m := newTestMonitor(3)

	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonNormal {
		t.Fatalf("after 1st candidate: reason = %s, want still %s (below threshold)", got, ReasonNormal)
	}

	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonNormal {
		t.Fatalf("after 2nd candidate: reason = %s, want still %s (below threshold)", got, ReasonNormal)
	}

	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonGateway {
		t.Fatalf("after 3rd candidate: reason = %s, want %s (threshold met)", got, ReasonGateway)
	}
}

func TestCommitFlappingCandidateNeverCommits(t *testing.T) {
	m := newTestMonitor(3)

	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	m.commit(tr(ReasonDomain, "10.0.0.1", "corp.local", 0, 5))
	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))

	if got := m.HostNetworkStatus().Reason; got != ReasonNormal {
		t.Fatalf("reason = %s, want %s (streak kept resetting, never reached threshold)", got, ReasonNormal)
	}
}

func TestCommitClearingIsSymmetric(t *testing.T) {
	m := newTestMonitor(2)

	// Raise to gateway.
	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	m.commit(tr(ReasonGateway, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonGateway {
		t.Fatalf("reason = %s, want %s after raising", got, ReasonGateway)
	}

	// A single normal candidate should not immediately clear it.
	m.commit(tr(ReasonNormal, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonGateway {
		t.Fatalf("reason = %s, want still %s (clearing needs the same streak)", got, ReasonGateway)
	}

	// A second consecutive normal candidate clears it.
	m.commit(tr(ReasonNormal, "10.0.0.1", "", 0, 5))
	if got := m.HostNetworkStatus().Reason; got != ReasonNormal {
		t.Fatalf("reason = %s, want %s after clearing streak met", got, ReasonNormal)
	}
}

func TestCommitRefreshesDetailsEvenWithoutTransition(t *testing.T) {
	m := newTestMonitor(5) // high threshold: candidate never actually commits as "normal" transition

	before := m.HostNetworkStatus().CheckedAt
	m.commit(tr(ReasonNormal, "10.0.0.1", "", 3, 10))
	status := m.HostNetworkStatus()

	if status.Reason != ReasonNormal {
		t.Fatalf("reason = %s, want unchanged %s", status.Reason, ReasonNormal)
	}
	if status.Affected != 3 || status.Total != 10 {
		t.Fatalf("affected=%d total=%d, want 3/10 (must refresh even without a reason transition)", status.Affected, status.Total)
	}
	if !status.CheckedAt.After(before) {
		t.Fatalf("CheckedAt did not advance — snapshot endpoint would show stale data forever while state stays normal")
	}
}

func TestCommitMassiveOutagePropagatesCounts(t *testing.T) {
	m := newTestMonitor(1)

	m.commit(tr(ReasonMassiveOutage, "10.0.0.1", "", 7, 7))

	status := m.HostNetworkStatus()
	if status.Reason != ReasonMassiveOutage {
		t.Fatalf("reason = %s, want %s", status.Reason, ReasonMassiveOutage)
	}
	if status.Affected != 7 || status.Total != 7 {
		t.Fatalf("affected=%d total=%d, want 7/7", status.Affected, status.Total)
	}
}

// TestCommitGranularFieldsRefreshWithoutHysteresis verifies GatewayStatus
// (unlike Reason) updates immediately on the very first tick, unblocked by
// the streak threshold — the live per-check indicators must not lag behind
// the debounced banner.
func TestCommitGranularFieldsRefreshWithoutHysteresis(t *testing.T) {
	m := newTestMonitor(5) // high threshold — Reason itself won't move to "gateway" yet

	m.commit(tickResult{
		candidate:     ReasonGateway,
		gatewayIP:     "10.0.0.1",
		gatewayStatus: domain.StatusDown,
		down:          0,
		total:         5,
	})

	status := m.HostNetworkStatus()
	if status.Reason != ReasonNormal {
		t.Fatalf("reason = %s, want still %s (below hysteresis threshold)", status.Reason, ReasonNormal)
	}
	if status.GatewayStatus != domain.StatusDown {
		t.Fatalf("GatewayStatus = %s, want %s — granular fields must not be hysteresis-gated", status.GatewayStatus, domain.StatusDown)
	}
}

// TestCommitDomainCheckedFalseWhenSkipped verifies the DomainChecked flag
// distinguishes "checked" from "not checked" (e.g. gateway was down, so the
// domain probe never ran) — collapsing both into one status would misreport
// an unknown domain state as a healthy one.
func TestCommitDomainCheckedFalseWhenSkipped(t *testing.T) {
	m := newTestMonitor(1)

	m.commit(tickResult{
		candidate:     ReasonGateway,
		gatewayIP:     "10.0.0.1",
		gatewayStatus: domain.StatusDown,
		domainJoined:  true,
		domainName:    "corp.local",
		domainChecked: false,           // skipped: gateway was down
		domainStatus:  domain.StatusUp, // zero-value placeholder, must not be trusted
		down:          0,
		total:         5,
	})

	status := m.HostNetworkStatus()
	if status.DomainChecked {
		t.Fatalf("DomainChecked = true, want false (check was skipped this tick)")
	}
	if !status.DomainJoined || status.DomainName != "corp.local" {
		t.Fatalf("DomainJoined/DomainName not propagated: joined=%v name=%q", status.DomainJoined, status.DomainName)
	}
}
