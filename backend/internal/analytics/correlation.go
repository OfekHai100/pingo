package analytics

import (
	"math"
	"strings"
	"time"
)

const (
	// CorrelationLookbackDefault is the default lookback window before an
	// incident start when the caller does not specify one.
	CorrelationLookbackDefault = 30 * time.Minute

	// temporalCloseWindow is the maximum gap between two incident starts for
	// them to be considered "nearly simultaneous".
	temporalCloseWindow = 5 * time.Minute
)

// CorrelationKind classifies the type of correlation evidence.
type CorrelationKind string

const (
	// KindTemporal: incidents started within temporalCloseWindow of each other.
	KindTemporal CorrelationKind = "temporal"
	// KindPanel: both devices belong to the same panel (visible context only).
	KindPanel CorrelationKind = "panel"
	// KindDashboard: same dashboard, different panels (visible context only).
	KindDashboard CorrelationKind = "dashboard"
	// KindSubnet: same /24 or /16 subnet.
	KindSubnet CorrelationKind = "subnet"
	// KindRoute: shared intermediate hops in traceroute data.
	KindRoute CorrelationKind = "route"
	// KindConfigChange: a visible configuration change just before the incident.
	KindConfigChange CorrelationKind = "config_change"
	// KindOneBefore: the sample immediately before the incident showed degradation.
	KindOneBefore CorrelationKind = "one_before"
)

// CorrelationEvidence is one piece of evidence linking an incident to a
// possible shared cause.  Description never contains raw device names, user
// identifiers, or dashboard names from contexts the caller cannot see.
type CorrelationEvidence struct {
	Kind        CorrelationKind
	Description string
	// Weight is this evidence piece's contribution to the aggregate confidence,
	// in [0, 1].
	Weight float64
}

// CorrelationResult holds all evidence for one incident's correlation analysis.
// Confidence is in [0, 1].  This type never asserts a confirmed root cause;
// presenting it as such would violate the design contract.
type CorrelationResult struct {
	// RelatedTargetIDs lists visible peers that share evidence with this incident.
	RelatedTargetIDs []int64
	Evidence         []CorrelationEvidence
	// Confidence is the aggregate weight, clamped to [0, 1].
	Confidence float64
}

// IncidentContext provides the device and network metadata needed to correlate
// one incident.
type IncidentContext struct {
	TargetID int64

	// SubnetPrefix is the first three octets of the device's IP, e.g. "10.0.1".
	// Empty string disables subnet correlation.
	SubnetPrefix string

	// PanelID and DashboardID are 0 when unknown.
	PanelID     int64
	DashboardID int64

	// RouteHops lists the intermediate IP hops from the last traceroute.
	// Empty slice disables route correlation.
	RouteHops []string

	// OneBeforeStatus is the status of the sample immediately before the incident
	// (from the "one_before" field on the device snapshot).  A value of
	// "FLICKERING" or "DEGRADED" adds soft evidence that degradation was building.
	OneBeforeStatus string
}

// PeerContext is another target's incident, provided by the caller for
// temporal/spatial correlation.
type PeerContext struct {
	TargetID      int64
	IncidentStart time.Time
	SubnetPrefix  string
	PanelID       int64
	DashboardID   int64
	RouteHops     []string
	// IsVisible must be false when the calling user's permission set does not
	// include this peer.  Hidden peers contribute only redacted evidence.
	IsVisible bool
}

// ConfigChangeEvent is a recorded configuration event that may have preceded
// the incident.
type ConfigChangeEvent struct {
	OccurredAt time.Time
	// Description is only populated when IsVisible is true.
	Description string
	// IsVisible must be false when the change was in a dashboard, panel, or
	// device the caller cannot see.  Hidden events are fully excluded from
	// evidence — they must not appear even in redacted form.
	IsVisible bool
}

// CorrelateIncident analyses a set of peers and configuration-change events
// and returns correlation evidence for the given incident.
//
// lookback bounds how far before incidentStart to search for correlated events.
// Pass 0 to use CorrelationLookbackDefault.
//
// Peers with IsVisible=false produce redacted evidence descriptions.
// ConfigChangeEvents with IsVisible=false are completely excluded.
func CorrelateIncident(
	ctx IncidentContext,
	incidentStart time.Time,
	peers []PeerContext,
	configChanges []ConfigChangeEvent,
	lookback time.Duration,
) CorrelationResult {
	if lookback <= 0 {
		lookback = CorrelationLookbackDefault
	}
	windowStart := incidentStart.Add(-lookback)

	var evidence []CorrelationEvidence
	visible := make(map[int64]bool)

	for _, peer := range peers {
		if peer.TargetID == ctx.TargetID {
			continue
		}
		// Restrict to peers that started within the lookback window and no more
		// than temporalCloseWindow after the current incident.
		if peer.IncidentStart.Before(windowStart) ||
			peer.IncidentStart.After(incidentStart.Add(temporalCloseWindow)) {
			continue
		}

		diff := absDuration(incidentStart.Sub(peer.IncidentStart))

		// ── Temporal evidence ────────────────────────────────────────────────
		if diff <= temporalCloseWindow {
			w := temporalWeight(diff)
			desc := "concurrent incident detected within bounded lookback window"
			if !peer.IsVisible {
				desc = "concurrent incident on a device in the same network segment (peer details hidden)"
			}
			evidence = append(evidence, CorrelationEvidence{
				Kind: KindTemporal, Description: desc, Weight: w,
			})
			if peer.IsVisible {
				visible[peer.TargetID] = true
			}
		}

		// ── Panel evidence ───────────────────────────────────────────────────
		if ctx.PanelID != 0 && peer.PanelID == ctx.PanelID && peer.IsVisible {
			evidence = append(evidence, CorrelationEvidence{
				Kind:        KindPanel,
				Description: "concurrent incident on a device in the same panel",
				Weight:      0.30,
			})
			visible[peer.TargetID] = true
		}

		// ── Dashboard evidence (only when not already same panel) ─────────────
		if ctx.DashboardID != 0 && peer.DashboardID == ctx.DashboardID && peer.IsVisible &&
			(ctx.PanelID == 0 || peer.PanelID != ctx.PanelID) {
			evidence = append(evidence, CorrelationEvidence{
				Kind:        KindDashboard,
				Description: "concurrent incident on a device in the same dashboard",
				Weight:      0.20,
			})
			visible[peer.TargetID] = true
		}

		// ── Subnet evidence ──────────────────────────────────────────────────
		if ctx.SubnetPrefix != "" && peer.SubnetPrefix != "" {
			switch {
			case ctx.SubnetPrefix == peer.SubnetPrefix:
				desc := "concurrent incident on a device in the same /24 subnet"
				if !peer.IsVisible {
					desc = "concurrent incident in the same /24 subnet (peer details hidden)"
				}
				evidence = append(evidence, CorrelationEvidence{
					Kind: KindSubnet, Description: desc, Weight: 0.20,
				})
				if peer.IsVisible {
					visible[peer.TargetID] = true
				}
			case sameSlash16(ctx.SubnetPrefix, peer.SubnetPrefix):
				desc := "concurrent incident on a device in the same /16 network"
				if !peer.IsVisible {
					desc = "concurrent incident in the same /16 network (peer details hidden)"
				}
				evidence = append(evidence, CorrelationEvidence{
					Kind: KindSubnet, Description: desc, Weight: 0.10,
				})
			}
		}

		// ── Route evidence ───────────────────────────────────────────────────
		if peer.IsVisible {
			if n := sharedHops(ctx.RouteHops, peer.RouteHops); n > 0 {
				w := math.Min(float64(n)*0.15, 0.45)
				evidence = append(evidence, CorrelationEvidence{
					Kind:        KindRoute,
					Description: "concurrent incident on a device sharing intermediate route hops",
					Weight:      w,
				})
				visible[peer.TargetID] = true
			}
		}
	}

	// ── Configuration-change evidence ────────────────────────────────────────
	// Hidden config-change events are fully excluded per design contract.
	for _, cc := range configChanges {
		if !cc.IsVisible {
			continue
		}
		if cc.OccurredAt.Before(windowStart) || cc.OccurredAt.After(incidentStart) {
			continue
		}
		age := incidentStart.Sub(cc.OccurredAt).Seconds()
		windowSecs := lookback.Seconds()
		w := 0.20 * math.Max(1.0-age/windowSecs, 0)
		if w > 0 {
			evidence = append(evidence, CorrelationEvidence{
				Kind:        KindConfigChange,
				Description: cc.Description,
				Weight:      w,
			})
		}
	}

	// ── One-before evidence ───────────────────────────────────────────────────
	// A FLICKERING sample just before the incident suggests degradation was
	// building.  This is a soft signal with a fixed small weight.
	if ctx.OneBeforeStatus == "FLICKERING" || ctx.OneBeforeStatus == "DEGRADED" {
		evidence = append(evidence, CorrelationEvidence{
			Kind:        KindOneBefore,
			Description: "sample immediately preceding incident showed degraded status",
			Weight:      0.10,
		})
	}

	// Aggregate confidence = sum of weights, clamped to [0, 1].
	var confidence float64
	for _, ev := range evidence {
		confidence += ev.Weight
	}
	confidence = clamp01(confidence)

	relatedIDs := make([]int64, 0, len(visible))
	for id := range visible {
		relatedIDs = append(relatedIDs, id)
	}

	return CorrelationResult{
		RelatedTargetIDs: relatedIDs,
		Evidence:         evidence,
		Confidence:       confidence,
	}
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// temporalWeight returns a confidence weight that decays linearly from 0.40
// (simultaneous) to 0.10 (at temporalCloseWindow).
func temporalWeight(diff time.Duration) float64 {
	frac := 1.0 - diff.Seconds()/temporalCloseWindow.Seconds()
	return 0.10 + 0.30*math.Max(frac, 0)
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// sameSlash16 returns true when two "a.b.c" subnet prefixes share the same
// first two octets (i.e., they belong to the same /16).
func sameSlash16(a, b string) bool {
	ai := strings.LastIndex(a, ".")
	bi := strings.LastIndex(b, ".")
	if ai <= 0 || bi <= 0 {
		return false
	}
	return a[:ai] == b[:bi]
}

// sharedHops returns the number of intermediate hop IPs common to both
// traceroute paths.  Empty or "*" hops are ignored.
func sharedHops(a, b []string) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	set := make(map[string]bool, len(a))
	for _, h := range a {
		if h != "" && h != "*" {
			set[h] = true
		}
	}
	n := 0
	for _, h := range b {
		if set[h] {
			n++
		}
	}
	return n
}
