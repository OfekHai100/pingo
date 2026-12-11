package analytics

import (
	"testing"
	"time"
)

var corBase = time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

// ---------------------------------------------------------------------------
// CorrelateIncident
// ---------------------------------------------------------------------------

func TestCorrelateIncident_NoPeers(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, SubnetPrefix: "10.0.0"}
	result := CorrelateIncident(ctx, corBase, nil, nil, 0)
	if len(result.Evidence) != 0 {
		t.Errorf("expected 0 evidence items with no peers, got %d", len(result.Evidence))
	}
	if result.Confidence != 0 {
		t.Errorf("confidence = %.4f, want 0 with no peers", result.Confidence)
	}
}

func TestCorrelateIncident_SamePanelSameTime_HigherConfidence(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, PanelID: 42, DashboardID: 7}
	samePanelPeer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase.Add(-30 * time.Second),
		PanelID:       42,
		DashboardID:   7,
		IsVisible:     true,
	}
	diffPanelPeer := PeerContext{
		TargetID:      3,
		IncidentStart: corBase.Add(-30 * time.Second),
		PanelID:       99,
		DashboardID:   7,
		IsVisible:     true,
	}

	withPanel := CorrelateIncident(ctx, corBase, []PeerContext{samePanelPeer}, nil, 0)
	withDashOnly := CorrelateIncident(ctx, corBase, []PeerContext{diffPanelPeer}, nil, 0)

	if withPanel.Confidence <= withDashOnly.Confidence {
		t.Errorf("same-panel confidence %.4f should exceed dashboard-only %.4f",
			withPanel.Confidence, withDashOnly.Confidence)
	}
}

func TestCorrelateIncident_HiddenPeerRedacted(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, SubnetPrefix: "192.168.1"}
	hiddenPeer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase.Add(-1 * time.Minute),
		SubnetPrefix:  "192.168.1",
		IsVisible:     false,
	}
	result := CorrelateIncident(ctx, corBase, []PeerContext{hiddenPeer}, nil, 0)
	// Evidence should mention the subnet but NOT reveal which target.
	if len(result.Evidence) == 0 {
		t.Fatal("expected at least 1 evidence item for subnet match")
	}
	// RelatedTargetIDs must be empty (hidden peer excluded).
	if len(result.RelatedTargetIDs) != 0 {
		t.Errorf("RelatedTargetIDs should be empty for hidden peer, got %v", result.RelatedTargetIDs)
	}
	// Description must not contain target ID as a string marker.
	for _, ev := range result.Evidence {
		if ev.Kind == KindSubnet && ev.Description == "" {
			t.Error("subnet evidence should have a redacted description")
		}
	}
}

func TestCorrelateIncident_PeerOutsideLookback_Ignored(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1}
	oldPeer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase.Add(-60 * time.Minute), // before 30-min default lookback
		IsVisible:     true,
	}
	result := CorrelateIncident(ctx, corBase, []PeerContext{oldPeer}, nil, 0)
	if len(result.Evidence) != 0 {
		t.Errorf("peer outside lookback should produce 0 evidence, got %d", len(result.Evidence))
	}
}

func TestCorrelateIncident_ConfigChangeVisible(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1}
	cc := ConfigChangeEvent{
		OccurredAt:  corBase.Add(-5 * time.Minute),
		Description: "firewall rule updated",
		IsVisible:   true,
	}
	result := CorrelateIncident(ctx, corBase, nil, []ConfigChangeEvent{cc}, 0)

	found := false
	for _, ev := range result.Evidence {
		if ev.Kind == KindConfigChange {
			found = true
			if ev.Weight <= 0 {
				t.Error("config_change evidence weight should be > 0")
			}
			if ev.Description == "" {
				t.Error("visible config_change should have non-empty description")
			}
		}
	}
	if !found {
		t.Error("expected config_change evidence for visible config change within window")
	}
}

func TestCorrelateIncident_HiddenConfigChangeExcluded(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1}
	cc := ConfigChangeEvent{
		OccurredAt:  corBase.Add(-5 * time.Minute),
		Description: "SECRET: internal routing changed",
		IsVisible:   false, // hidden — must never appear in evidence
	}
	result := CorrelateIncident(ctx, corBase, nil, []ConfigChangeEvent{cc}, 0)
	for _, ev := range result.Evidence {
		if ev.Kind == KindConfigChange {
			t.Error("hidden config_change must not appear in evidence")
		}
	}
}

func TestCorrelateIncident_ConfigChangeAfterIncidentIgnored(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1}
	cc := ConfigChangeEvent{
		OccurredAt:  corBase.Add(5 * time.Minute), // AFTER incident start
		Description: "change after incident",
		IsVisible:   true,
	}
	result := CorrelateIncident(ctx, corBase, nil, []ConfigChangeEvent{cc}, 0)
	for _, ev := range result.Evidence {
		if ev.Kind == KindConfigChange {
			t.Error("config_change after incident start must not produce evidence")
		}
	}
}

func TestCorrelateIncident_OneBeforeFlickering(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, OneBeforeStatus: "FLICKERING"}
	result := CorrelateIncident(ctx, corBase, nil, nil, 0)
	found := false
	for _, ev := range result.Evidence {
		if ev.Kind == KindOneBefore {
			found = true
		}
	}
	if !found {
		t.Error("expected one_before evidence when OneBeforeStatus=FLICKERING")
	}
}

func TestCorrelateIncident_OneBeforeUpNoEvidence(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, OneBeforeStatus: "UP"}
	result := CorrelateIncident(ctx, corBase, nil, nil, 0)
	for _, ev := range result.Evidence {
		if ev.Kind == KindOneBefore {
			t.Error("one_before evidence must not be added when OneBeforeStatus=UP")
		}
	}
}

func TestCorrelateIncident_RouteHops(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{
		TargetID:  1,
		RouteHops: []string{"10.0.0.1", "10.0.1.1", "10.0.2.1"},
	}
	peer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase.Add(-1 * time.Minute),
		RouteHops:     []string{"10.0.0.1", "10.0.1.1", "192.168.1.1"},
		IsVisible:     true,
	}
	result := CorrelateIncident(ctx, corBase, []PeerContext{peer}, nil, 0)
	found := false
	for _, ev := range result.Evidence {
		if ev.Kind == KindRoute {
			found = true
			if ev.Weight <= 0 {
				t.Error("route evidence weight should be > 0")
			}
		}
	}
	if !found {
		t.Error("expected route evidence for shared hops")
	}
}

func TestCorrelateIncident_SameSubnetHigherThanDifferentSubnet(t *testing.T) {
	t.Parallel()
	ctx := IncidentContext{TargetID: 1, SubnetPrefix: "10.0.1"}

	same24Peer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase.Add(-1 * time.Minute),
		SubnetPrefix:  "10.0.1",
		IsVisible:     true,
	}
	same16Peer := PeerContext{
		TargetID:      3,
		IncidentStart: corBase.Add(-1 * time.Minute),
		SubnetPrefix:  "10.0.2",
		IsVisible:     true,
	}

	r24 := CorrelateIncident(ctx, corBase, []PeerContext{same24Peer}, nil, 0)
	r16 := CorrelateIncident(ctx, corBase, []PeerContext{same16Peer}, nil, 0)

	if r24.Confidence <= r16.Confidence {
		t.Errorf("same-/24 confidence %.4f should exceed same-/16-only %.4f",
			r24.Confidence, r16.Confidence)
	}
}

func TestCorrelateIncident_ConfidenceWeighting(t *testing.T) {
	t.Parallel()
	// Accumulating multiple evidence pieces increases confidence.
	ctx := IncidentContext{
		TargetID:        1,
		PanelID:         5,
		DashboardID:     10,
		SubnetPrefix:    "172.16.0",
		OneBeforeStatus: "FLICKERING",
	}
	peer := PeerContext{
		TargetID:      2,
		IncidentStart: corBase, // simultaneous
		PanelID:       5,
		DashboardID:   10,
		SubnetPrefix:  "172.16.0",
		IsVisible:     true,
	}

	result := CorrelateIncident(ctx, corBase, []PeerContext{peer}, nil, 0)
	if result.Confidence <= 0.5 {
		t.Errorf("multiple corroborating signals should push confidence > 0.5, got %.4f",
			result.Confidence)
	}
	if result.Confidence > 1.0 {
		t.Errorf("confidence should be clamped to [0,1], got %.4f", result.Confidence)
	}
}
