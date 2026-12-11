// Package hostnet detects whether the monitoring host itself has lost
// network connectivity (default gateway or, if domain-joined, its Active
// Directory domain) — as opposed to the devices it monitors genuinely being
// down. Without this, "every device is DOWN" is ambiguous: it could mean a
// real widespread outage, or it could mean the host running this process
// lost its own network path and every DOWN status it's reporting right now
// is untrustworthy.
//
// The gateway and (when applicable) domain-controller addresses are
// discovered via OS introspection (gateway_windows.go, domain_windows.go)
// but their reachability is determined by feeding probes of those addresses
// through the exact same sched.TargetState state machine — same Prober, same
// burst, same thresholds, same sliding-window hysteresis and hard-DOWN
// detection — that every real monitored device uses (see Monitor.probeSynthetic).
// They are never persisted to the DB or exposed as Devices; their computed
// Status feeds only the two live indicators and the Reason banner.
package hostnet

import (
	"context"
	"time"
)

// Reason identifies why the host-network banner is (or isn't) showing.
type Reason string

const (
	ReasonNormal        Reason = "normal"
	ReasonGateway       Reason = "gateway"
	ReasonDomain        Reason = "domain"
	ReasonMassiveOutage Reason = "massive_outage"
)

// Status is the current host-network state, refreshed every tick (not just
// on Reason transitions — see Monitor.commit) and exposed via the snapshot
// endpoint and WebSocket broadcast. Reason itself is hysteresis-gated (see
// Monitor) so the banner it drives doesn't flap; GatewayStatus/DomainStatus
// reflect the latest tick's sched.TargetState.Status and power the
// always-live per-check indicators.
type Status struct {
	// Active is false when the monitor never runs at all (disabled in
	// config, or unsupported on this OS) — distinct from a confirmed
	// ReasonNormal, which means the monitor ran and found nothing wrong.
	Active    bool   `json:"active"`
	Reason    Reason `json:"reason"`
	GatewayIP string `json:"gatewayIp,omitempty"`
	// GatewayStatus mirrors domain.StatusUp/StatusFlickering/StatusDown/
	// StatusUnknown — the same vocabulary a real device's status uses. Only
	// meaningful when Active.
	GatewayStatus string `json:"gatewayStatus"`
	// DomainJoined is false on a workgroup-joined host — there is no domain
	// controller to check in that case.
	DomainJoined bool   `json:"domainJoined"`
	DomainName   string `json:"domainName,omitempty"`
	// DomainChecked is true only when a domain-controller address has
	// actually been resolved and probed at least once — false on a
	// workgroup host, when domain_check_enabled is off, or when the check
	// was skipped because the gateway itself was already unreachable (see
	// Monitor.tick). DomainStatus is only meaningful when DomainChecked.
	DomainChecked bool   `json:"domainChecked"`
	DomainStatus  string `json:"domainStatus"`
	// DomainControllerIP is the resolved DC address, only set once DomainChecked
	// is true. Used (alongside GatewayIP) by the scheduler to exempt devices
	// configured at the same address from the probe freeze — see
	// Monitor.IsMonitoredIP.
	DomainControllerIP string    `json:"domainControllerIp,omitempty"`
	Affected           int       `json:"affectedDeviceCount"`
	Total              int       `json:"totalDeviceCount"`
	CheckedAt          time.Time `json:"checkedAt"`
}

// JoinInfo reports whether this host is joined to an Active Directory domain
// (as opposed to a workgroup) and, if so, the domain's name. Declared here
// (not in domain_windows.go) so it's a known type on every GOOS, including
// the !windows stub in hostnet_other.go.
type JoinInfo struct {
	Joined     bool
	DomainName string
}

// DeviceCounts is the read-only view the monitor needs from the scheduler to
// evaluate the "all devices down" candidate. Defined here (not imported from
// sched) so hostnet has no dependency on sched for this interface —
// *sched.Scheduler satisfies it structurally. (Monitor itself does import
// sched directly, to reuse TargetState/Thresholds/ProbeResult.)
type DeviceCounts interface {
	// NonLoopbackDeviceCounts returns how many non-loopback monitored
	// devices are currently DOWN, and how many non-loopback devices exist
	// in total.
	NonLoopbackDeviceCounts() (down, total int)
}

// HistoryWriter persists a gateway/domain-controller status transition.
// Defined here (not imported from db) so hostnet has no dependency on the db
// package — *db.Store satisfies it structurally. Only called on an actual
// status change, never on every tick (see Monitor.tick).
type HistoryWriter interface {
	InsertHostNetworkHistory(ctx context.Context, kind, ip string, domainName *string, oldStatus, newStatus string) error
}
