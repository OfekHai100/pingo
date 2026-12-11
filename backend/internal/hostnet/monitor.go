package hostnet

import (
	"context"
	"io"
	"log"
	"runtime"
	"sync"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/ping"
	"pinger/backend/internal/sched"
	"pinger/backend/internal/ws"
)

// Monitor periodically re-evaluates host-network state and broadcasts on
// reason transitions. Always non-nil from StartMonitor — even when disabled
// or unsupported on this OS — so callers (the API snapshot handler) never
// need a nil check; Status.Active reports whether it's actually running.
type Monitor struct {
	cfg        config.HostNetworkConfig
	thresholds sched.Thresholds
	burst      int
	timeoutMs  int
	hub        *ws.Hub
	counts     DeviceCounts
	prober     ping.Prober
	history    HistoryWriter

	// gatewayState/domainState are the same sched.TargetState machine every
	// real device uses (see probeSynthetic) — never persisted, never exposed
	// as a Device, only ever read for their Status.
	gatewayState *sched.TargetState
	domainState  *sched.TargetState

	statusMu sync.RWMutex
	status   Status

	pendingReason Reason
	pendingStreak int
}

// StartMonitor starts the periodic host-network checker, or returns a
// permanently-inactive Monitor when disabled in config or running on a
// non-Windows OS (the Docker/Kubernetes deployment target) — the underlying
// OS APIs (gateway_windows.go, domain_windows.go) are Windows-only. cfg is
// the full application config: hostnet reads HostNetwork for its own
// settings and Ping for the burst/timeout/thresholds every real device uses,
// so the gateway/domain-controller pseudo-targets are monitored with
// identical rigor — same Prober, same hysteresis, same hard-DOWN detection.
// history may be nil (e.g. in tests) to skip persisting transitions.
func StartMonitor(ctx context.Context, wg *sync.WaitGroup, cfg *config.Config, hub *ws.Hub, counts DeviceCounts, history HistoryWriter) *Monitor {
	m := &Monitor{
		cfg:        cfg.HostNetwork,
		thresholds: sched.ThresholdsFromConfig(cfg.Ping.Thresholds),
		burst:      cfg.Ping.Burst,
		timeoutMs:  cfg.Ping.TimeoutMs,
		hub:        hub,
		counts:     counts,
		history:    history,
		status:     Status{Active: false, Reason: ReasonNormal, CheckedAt: time.Now()},
	}

	if !m.cfg.EffectiveEnabled() {
		log.Printf("hostnet: disabled (host_network.enabled=false) — monitor will not run")
		return m
	}
	if runtime.GOOS != "windows" {
		log.Printf("hostnet: unsupported on GOOS=%s — monitor will not run", runtime.GOOS)
		return m
	}

	// A dedicated small prober pool, separate from the scheduler's sweep
	// pool, so gateway/domain probing never contends with normal target
	// probing for native ICMP handles. Same construction (native ICMP +
	// exec fallback + circuit breaker) as the scheduler uses for every
	// device — see ping.NewICMPProbe's callers in icmpprobe_windows.go.
	m.prober = ping.NewICMPProbe(2, cfg.Ping.EffectiveICMPNative())
	m.status.Active = true

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if closer, ok := m.prober.(io.Closer); ok {
				closer.Close()
			}
		}()
		m.run(ctx)
	}()

	return m
}

// HostNetworkStatus implements the API layer's snapshot-provider interface.
func (m *Monitor) HostNetworkStatus() Status {
	m.statusMu.RLock()
	defer m.statusMu.RUnlock()
	return m.status
}

// IsGatewayDown reports whether the default gateway's own TargetState
// currently reads DOWN — the fresh, per-tick result, not the
// hysteresis-debounced Reason banner (see commit's doc comment). Used by the
// scheduler (via Scheduler.SetHostNetworkFreezeGate) to pause all device
// probing while the host itself has no network path: every probe would fail
// for that reason alone, not because the devices are actually down.
func (m *Monitor) IsGatewayDown() bool {
	m.statusMu.RLock()
	defer m.statusMu.RUnlock()
	return m.status.GatewayStatus == domain.StatusDown
}

// IsMonitoredIP reports whether ip is the host's current default gateway or
// domain-controller address. Used by the scheduler (via
// Scheduler.SetHostNetworkFreezeGate) to exempt a device configured at that
// same address from the probe freeze: while every other device's DOWN
// status would be untrustworthy noise caused by the host's own connectivity
// loss, a device AT the gateway/DC's own IP going DOWN is exactly the
// signal this monitor exists to surface, not noise to suppress.
func (m *Monitor) IsMonitoredIP(ip string) bool {
	if ip == "" {
		return false
	}
	m.statusMu.RLock()
	defer m.statusMu.RUnlock()
	return (m.status.GatewayIP != "" && ip == m.status.GatewayIP) ||
		(m.status.DomainControllerIP != "" && ip == m.status.DomainControllerIP)
}

func (m *Monitor) run(ctx context.Context) {
	interval := time.Duration(m.cfg.PollIntervalSeconds) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.tick(ctx)
		}
	}
}

// tickResult bundles one evaluation cycle's raw findings — GatewayStatus/
// DomainStatus feed the always-live per-check indicators, while Candidate
// feeds the hysteresis-gated banner Reason.
type tickResult struct {
	candidate     Reason
	gatewayIP     string
	gatewayStatus string
	domainJoined  bool
	domainName    string
	domainChecked bool
	domainStatus  string
	domainIP      string
	down, total   int
}

// isBootstrapUpTransition reports whether a transition is just the very
// first classification after a cold start (gatewayState/domainState created
// fresh at StatusUnknown) resolving cleanly to UP — not a real observed
// change. Every process restart would otherwise log a fresh UNKNOWN → UP row
// for a gateway/DC that was never actually down, which is noise, not
// history. UNKNOWN → DOWN/FLICKERING is still persisted: that's genuinely
// informative (the host started up with a broken gateway/DC).
func isBootstrapUpTransition(oldStatus, newStatus string) bool {
	return oldStatus == domain.StatusUnknown && newStatus == domain.StatusUp
}

// classifyReason picks the tick's candidate Reason, following the priority
// gateway > domain > massive-outage inference described in tick's own doc
// comment, with one refinement: gatewayDown itself only reflects the
// gateway's own N-sample hard-DOWN hysteresis, which — at this monitor's
// slower poll interval — resolves well behind the device scheduler's much
// faster polling of real devices. Left unguarded, that lag means a genuine
// gateway outage first shows up as "every device is down" while
// gatewayStatus is merely Unknown/Flickering, not yet confirmed Down,
// wrongly reporting a massive infrastructure outage for however long it
// takes the gateway check to catch up. Requiring the gateway to be
// *confirmed* Up before trusting "all devices down" as genuine downstream
// failure closes that gap: an unconfirmed gateway is treated as the
// suspect, exactly like a confirmed-down one, until it proves itself
// reachable.
func classifyReason(gatewayDown, domainDown bool, gatewayStatus string, down, total int) Reason {
	gatewayConfirmedUp := gatewayStatus == domain.StatusUp
	switch {
	case gatewayDown:
		return ReasonGateway
	case domainDown:
		return ReasonDomain
	case total > 0 && down == total && !gatewayConfirmedUp:
		return ReasonGateway
	case total > 0 && down == total:
		return ReasonMassiveOutage
	default:
		return ReasonNormal
	}
}

// tick runs one evaluation cycle following the decision tree: gateway
// unreachable takes priority over domain, which takes priority over the
// all-devices-down inference — a host that can't reach its own gateway has
// no trustworthy signal about anything downstream of it, domain included.
func (m *Monitor) tick(ctx context.Context) {
	var gatewayIPStr, gatewayStatus, gatewayOldStatus string

	gatewayIP, err := DetectGateway()
	if err != nil {
		// GetBestRoute failing (typically Windows error 1168/ERROR_NOT_FOUND,
		// "no matching route") is not a transient API hiccup to shrug off —
		// on a host with no other default route, it IS the disconnection
		// signal: there is no route at all to send a probe over. Feed it
		// through the same TargetState pipeline as a failed probe of the
		// last known gateway so hard-DOWN detection fires normally, instead
		// of silently skipping and leaving Status frozen at its last "UP"
		// reading for the whole outage (the original bug this fixes).
		log.Printf("hostnet: DetectGateway failed: %v", err)
		if m.gatewayState == nil {
			// No gateway has ever been resolved — genuinely nothing to
			// report yet (e.g. very first tick after a cold start).
			return
		}
		gatewayIPStr = m.gatewayState.IP
		gatewayStatus, gatewayOldStatus = m.pushGatewayUnreachable()
	} else {
		gatewayIPStr = gatewayIP.String()
		gatewayStatus, gatewayOldStatus = m.probeSynthetic(ctx, gatewayIPStr, &m.gatewayState)
	}
	log.Printf("hostnet: tick gateway=%s status=%s", gatewayIPStr, gatewayStatus)
	gatewayDown := gatewayStatus == domain.StatusDown

	if gatewayStatus != gatewayOldStatus && !isBootstrapUpTransition(gatewayOldStatus, gatewayStatus) && m.history != nil {
		if err := m.history.InsertHostNetworkHistory(ctx, "gateway", gatewayIPStr, nil, gatewayOldStatus, gatewayStatus); err != nil {
			log.Printf("hostnet: failed to persist gateway history transition %s -> %s: %v", gatewayOldStatus, gatewayStatus, err)
		}
	}

	var domainName, domainIPStr, domainOldStatus string
	domainJoined := false
	domainChecked := false
	domainStatus := domain.StatusUnknown
	// The domain check only runs when the gateway itself is up — with no
	// gateway, a domain-controller probe would just fail for the same
	// underlying reason, telling us nothing new; DomainChecked stays false so
	// the indicator can show "unknown", not a false "reachable".
	if !gatewayDown && m.cfg.DomainCheckEnabled {
		if join, joinErr := DetectDomainJoin(); joinErr == nil && join.Joined {
			domainJoined = true
			domainName = join.DomainName
			if dcIP, dcErr := ResolveDomainController(join.DomainName); dcErr == nil {
				domainChecked = true
				domainIPStr = dcIP.String()
				domainStatus, domainOldStatus = m.probeSynthetic(ctx, domainIPStr, &m.domainState)
				log.Printf("hostnet: tick domain=%s dc=%s status=%s", domainName, dcIP, domainStatus)
			} else {
				log.Printf("hostnet: ResolveDomainController failed for %q, skipping domain check this cycle: %v", domainName, dcErr)
			}
		}
	}
	domainDown := domainChecked && domainStatus == domain.StatusDown

	if domainChecked && domainStatus != domainOldStatus && !isBootstrapUpTransition(domainOldStatus, domainStatus) && m.history != nil {
		dn := domainName
		if err := m.history.InsertHostNetworkHistory(ctx, "domain", domainIPStr, &dn, domainOldStatus, domainStatus); err != nil {
			log.Printf("hostnet: failed to persist domain history transition %s -> %s: %v", domainOldStatus, domainStatus, err)
		}
	}

	down, total := m.counts.NonLoopbackDeviceCounts()

	candidate := classifyReason(gatewayDown, domainDown, gatewayStatus, down, total)

	log.Printf("hostnet: tick candidate=%s down=%d/%d domainJoined=%v domainChecked=%v domainStatus=%s",
		candidate, down, total, domainJoined, domainChecked, domainStatus)

	m.commit(tickResult{
		candidate:     candidate,
		gatewayIP:     gatewayIPStr,
		gatewayStatus: gatewayStatus,
		domainJoined:  domainJoined,
		domainName:    domainName,
		domainChecked: domainChecked,
		domainStatus:  domainStatus,
		domainIP:      domainIPStr,
		down:          down,
		total:         total,
	})
}

// pushGatewayUnreachable feeds a zero-success sample into the existing
// gatewayState when DetectGateway itself fails (no default route found —
// see tick's doc comment). There is no address to actually send a probe to
// in this case, so this bypasses the Prober entirely and pushes the same
// zero-evidence result a real device's failed probe would produce, letting
// the normal hard-DOWN/hysteresis machinery decide the resulting status
// exactly as it would for any other silence. Returns (newStatus, oldStatus)
// so the caller can detect and persist an actual transition.
func (m *Monitor) pushGatewayUnreachable() (newStatus, oldStatus string) {
	oldStatus = m.gatewayState.Status
	result := sched.ProbeResult{SuccessRate: 0, LossPct: 100, Time: time.Now()}
	m.gatewayState.Push(result)
	return m.gatewayState.Status, oldStatus
}

// probeSynthetic runs one probe cycle for a gateway/DC address through the
// exact same Prober + sched.TargetState pipeline every real monitored device
// uses (sched.go's probeTarget): same burst, same thresholds, same
// sliding-window hysteresis and hard-DOWN detection, same
// ProbeOutcome→ProbeResult conversion (loss = (1-successRate)*100). state is
// lazily created (or recreated, if the address itself changed — e.g. a DHCP
// lease renewal or adapter swap) so a new address doesn't inherit an old
// address's accumulated streaks. Returns (newStatus, oldStatus) so the
// caller can detect and persist an actual transition.
//
// Mirrors sched.go's no-data contract: a UsableEchoes==0 cycle (no evidence
// at all — e.g. every probe hit a native-ICMP infra error) leaves state
// exactly as it was rather than pushing a fabricated zero-success sample.
func (m *Monitor) probeSynthetic(ctx context.Context, ip string, state **sched.TargetState) (newStatus, oldStatus string) {
	if *state == nil || (*state).IP != ip {
		ts := sched.NewTargetState(0, ip, domain.StatusUnknown, domain.QualityGood, m.thresholds)
		ts.EffectiveUpIntervalSeconds = m.cfg.PollIntervalSeconds
		*state = ts
	}
	oldStatus = (*state).Status

	outcome := m.prober.Probe(ctx, ip, m.timeoutMs, m.burst)
	log.Printf("hostnet: probe %s sent=%d usable=%d successRate=%.2f avgMs=%d",
		ip, outcome.SentEchoes, outcome.UsableEchoes, outcome.SuccessRate, outcome.AvgLatencyMs)
	if outcome.UsableEchoes == 0 {
		return (*state).Status, oldStatus
	}

	sr := outcome.SuccessRate
	result := sched.ProbeResult{
		SuccessRate: sr,
		AvgLatency:  outcome.AvgLatencyMs,
		JitterMs:    outcome.JitterMs,
		LossPct:     (1.0 - sr) * 100.0,
		Time:        time.Now(),
	}
	(*state).Push(result)
	return (*state).Status, oldStatus
}

// commit applies streak-counter hysteresis (mirroring TargetState's own
// badStreak/cleanStreak pattern) to the banner Reason — symmetric for
// raising and clearing, so one transient blip can't flap it — while the
// granular per-check fields (GatewayStatus/DomainStatus/...) refresh
// unconditionally every tick, and are broadcast every tick, so the live
// indicators they drive aren't subject to the banner's debounce (they
// already got sched.TargetState's own hysteresis from probeSynthetic).
func (m *Monitor) commit(r tickResult) {
	m.statusMu.Lock()
	current := m.status.Reason
	if r.candidate == m.pendingReason {
		m.pendingStreak++
	} else {
		m.pendingReason = r.candidate
		m.pendingStreak = 1
	}
	streak := m.pendingStreak
	transition := r.candidate != current && streak >= m.cfg.FailureStreakThreshold

	now := time.Now()
	m.status.Active = true
	m.status.GatewayIP = r.gatewayIP
	m.status.GatewayStatus = r.gatewayStatus
	m.status.DomainJoined = r.domainJoined
	m.status.DomainName = r.domainName
	m.status.DomainChecked = r.domainChecked
	m.status.DomainStatus = r.domainStatus
	m.status.DomainControllerIP = r.domainIP
	m.status.Affected = r.down
	m.status.Total = r.total
	m.status.CheckedAt = now
	if transition {
		m.status.Reason = r.candidate
	}
	reportedReason := m.status.Reason
	m.statusMu.Unlock()

	if transition {
		log.Printf("hostnet: state transition %s -> %s (gateway=%s domain=%q down=%d/%d)", current, r.candidate, r.gatewayIP, r.domainName, r.down, r.total)
	}
	if m.hub != nil {
		m.hub.BroadcastHostNetworkStatus(
			string(reportedReason), r.gatewayIP, r.gatewayStatus,
			r.domainJoined, r.domainName, r.domainChecked, r.domainStatus,
			r.down, r.total, now,
		)
	}
}
