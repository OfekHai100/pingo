package sched

import (
	"context"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"pinger/backend/internal/alerts"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
	"pinger/backend/internal/ping"
	"pinger/backend/internal/ws"
)

type Scheduler struct {
	prober         ping.Prober
	hub            *ws.Hub
	store          schedulerStore
	notifier       criticalStatusNotifier
	cfg            *config.Config
	states         map[int64]*TargetState
	statesMu       sync.RWMutex
	limiter        *SubnetLimiter
	workerPool     chan struct{}
	diagQueue      chan diagJob
	correlation    *correlationTracker
	running        atomic.Bool
	startedAt      atomic.Int64
	progressAt     atomic.Int64
	effective      atomic.Pointer[config.EffectiveIntervals]
	lastAdaptiveN  atomic.Int64
	lastAdaptiveAt atomic.Int64
	// effectiveWorkers / effectiveBurst are the governor-derived concurrency and
	// burst the scheduler actually uses. They default to the static ping config
	// (so behaviour is unchanged when the resource governor is off) and are only
	// ever lowered to a share of those static ceilings. effectiveWorkers feeds
	// both adaptive interval sizing (via pingConfig) and the per-sweep dispatch
	// cap in Run; effectiveBurst feeds burstForStatus.
	effectiveWorkers atomic.Int64
	effectiveBurst   atomic.Int64
	// historyGate, when set and returning true, pauses ping_history inserts
	// because the storage-budget guard is over budget. Live status updates and
	// Prometheus metrics are unaffected. Stored atomically so main can wire it
	// after Run has started.
	historyGate          atomic.Pointer[historyWriteGate]
	historyPauseLoggedAt atomic.Int64
	// hostNetworkFreezeGate, when set and returning true for a given target
	// IP, means the host itself has lost its default-gateway connectivity
	// (internal/hostnet) — every device probe would fail for that reason
	// alone, not because the devices are actually down, so probing is paused
	// entirely (no status changes, no alerts, no ping_history, no WS
	// broadcasts, no metrics) until it clears. The IP is passed through so
	// the gate can exempt a device configured at the gateway/domain-
	// controller's own address — see hostnet.Monitor.IsMonitoredIP. Stored
	// atomically so main can wire it after Run has started, matching
	// historyGate's wiring pattern.
	hostNetworkFreezeGate atomic.Pointer[hostNetworkFreezeGate]
	// protocol is the probe protocol string used as a Prometheus label.
	// It is set once at construction time and never changes.
	protocol string
}

// historyWriteGate reports whether raw ping_history inserts should be skipped.
type historyWriteGate func() bool

// SetHistoryWriteGate installs (or clears, with nil) the storage-budget gate
// consulted before every ping_history flush.
func (s *Scheduler) SetHistoryWriteGate(gate func() bool) {
	if gate == nil {
		s.historyGate.Store(nil)
		return
	}
	g := historyWriteGate(gate)
	s.historyGate.Store(&g)
}

// hostNetworkFreezeGate reports whether probing of the target at ip should
// be paused because the host itself has no path to its default gateway.
type hostNetworkFreezeGate func(ip string) bool

// SetHostNetworkFreezeGate installs (or clears, with nil) the gate consulted
// before every probe cycle. See the field doc comment for what "frozen" means.
func (s *Scheduler) SetHostNetworkFreezeGate(gate func(ip string) bool) {
	if gate == nil {
		s.hostNetworkFreezeGate.Store(nil)
		return
	}
	g := hostNetworkFreezeGate(gate)
	s.hostNetworkFreezeGate.Store(&g)
}

// isHostNetworkFrozen reports the current freeze state for ip — false when
// no gate is installed (default: unaffected behavior).
func (s *Scheduler) isHostNetworkFrozen(ip string) bool {
	gate := s.hostNetworkFreezeGate.Load()
	return gate != nil && (*gate)(ip)
}

// SetEffectiveWorkers sets the governor-derived worker concurrency used for
// adaptive interval sizing and the per-sweep dispatch cap. The value is clamped
// to [1, configured ping.workers] — the static config is always an upper bound,
// so the governor can only lower concurrency, never raise it past the ceiling.
func (s *Scheduler) SetEffectiveWorkers(n int) {
	if n < 1 {
		n = 1
	}
	if max := s.cfg.Ping.Workers; max > 0 && n > max {
		n = max
	}
	s.effectiveWorkers.Store(int64(n))
}

// SetEffectiveBurst sets the governor-derived per-probe burst, clamped to
// [1, configured ping.burst].
func (s *Scheduler) SetEffectiveBurst(n int) {
	if n < 1 {
		n = 1
	}
	if max := s.cfg.Ping.Burst; max > 0 && n > max {
		n = max
	}
	s.effectiveBurst.Store(int64(n))
}

// effectiveWorkerCount returns the current governor-derived worker count,
// never below 1.
func (s *Scheduler) effectiveWorkerCount() int {
	n := int(s.effectiveWorkers.Load())
	if n < 1 {
		n = 1
	}
	return n
}

// effectiveBurstCount returns the current governor-derived burst, never below 1.
func (s *Scheduler) effectiveBurstCount() int {
	n := int(s.effectiveBurst.Load())
	if n < 1 {
		n = 1
	}
	return n
}

// pingConfig returns a copy of the static ping config with Workers and Burst
// replaced by their governor-derived effective values. Adaptive interval math
// reads concurrency from here so that lowering workers also lengthens probe
// intervals (the whole performance envelope moves together). When the governor
// is off, the effective values equal the static ones and this is a no-op copy.
func (s *Scheduler) pingConfig() config.PingConfig {
	p := s.cfg.Ping
	p.Workers = s.effectiveWorkerCount()
	p.Burst = s.effectiveBurstCount()
	return p
}

// diagJob is sent to the bounded diagnostics pool for async traceroute.
type diagJob struct {
	ctx       context.Context
	targetID  int64
	ip        string
	logID     int64
	wasUp     bool // true when this transition's old status was UP
	newStatus string
}

const (
	diagQueueSize = 64
	diagWorkers   = 4
)

type HealthStatus struct {
	Healthy        bool
	Running        bool
	StartedAt      time.Time
	LastProgressAt time.Time
	StaleAfter     time.Duration
	Reason         string
}

const (
	oneBeforeTraceMaxHops   = 8
	oneBeforeTraceTimeoutMs = 350
	persistTimeout          = 15 * time.Second
	unknownConfirmInterval  = 2 * time.Second
)

type schedulerStore interface {
	ListTargetsCached(ctx context.Context) []domain.Target
	PersistStatusTransition(ctx context.Context, target, prev db.TargetTransition, oneBefore *domain.OneBefore) (int64, error)
	UpdateTransitionOneBefore(ctx context.Context, logID int64, ob *domain.OneBefore) error
	UpdateTargetStatus(ctx context.Context, id int64, status string, quality domain.QualityLevel, latencyMs int, lossPct float32, jitterMs int) error
	WritePingHistoryBatch(ctx context.Context, rows []db.PingSample) error
	FindTargetByIP(ctx context.Context, ip string) (*domain.Target, error)
	DevicesForTarget(ctx context.Context, targetID int64) ([]domain.Device, error)
}

type criticalStatusNotifier interface {
	Enabled() bool
	NotifyCriticalStatusChangeAsync(ctx context.Context, event alerts.StatusChangeEvent)
}

// settingsUpdatableNotifier is implemented by *alerts.MultiNotifier. It's a
// separate, narrower interface (rather than adding UpdateSettings to
// criticalStatusNotifier) so sched_test.go's stub notifier doesn't need to
// grow a no-op method just to satisfy the field type.
type settingsUpdatableNotifier interface {
	UpdateSettings(settings alerts.NotificationSettings)
}

// UpdateAlertSettings applies an admin-saved chat/email alert settings
// change to the running scheduler immediately, no restart required. It's a
// no-op against test stubs that don't implement settingsUpdatableNotifier.
func (s *Scheduler) UpdateAlertSettings(settings alerts.NotificationSettings) {
	if updatable, ok := s.notifier.(settingsUpdatableNotifier); ok {
		updatable.UpdateSettings(settings)
	}
}

func NewScheduler(pg *db.Store, hub *ws.Hub, cfg *config.Config) *Scheduler {
	var prober ping.Prober
	proto := "tcp"
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		// Handle/socket pool sized to the static worker ceiling (not the
		// governor-adjusted live count, which is 0/unset at this point in
		// startup and can only ever throttle down from this ceiling) — see
		// NewICMPProbe's doc comment.
		prober = ping.NewICMPProbe(cfg.Ping.Workers, cfg.Ping.EffectiveICMPNative())
		proto = "icmp"
		if _, isTCP := prober.(*ping.TCPProbe); isTCP {
			// Linux raw-socket self-test failed (e.g. missing CAP_NET_RAW) and
			// NewICMPProbe fell back to TCP for the whole run — reflect that
			// in the metrics label rather than claiming "icmp" for traffic
			// that's actually TCP.
			proto = "tcp"
		}
	} else {
		prober = &ping.TCPProbe{}
	}

	notifSettings, err := pg.GetAlertNotificationSettings(context.Background())
	if err != nil {
		log.Printf("sched: failed to load alert notification settings, chat/email alerts start disabled: %v", err)
	}

	scheduler := &Scheduler{
		prober:     prober,
		hub:        hub,
		store:      pg,
		notifier:   alerts.NewMultiNotifier(cfg.Alerts, notifSettings),
		cfg:        cfg,
		states:     make(map[int64]*TargetState),
		limiter:    NewSubnetLimiter(cfg.Ping.Per24RateLimit),
		workerPool: make(chan struct{}, cfg.Ping.Workers),
		diagQueue:  make(chan diagJob, diagQueueSize),
		protocol:   proto,
	}
	scheduler.correlation = newCorrelationTracker(correlationWindow)
	scheduler.effectiveWorkers.Store(int64(cfg.Ping.Workers))
	scheduler.effectiveBurst.Store(int64(cfg.Ping.Burst))
	scheduler.storeIntervals(config.StaticEffectiveIntervals(cfg.Ping))
	return scheduler
}

func (s *Scheduler) Run(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.markRunning(time.Now())
	defer s.markStopped()
	defer log.Printf("sched: stopped")
	// mem-reduction-plan.md Step 7: the native ICMP prober owns real OS
	// handles (a bounded IcmpSendEcho handle pool) — Prober itself has no
	// Close method (would force every prober, including the trivial exec/TCP
	// ones, to grow one), so type-assert io.Closer here instead.
	if closer, ok := s.prober.(io.Closer); ok {
		defer func() {
			if err := closer.Close(); err != nil {
				log.Printf("sched: prober close: %v", err)
			}
		}()
	}

	s.syncTargets(ctx)
	s.initializeIntervals(s.targetCount(), time.Now())

	p := s.cfg.Ping
	effective := s.currentIntervals()
	log.Printf("sched: starting interval_up=%ds interval_flickering=%ds interval_down=%d-%ds "+
		"burst=%d burst_down=%d timeout=%dms workers=%d window=%d "+
		"flick_to_up_probes=%d hard_down_failures=%d hard_down_secs=%d",
		effective.UpSec, effective.FlickSec,
		effective.DownMinSec, effective.DownMaxSec,
		p.Burst, p.BurstDown, p.TimeoutMs, p.Workers,
		p.Thresholds.WindowSize, p.Thresholds.FlickToUpProbes,
		p.Thresholds.EffectiveDownAfterConsecutiveFailures(), p.Thresholds.EffectiveDownAfterNoSuccessSeconds())
	for _, w := range config.ThresholdWarnings(s.cfg.Ping.Thresholds, effective.UpSec) {
		log.Printf("sched: WARNING: %s", w)
	}

	s.initProbeSchedule()

	// Start bounded diagnostics workers for async traceroute.
	for range diagWorkers {
		go s.runDiagWorker(ctx)
	}

	for {
		if ctx.Err() != nil {
			return
		}

		// Refresh target list to pick up additions/removals.
		targets := s.store.ListTargetsCached(ctx)
		s.buildCycleStates(targets) // syncs states map; new targets get NextProbeAt=now
		targetCount := s.targetCount()
		s.maybeRecomputeAdaptive(targetCount, time.Now())
		metrics.ActiveTargets.Set(float64(targetCount))
		s.updateAdaptiveMetrics()

		now := time.Now()
		due := s.collectDue(now)
		metrics.OverdueTargets.Set(float64(len(due)))

		if len(due) == 0 {
			next := s.nextDueTime()
			sleep := next.Sub(time.Now())
			if sleep < 50*time.Millisecond {
				sleep = 50 * time.Millisecond
			}
			if sleep > 5*time.Second {
				sleep = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(sleep):
			}
			continue
		}

		sweepStart := time.Now()
		s.markProgress(sweepStart)

		var wg sync.WaitGroup
		var historyMu sync.Mutex
		historyRows := make([]db.PingSample, 0, len(due))
		recordPingHistory := func(sample db.PingSample) {
			historyMu.Lock()
			historyRows = append(historyRows, sample)
			historyMu.Unlock()
		}

		// Per-sweep dispatch cap. The worker channel is sized to the static
		// ceiling; when the governor has lowered effective workers below it, cap
		// the probes started this sweep so concurrency tracks the lowered value.
		// Undispatched due targets keep their past NextProbeAt and are picked up
		// on the next sweep (collectDue ranges the state map in random order, so
		// no target is systematically starved). When not constrained the cap
		// equals len(due) and this is a no-op, preserving today's behaviour.
		dispatchCap := len(due)
		if w := s.effectiveWorkerCount(); w < s.cfg.Ping.Workers {
			dispatchCap = w
		}

		dispatched := 0
		stopping := false
		for _, target := range due {
			if ctx.Err() != nil {
				stopping = true
				break
			}
			if dispatched >= dispatchCap {
				break
			}
			wg.Add(1)
			select {
			case s.workerPool <- struct{}{}:
			case <-ctx.Done():
				wg.Done()
				stopping = true
				break
			}
			if stopping {
				break
			}
			dispatched++
			go func(target dueTarget) {
				defer wg.Done()
				defer func() { <-s.workerPool }()
				defer func() {
					if r := recover(); r != nil {
						log.Printf("sched: recovered panic probing target %d (%s): %v", target.state.ID, target.state.IP, r)
					}
				}()
				s.checkTargetWithSnapshot(
					ctx,
					target.state,
					target.status,
					target.inRecovery,
					recordPingHistory,
				)
			}(target)
		}

		wg.Wait()
		s.flushPingHistory(ctx, historyRows)
		s.markProgress(time.Now())
		metrics.SweepDuration.Observe(time.Since(sweepStart).Seconds())

		if stopping || ctx.Err() != nil {
			return
		}
	}
}

type dueTarget struct {
	state      *TargetState
	status     string
	inRecovery bool
}

// collectDue returns all targets whose NextProbeAt is at or before now,
// including the mutable state needed to choose their burst. The snapshot is
// captured while statesMu is held so workers never read those fields unlocked.
func (s *Scheduler) collectDue(now time.Time) []dueTarget {
	s.statesMu.RLock()
	defer s.statesMu.RUnlock()
	var due []dueTarget
	for _, ts := range s.states {
		if !ts.NextProbeAt.IsZero() && !now.Before(ts.NextProbeAt) {
			due = append(due, dueTarget{
				state:      ts,
				status:     ts.Status,
				inRecovery: ts.IsInRecovery(),
			})
		}
	}
	return due
}

// nextDueTime returns the earliest NextProbeAt across all targets.
func (s *Scheduler) nextDueTime() time.Time {
	s.statesMu.RLock()
	defer s.statesMu.RUnlock()
	var earliest time.Time
	for _, ts := range s.states {
		if ts.NextProbeAt.IsZero() {
			continue
		}
		if earliest.IsZero() || ts.NextProbeAt.Before(earliest) {
			earliest = ts.NextProbeAt
		}
	}
	if earliest.IsZero() {
		return time.Now().Add(time.Second)
	}
	return earliest
}

// initProbeSchedule sets NextProbeAt for all current targets to now,
// spreading them uniformly over one UP interval to avoid a thundering herd.
func (s *Scheduler) initProbeSchedule() {
	s.statesMu.Lock()
	defer s.statesMu.Unlock()
	now := time.Now()
	spread := time.Duration(s.currentIntervals().UpSec) * time.Second
	i := 0
	n := len(s.states)
	if n == 0 {
		return
	}
	for _, ts := range s.states {
		offset := time.Duration(float64(spread) * float64(i) / float64(n))
		ts.NextProbeAt = now.Add(offset)
		i++
	}
}

// intervalForStatus returns the probe interval for the given status, with jitter.
func (s *Scheduler) intervalForStatus(status string) time.Duration {
	effective := s.currentIntervals()
	switch status {
	case domain.StatusUnknown:
		return unknownConfirmInterval
	case domain.StatusFlickering:
		base := time.Duration(effective.FlickSec) * time.Second
		return base + jitterFraction(base, 0.1)
	case domain.StatusDown:
		lo := time.Duration(effective.DownMinSec) * time.Second
		hi := time.Duration(effective.DownMaxSec) * time.Second
		if hi <= lo {
			return lo
		}
		return lo + time.Duration(rand.Int64N(int64(hi-lo)))
	default: // UP
		base := time.Duration(effective.UpSec) * time.Second
		return base + jitterFraction(base, 0.1)
	}
}

// burstForStatus returns the probe burst count for DOWN devices in active
// recovery. Recovering devices use the normal burst so quality can be assessed
// accurately; DOWN devices with no alive probes yet use the reduced BurstDown.
func (s *Scheduler) burstForStatus(status string, inRecovery bool) int {
	if status == domain.StatusDown && !inRecovery {
		b := s.cfg.Ping.BurstDown
		if b <= 0 {
			b = 1
		}
		return b
	}
	return s.effectiveBurstCount()
}

// jitterFraction returns a random duration in [0, fraction*base).
func jitterFraction(base time.Duration, fraction float64) time.Duration {
	if base <= 0 || fraction <= 0 {
		return 0
	}
	return time.Duration(rand.Float64() * fraction * float64(base))
}

// runDiagWorker processes async traceroute jobs and patches the DB record.
func (s *Scheduler) runDiagWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-s.diagQueue:
			traceCtx, cancel := context.WithTimeout(context.WithoutCancel(job.ctx), 15*time.Second)
			ob, traceErr := s.resolveOneBefore(traceCtx, job.ip)
			cancel()
			if traceErr != nil {
				log.Printf("sched: traceroute failed for target %d (%s): %v", job.targetID, job.ip, traceErr)
				continue
			}
			if ob == nil {
				continue
			}
			updateCtx, cancel2 := context.WithTimeout(context.Background(), persistTimeout)
			if err := s.store.UpdateTransitionOneBefore(updateCtx, job.logID, ob); err != nil {
				log.Printf("sched: failed to patch one_before for transition %d: %v", job.logID, err)
			}
			cancel2()

			if job.wasUp {
				s.recordCorrelatedOutage(job, ob)
			}
		}
	}
}

// recordCorrelatedOutage groups devices that just transitioned from UP into
// DOWN/FLICKERING and share the same last-reachable-before-failure hop, and
// broadcasts a correlated_outage notification once two or more distinct
// targets match within the correlation window. If the hop address itself
// belongs to a monitored target (ob.IsMonitored), the notification carries
// every device alias monitoring that IP so the frontend can render them as
// clickable links.
func (s *Scheduler) recordCorrelatedOutage(job diagJob, ob *domain.OneBefore) {
	if s.hub == nil || s.correlation == nil || ob == nil || ob.Address == "" {
		return
	}
	hop := ob.Address

	lookupCtx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	devices, err := s.store.DevicesForTarget(lookupCtx, job.targetID)
	cancel()
	if err != nil || len(devices) == 0 {
		return
	}

	// A single IP can be monitored under several device names across
	// dashboards; list every alias so the notification isn't missing any.
	target := ws.CorrelatedTarget{
		IP:        job.ip,
		NewStatus: job.newStatus,
		Devices:   make([]ws.CorrelatedDevice, len(devices)),
	}
	for i, d := range devices {
		target.Devices[i] = ws.CorrelatedDevice{
			DeviceID:      d.ID,
			DeviceName:    d.Name,
			DashboardID:   d.DashboardID,
			DashboardName: d.DashboardName,
		}
	}

	group := s.correlation.record(hop, job.targetID, target, time.Now())
	if len(group) < correlationMinGroup {
		return
	}

	var hopDevices []ws.CorrelatedDevice
	if ob.IsMonitored && ob.TargetID != nil {
		hopCtx, hopCancel := context.WithTimeout(context.Background(), persistTimeout)
		hopTargetDevices, hopErr := s.store.DevicesForTarget(hopCtx, *ob.TargetID)
		hopCancel()
		if hopErr == nil && len(hopTargetDevices) > 0 {
			hopDevices = make([]ws.CorrelatedDevice, len(hopTargetDevices))
			for i, d := range hopTargetDevices {
				hopDevices[i] = ws.CorrelatedDevice{
					DeviceID:      d.ID,
					DeviceName:    d.Name,
					DashboardID:   d.DashboardID,
					DashboardName: d.DashboardName,
				}
			}
		}
	}

	summaries := make([]string, len(group))
	for i, t := range group {
		names := make([]string, len(t.Devices))
		for j, d := range t.Devices {
			names[j] = d.DeviceName
		}
		summaries[i] = fmt.Sprintf("%s%v", t.IP, names)
	}
	hopNames := make([]string, len(hopDevices))
	for i, d := range hopDevices {
		hopNames[i] = d.DeviceName
	}
	log.Printf("sched: correlated_outage hop=%s hop_devices=%v targets=%v", hop, hopNames, summaries)
	s.hub.BroadcastCorrelatedOutage(hop, hopDevices, group, time.Now())
}

func (s *Scheduler) checkTarget(ctx context.Context, ts *TargetState, recordPingHistory func(db.PingSample)) {
	s.statesMu.RLock()
	status := ts.Status
	inRecovery := ts.IsInRecovery()
	s.statesMu.RUnlock()
	s.checkTargetWithSnapshot(ctx, ts, status, inRecovery, recordPingHistory)
}

// handleNoDataProbe is the mem-reduction-plan.md Step 7 no-data path: a burst
// that produced zero usable echoes. Health state is left untouched (Push is
// never called); NextProbeAt still advances, floored at intervalForStatus for
// the target's current status and backing off (doubling per consecutive
// no-data cycle, capped at the DOWN max interval) so a persistently broken
// prober cannot retry every sweep. This streak drives scheduling backoff
// only — it must never gate the native→exec circuit breaker, which tracks
// infrastructure failures across all concurrent calls independently (a
// successful exec retry produces usable data, so no-data never fires there,
// yet the native API could still be broken).
func (s *Scheduler) handleNoDataProbe(ts *TargetState, burst int) {
	s.statesMu.Lock()
	ts.NoDataStreak++
	floor := s.intervalForStatus(ts.Status)
	capDur := time.Duration(s.currentIntervals().DownMaxSec) * time.Second
	backoff := floor
	for i := 1; i < ts.NoDataStreak && backoff < capDur; i++ {
		backoff *= 2
	}
	if backoff > capDur {
		backoff = capDur
	}
	ts.NextProbeAt = time.Now().Add(backoff)
	streak := ts.NoDataStreak
	_, stillTracked := s.states[ts.ID]
	s.statesMu.Unlock()

	metrics.ProbeNoDataTotal.Inc()
	if stillTracked {
		metrics.TargetNoData.WithLabelValues(idStr(ts.ID), ts.IP).Set(1)
	}
	log.Printf("sched: target %d (%s) probe produced zero usable echoes out of burst=%d (no-data streak=%d); next probe backed off to %s",
		ts.ID, ts.IP, burst, streak, backoff)
	s.markProgress(time.Now())
}

func (s *Scheduler) checkTargetWithSnapshot(
	ctx context.Context,
	ts *TargetState,
	status string,
	inRecovery bool,
	recordPingHistory func(db.PingSample),
) {
	s.markProgress(time.Now())

	if s.isHostNetworkFrozen(ts.IP) {
		// The host itself has no path to its default gateway (see
		// internal/hostnet) — every probe below would fail for that reason
		// alone, not because this device is actually down. Skip probing
		// entirely rather than let ~all targets cascade into false DOWN
		// transitions (and the alert/history/WS-broadcast flood that would
		// follow): leave status/quality/history exactly as they are, and
		// only reschedule so probing resumes at the normal cadence the
		// moment the gateway comes back — no backlog, no thundering herd.
		// (ts.IP is checked against the gateway/DC's own address so a device
		// configured there is exempted — see SetHostNetworkFreezeGate.)
		s.statesMu.Lock()
		ts.NextProbeAt = time.Now().Add(s.intervalForStatus(ts.Status))
		s.statesMu.Unlock()
		return
	}

	s.limiter.Acquire(ts.IP)
	defer s.limiter.Release(ts.IP)

	// Adaptive burst: idle DOWN targets use reduced BurstDown; recovering DOWN
	// targets use the normal burst for accurate quality classification.
	burst := s.burstForStatus(status, inRecovery)

	// Record probe cadence before updating LastProbeAt.
	probeNow := time.Now()
	s.statesMu.Lock()
	if !ts.LastProbeAt.IsZero() {
		metrics.ProbeIntervalSeconds.WithLabelValues(ts.Status).Observe(probeNow.Sub(ts.LastProbeAt).Seconds())
	}
	ts.LastProbeAt = probeNow
	s.statesMu.Unlock()

	outcome := s.prober.Probe(ctx, ts.IP, s.cfg.Ping.TimeoutMs, burst)
	if ctx.Err() != nil {
		return
	}

	// mem-reduction-plan.md Step 7 no-data contract: zero usable echoes means
	// no evidence at all this cycle — skip Push, persistence, ping-history,
	// and per-target outcome metrics entirely, leaving health state exactly
	// as it was. NextProbeAt still advances (with bounded backoff on
	// consecutive no-data cycles) so a broken prober cannot cause a tight
	// retry loop; LastProbeAt was already updated above ("probe attempted"),
	// so evidence staleness (TargetLastCheckUnix, untouched here) stays visible.
	if outcome.UsableEchoes == 0 {
		s.handleNoDataProbe(ts, burst)
		return
	}

	s.statesMu.Lock()
	ts.NoDataStreak = 0
	s.statesMu.Unlock()

	sr := outcome.SuccessRate
	avg := outcome.AvgLatencyMs
	jit := outcome.JitterMs
	loss := (1.0 - sr) * 100.0

	result := ProbeResult{
		SuccessRate: sr,
		AvgLatency:  avg,
		JitterMs:    jit,
		LossPct:     loss,
		Time:        time.Now(),
	}

	s.statesMu.Lock()
	// Refresh before Push so the hard-DOWN no-success-timeout floor (state.go)
	// always reflects the current static/adaptive UP interval, not a stale one.
	ts.EffectiveUpIntervalSeconds = s.currentIntervals().UpSec
	transition := ts.Push(result)
	// Schedule next probe based on the new status.
	ts.NextProbeAt = time.Now().Add(s.intervalForStatus(transition.NewStatus))
	recordHistory := s.shouldRecordPingHistoryLocked(ts, transition, result.Time)
	_, stillTracked := s.states[ts.ID]
	s.statesMu.Unlock()

	historyStatus := pingHistoryStatusForResult(result, transition.NewStatus, ts.Thresholds)
	idLabel := idStr(ts.ID)

	// If the target was deleted (and its metric series already removed via
	// db.DeleteTarget -> metrics.DeleteTargetMetrics) while this probe was in
	// flight, skip re-registering its series below — otherwise they'd leak
	// until process restart, since nothing else ever deletes them again.
	if stillTracked {
		// Stable-identity per-target metrics (target_id + ip labels).
		nowUnix := float64(time.Now().Unix())
		metrics.TargetRTT.WithLabelValues(idLabel, ts.IP).Set(float64(avg))
		metrics.TargetLoss.WithLabelValues(idLabel, ts.IP).Set(loss)
		metrics.TargetJitter.WithLabelValues(idLabel, ts.IP).Set(float64(jit))
		metrics.TargetStatus.WithLabelValues(idLabel, ts.IP).Set(float64(domain.StatusToInt(transition.NewStatus)))
		metrics.TargetQuality.WithLabelValues(idLabel, ts.IP).Set(float64(domain.QualityToInt(transition.NewQuality)))
		metrics.TargetLastCheckUnix.WithLabelValues(idLabel, ts.IP).Set(nowUnix)
		metrics.TargetNextCheckUnix.WithLabelValues(idLabel, ts.IP).Set(float64(ts.NextProbeAt.Unix()))
		metrics.TargetNoData.WithLabelValues(idLabel, ts.IP).Set(0)

		// Probe counters: bounded by protocol (icmp/tcp) and outcome
		// (success/failed). Derived from UsableEchoes (what actually ran and
		// produced evidence), not the configured burst — a partial burst
		// (ctx cancelled mid-way) or echoes discarded as infrastructure
		// errors must never be counted as either outcome.
		successful := int(sr*float64(outcome.UsableEchoes) + 0.5)
		if successful > outcome.UsableEchoes {
			successful = outcome.UsableEchoes
		}
		metrics.ProbeAttemptsTotal.WithLabelValues(idLabel, s.protocol).Add(float64(outcome.UsableEchoes))
		metrics.ProbeOutcomesTotal.WithLabelValues(idLabel, s.protocol, "success").Add(float64(successful))
		metrics.ProbeOutcomesTotal.WithLabelValues(idLabel, s.protocol, "failed").Add(float64(outcome.UsableEchoes - successful))
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancel()

	if !transition.Changed() {
		if err := s.store.UpdateTargetStatus(persistCtx, ts.ID, transition.NewStatus, transition.NewQuality, avg, float32(loss), jit); err != nil {
			log.Printf("sched: failed to persist target %d live sample: %v", ts.ID, err)
		}
		if recordHistory {
			recordPingHistorySample(recordPingHistory, ts.ID, result, historyStatus, transition.NewQuality, transition.Evidence, ts.Thresholds)
		}
		s.markProgress(time.Now())
		return
	}

	log.Printf("sched: target %d (%s) status %s -> %s quality %s -> %s",
		ts.ID, ts.IP, transition.OldStatus, transition.NewStatus, transition.OldQuality, transition.NewQuality)

	target := db.TargetTransition{
		ID:        ts.ID,
		Status:    transition.NewStatus,
		Quality:   transition.NewQuality,
		LatencyMs: avg,
		LossPct:   float32(loss),
		JitterMs:  jit,
	}
	prev := db.TargetTransition{
		ID:      ts.ID,
		Status:  transition.OldStatus,
		Quality: transition.OldQuality,
	}
	// Persist transition immediately (without trace) so the worker is not blocked.
	logID, err := s.store.PersistStatusTransition(persistCtx, target, prev, nil)
	if err != nil {
		log.Printf("sched: failed to persist target %d transition: %v", ts.ID, err)
		revertedQuality := transition.NewQuality
		if status, q, ok := s.revertTargetTransition(ts, idLabel); ok {
			historyStatus = pingHistoryStatusForResult(result, status, ts.Thresholds)
			revertedQuality = q
		}
		if recordHistory {
			recordPingHistorySample(recordPingHistory, ts.ID, result, historyStatus, revertedQuality, transition.Evidence, ts.Thresholds)
		}
		return
	}

	// Enqueue async traceroute for DOWN/FLICKERING transitions.
	if transition.NewStatus == domain.StatusDown || transition.NewStatus == domain.StatusFlickering {
		job := diagJob{
			ctx:       persistCtx,
			targetID:  ts.ID,
			ip:        ts.IP,
			logID:     logID,
			wasUp:     transition.OldStatus == domain.StatusUp,
			newStatus: transition.NewStatus,
		}
		select {
		case s.diagQueue <- job:
		default:
			log.Printf("sched: diag queue full, skipping traceroute for target %d", ts.ID)
		}
	}

	broadcastAt := time.Now()
	if s.hub != nil {
		displayQuality := transition.NewQuality
		if ts.Thresholds.CapQualityByStatus {
			displayQuality = domain.CapQualityByStatus(transition.NewStatus, transition.NewQuality)
		}
		s.hub.BroadcastStateChange(persistCtx, ts.ID, ts.IP, transition.OldStatus, transition.NewStatus, transition.OldQuality, displayQuality, time.Now())
	}
	metrics.TransitionLatencySeconds.Observe(time.Since(broadcastAt).Seconds())
	s.notifyCriticalStatusChange(persistCtx, ts.ID, ts.IP, transition, time.Now())

	if recordHistory {
		recordPingHistorySample(recordPingHistory, ts.ID, result, historyStatus, transition.NewQuality, transition.Evidence, ts.Thresholds)
	}
	s.markProgress(time.Now())
}

// shouldRecordPingHistoryLocked suppresses only redundant, unchanged DOWN
// samples. DOWN targets can be probed much faster than their configured maximum
// interval during recovery checks. We retain the current sample whenever
// skipping it would make the next scheduled probe fall beyond the analytics
// coverage cap, so availability and incident calculations keep identical
// semantics. statesMu must be held by the caller.
func (s *Scheduler) shouldRecordPingHistoryLocked(ts *TargetState, transition StateTransition, sampleAt time.Time) bool {
	if transition.Changed() || ts.LastHistoryAt.IsZero() || transition.NewStatus != domain.StatusDown {
		ts.LastHistoryAt = sampleAt
		return true
	}

	maxSeconds := s.cfg.Ping.IntervalDownMaxSeconds
	if maxSeconds <= 0 || ts.NextProbeAt.IsZero() {
		ts.LastHistoryAt = sampleAt
		return true
	}

	coverageEnd := ts.LastHistoryAt.Add(time.Duration(maxSeconds) * time.Second)
	if !sampleAt.Before(coverageEnd) || ts.NextProbeAt.After(coverageEnd) {
		ts.LastHistoryAt = sampleAt
		return true
	}
	return false
}

func (s *Scheduler) notifyCriticalStatusChange(ctx context.Context, targetID int64, ip string, transition StateTransition, timestamp time.Time) {
	if s.notifier == nil || !s.notifier.Enabled() || !transition.StatusChanged() {
		return
	}

	devices, err := s.store.DevicesForTarget(ctx, targetID)
	if err != nil {
		log.Printf("sched: failed to lookup devices for target %d critical callback: %v", targetID, err)
		return
	}

	for _, dev := range devices {
		if !dev.IsCritical || dev.NotificationsMuted {
			continue
		}
		s.notifier.NotifyCriticalStatusChangeAsync(ctx, alerts.StatusChangeEvent{
			Device:      dev,
			TargetID:    targetID,
			IP:          ip,
			PrevStatus:  transition.OldStatus,
			NewStatus:   transition.NewStatus,
			PrevQuality: transition.OldQuality,
			NewQuality:  transition.NewQuality,
			Timestamp:   timestamp,
		})
	}
}

func (s *Scheduler) revertTargetTransition(ts *TargetState, idLabel string) (string, domain.QualityLevel, bool) {
	s.statesMu.Lock()
	reverted := ts.RevertLastTransition()
	status := ts.Status
	quality := ts.Quality
	s.statesMu.Unlock()
	if !reverted {
		return status, quality, false
	}

	metrics.TargetStatus.WithLabelValues(idLabel, ts.IP).Set(float64(domain.StatusToInt(status)))
	metrics.TargetQuality.WithLabelValues(idLabel, ts.IP).Set(float64(domain.QualityToInt(quality)))
	return status, quality, true
}

func recordPingHistorySample(
	record func(db.PingSample),
	targetID int64,
	result ProbeResult,
	status string,
	quality domain.QualityLevel,
	evidence SampleEvidence,
	thresholds Thresholds,
) {
	if record == nil {
		return
	}

	// ping_history.quality has no UNKNOWN value — NULL already means "evidence
	// unavailable", which is what an unclassified (still-warming-up) target is.
	qualityStr := string(quality)
	if quality == domain.QualityUnknown {
		qualityStr = ""
	}

	record(db.PingSample{
		TargetID:         targetID,
		Status:           status,
		LatencyMs:        result.AvgLatency,
		PacketLossPct:    float32(result.LossPct),
		JitterMs:         result.JitterMs,
		CheckedAt:        result.Time,
		Quality:          qualityStr,
		ReasonCode:       evidence.ReasonCode,
		ThresholdVersion: thresholds.VersionHash(),
		EffLossPct:       float32(thresholds.LossPct),
		EffBadLossPct:    float32(thresholds.BadLossPct),
		EffJitterMs:      float32(thresholds.JitterMs),
		EffBadJitterMs:   float32(thresholds.BadJitterMs),
		EffSuccessPct:    float32(thresholds.SuccessPct),
	})
}

func pingHistoryStatusForResult(result ProbeResult, stateStatus string, thresholds Thresholds) string {
	switch stateStatus {
	case domain.StatusUp, domain.StatusDown, domain.StatusFlickering, domain.StatusUnknown:
		return stateStatus
	}

	successPct := result.SuccessRate * 100
	if result.SuccessRate <= 0 {
		return domain.StatusDown
	}
	if successPct < thresholds.SuccessPct || result.LossPct >= thresholds.LossPct {
		return domain.StatusFlickering
	}
	return domain.StatusUp
}

func (s *Scheduler) flushPingHistory(ctx context.Context, rows []db.PingSample) {
	if len(rows) == 0 {
		return
	}

	// Storage-budget guard: when raw history is at its byte budget, drop this
	// sweep's samples instead of writing them. Prometheus and live device status
	// are already updated; only the optional raw history detail pauses.
	if gate := s.historyGate.Load(); gate != nil && (*gate)() {
		metrics.PingHistorySamplesDroppedTotal.Add(float64(len(rows)))
		s.logHistoryPauseThrottled(len(rows))
		return
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancel()
	if err := s.store.WritePingHistoryBatch(persistCtx, rows); err != nil {
		log.Printf("sched: failed to write %d ping history samples: %v", len(rows), err)
	}
}

// logHistoryPauseThrottled logs the paused-write condition at most once a minute
// so a sustained over-budget state does not flood the log every sweep.
func (s *Scheduler) logHistoryPauseThrottled(dropped int) {
	now := time.Now().UnixNano()
	last := s.historyPauseLoggedAt.Load()
	if now-last < int64(time.Minute) {
		return
	}
	if s.historyPauseLoggedAt.CompareAndSwap(last, now) {
		log.Printf("sched: ping_history writes paused by storage-budget guard; discarded %d samples this sweep (live status and Prometheus unaffected)", dropped)
	}
}

func (s *Scheduler) resolveOneBefore(ctx context.Context, targetIP string) (*domain.OneBefore, error) {
	address, err := ping.TraceOneBefore(ctx, targetIP, oneBeforeTraceMaxHops, oneBeforeTraceTimeoutMs)
	if err != nil {
		return nil, err
	}
	if address == "" {
		return nil, nil
	}

	info := &domain.OneBefore{
		Address:     address,
		IsFlapping:  false,
		IsMonitored: false,
	}

	hopTarget, err := s.store.FindTargetByIP(ctx, address)
	if err != nil {
		return info, err
	}
	if hopTarget == nil {
		return info, nil
	}

	info.IsMonitored = true
	info.Status = hopTarget.LastStatus
	info.IsFlapping = hopTarget.LastStatus == domain.StatusFlickering
	hopTargetID := hopTarget.ID
	info.TargetID = &hopTargetID

	return info, nil
}

func (s *Scheduler) syncTargets(ctx context.Context) {
	targets := s.store.ListTargetsCached(ctx)
	s.buildCycleStates(targets)

	s.statesMu.Lock()
	count := len(s.states)
	s.statesMu.Unlock()
	log.Printf("sched: initialized %d target states", count)
}

func (s *Scheduler) buildCycleStates(targets []domain.Target) []*TargetState {
	s.statesMu.Lock()
	defer s.statesMu.Unlock()

	cycleStates := make([]*TargetState, 0, len(targets))
	currentIDs := make(map[int64]struct{}, len(targets))
	for _, t := range targets {
		currentIDs[t.ID] = struct{}{}
		ts, ok := s.states[t.ID]
		if !ok {
			ts = NewTargetState(t.ID, t.IP, t.LastStatus, t.LastQuality, s.thresholdsForTarget(t))
			ts.NextProbeAt = time.Now() // new targets are probed immediately
			s.states[t.ID] = ts
		}
		cycleStates = append(cycleStates, ts)
	}

	for id := range s.states {
		if _, ok := currentIDs[id]; !ok {
			delete(s.states, id)
		}
	}

	return cycleStates
}

func (s *Scheduler) targetCount() int {
	s.statesMu.RLock()
	defer s.statesMu.RUnlock()
	return len(s.states)
}

func (s *Scheduler) thresholdsForTarget(target domain.Target) Thresholds {
	thresholds := s.cfg.Ping.Thresholds
	if override, ok := s.cfg.Ping.Overrides[target.IP]; ok {
		thresholds = thresholds.WithOverride(override)
	}
	return ThresholdsFromConfig(thresholds)
}

func ThresholdsFromConfig(thresholds config.PingThresholds) Thresholds {
	return Thresholds{
		LossPct:                      thresholds.LossPct,
		BadLossPct:                   thresholds.BadLossPct,
		JitterMs:                     thresholds.JitterMs,
		BadJitterMs:                  thresholds.BadJitterMs,
		SuccessPct:                   thresholds.SuccessPct,
		LatencyDriftPct:              thresholds.LatencyDriftPct,
		BadLatencyDriftPct:           thresholds.BadLatencyDriftPct,
		WindowSize:                   thresholds.WindowSize,
		StreakUpToFlick:              thresholds.StreakUpToFlick,
		StreakFlickToUp:              thresholds.StreakFlickToUp,
		StreakFlickToDown:            thresholds.StreakFlickToDown,
		StreakDownToFlick:            thresholds.StreakDownToFlick,
		QualityDegradeStreak:         thresholds.QualityDegradeStreak,
		QualityRecoveryStreak:        thresholds.QualityRecoveryStreak,
		DownAfterConsecutiveFailures: thresholds.EffectiveDownAfterConsecutiveFailures(),
		DownAfterNoSuccessSeconds:    thresholds.EffectiveDownAfterNoSuccessSeconds(),
		CapQualityByStatus:           thresholds.EffectiveCapQualityByStatus(),
		FlickToUpProbes:              thresholds.FlickToUpProbes,
	}
}

func idStr(id int64) string {
	return strconv.FormatInt(id, 10)
}

func (s *Scheduler) Health(now time.Time) HealthStatus {
	if now.IsZero() {
		now = time.Now()
	}

	status := HealthStatus{
		Running:        s.running.Load(),
		StartedAt:      loadUnixNanoTime(s.startedAt.Load()),
		LastProgressAt: loadUnixNanoTime(s.progressAt.Load()),
		StaleAfter:     s.staleAfter(),
	}

	switch {
	case !status.Running:
		status.Healthy = false
		status.Reason = "scheduler not running"
	case status.LastProgressAt.IsZero():
		status.Healthy = false
		status.Reason = "scheduler has not reported progress"
	case now.Sub(status.LastProgressAt) > status.StaleAfter:
		status.Healthy = false
		status.Reason = fmt.Sprintf("scheduler stalled for %s", now.Sub(status.LastProgressAt).Round(time.Second))
	default:
		status.Healthy = true
	}

	return status
}

func (s *Scheduler) staleAfter() time.Duration {
	// Use the DOWN interval (longest cadence) × 6 so healthy schedulers never
	// look stale even when most targets are quiet.
	maxInterval := time.Duration(s.currentIntervals().DownMaxSec) * time.Second
	if maxInterval <= 0 {
		maxInterval = 20 * time.Second
	}
	staleAfter := maxInterval * 6
	if staleAfter < 2*time.Minute {
		staleAfter = 2 * time.Minute
	}
	return staleAfter
}

func (s *Scheduler) markRunning(now time.Time) {
	s.running.Store(true)
	unixNano := now.UnixNano()
	s.startedAt.CompareAndSwap(0, unixNano)
	s.progressAt.Store(unixNano)
}

func (s *Scheduler) markStopped() {
	s.running.Store(false)
}

func (s *Scheduler) markProgress(now time.Time) {
	s.progressAt.Store(now.UnixNano())
}

func loadUnixNanoTime(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(0, v)
}
