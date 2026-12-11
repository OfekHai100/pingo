package resource

import (
	"context"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"pinger/backend/internal/metrics"
)

// Appliers are the knob setters the governor drives. Any may be nil (skipped).
type Appliers struct {
	SetMemoryLimitBytes   func(int64) // GOMEMLIMIT via runtime/debug.SetMemoryLimit
	SetGOMAXPROCS         func(int)   // runtime.GOMAXPROCS
	SetWorkers            func(int)   // scheduler effective worker count (W)
	SetBurst              func(int)   // scheduler effective burst
	SetAppDataBudgetBytes func(int64) // storage-guard dynamic budget; 0 = use static config
}

// Providers are the inputs the governor samples. Nil fields get safe defaults.
type Providers struct {
	Sensor     func(dataPath string) (HostStats, error) // default SenseHost
	ProcessRSS func() int64                             // default: runtime memstats
	DBBytes    func(ctx context.Context) int64          // disk usage U (DB size); default 0
}

// GovernorConfig is the resolved configuration for one governor.
type GovernorConfig struct {
	Enabled                bool
	DataPath               string
	PollInterval           time.Duration
	MaxWorkers             int   // ping.workers ceiling
	MaxBurst               int   // ping.burst ceiling
	AppDataBudgetCeilBytes int64 // rollup.app_data_budget_gb ceiling; 0 disables disk management
	Settings               Settings
}

// Governor senses the host on an interval and applies resource budgets so the
// app's footprint stays a share of the machine. It reuses the storage-budget
// guard (disk) and adaptive intervals (via worker count) as enforcers.
type Governor struct {
	cfg       GovernorConfig
	providers Providers
	appliers  Appliers
	last      atomic.Pointer[Budgets]
}

// StartGovernor wires and launches the governor. When disabled it only records
// the off state and returns. When enabled it runs one synchronous evaluation
// (so boot-derived values apply before the scheduler ramps up) then ticks.
func StartGovernor(
	ctx context.Context,
	workers *sync.WaitGroup,
	cfg GovernorConfig,
	providers Providers,
	appliers Appliers,
) *Governor {
	g := &Governor{cfg: cfg, providers: providers, appliers: appliers}
	if g.providers.Sensor == nil {
		g.providers.Sensor = SenseHost
	}
	if g.providers.ProcessRSS == nil {
		g.providers.ProcessRSS = defaultProcessRSS
	}
	if g.providers.DBBytes == nil {
		g.providers.DBBytes = func(context.Context) int64 { return 0 }
	}

	setBool(metrics.ResourceEnabled, cfg.Enabled)
	if !cfg.Enabled {
		return g
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Minute
		g.cfg.PollInterval = cfg.PollInterval
	}

	g.evaluate(ctx)
	workers.Add(1)
	go func() {
		defer workers.Done()
		g.run(ctx)
	}()
	return g
}

// LastBudgets returns the most recently applied plan (nil before the first tick).
func (g *Governor) LastBudgets() *Budgets {
	return g.last.Load()
}

func (g *Governor) run(ctx context.Context) {
	ticker := time.NewTicker(g.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.evaluate(ctx)
		}
	}
}

func (g *Governor) evaluate(ctx context.Context) {
	host, err := g.providers.Sensor(g.cfg.DataPath)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("resource: host sense failed (keeping last budgets): %v", err)
		}
		return
	}

	in := Inputs{
		Host:                   host,
		ProcessRSSBytes:        g.providers.ProcessRSS(),
		AppDataUsageBytes:      g.providers.DBBytes(ctx),
		MaxWorkers:             g.cfg.MaxWorkers,
		MaxBurst:               g.cfg.MaxBurst,
		AppDataBudgetCeilBytes: g.cfg.AppDataBudgetCeilBytes,
		Settings:               g.cfg.Settings,
	}
	b := ComputeBudgets(in)

	g.apply(b)
	publishResourceMetrics(host, b)
	g.logChanges(host, b)
	g.last.Store(&b)
}

func (g *Governor) apply(b Budgets) {
	if g.appliers.SetMemoryLimitBytes != nil && b.GomemlimitBytes > 0 {
		g.appliers.SetMemoryLimitBytes(b.GomemlimitBytes)
	}
	if g.appliers.SetGOMAXPROCS != nil && b.Gomaxprocs > 0 {
		g.appliers.SetGOMAXPROCS(b.Gomaxprocs)
	}
	if g.appliers.SetWorkers != nil && b.Workers > 0 {
		g.appliers.SetWorkers(b.Workers)
	}
	if g.appliers.SetBurst != nil && b.Burst > 0 {
		g.appliers.SetBurst(b.Burst)
	}
	if g.appliers.SetAppDataBudgetBytes != nil {
		// 0 means "no override" — the storage guard falls back to its static config.
		g.appliers.SetAppDataBudgetBytes(b.AppDataBudgetBytes)
	}
}

func (g *Governor) logChanges(host HostStats, b Budgets) {
	prev := g.last.Load()
	meaningful := prev == nil ||
		crossedBand(prev.Workers, b.Workers) ||
		crossedBand64(prev.GomemlimitBytes, b.GomemlimitBytes) ||
		crossedBand64(prev.AppDataBudgetBytes, b.AppDataBudgetBytes) ||
		prev.Gomaxprocs != b.Gomaxprocs ||
		prev.Burst != b.Burst ||
		prev.Shedding != b.Shedding ||
		prev.MinViableBreached != b.MinViableBreached

	if meaningful {
		log.Printf(
			"resource: applied workers=%d burst=%d gomaxprocs=%d gomemlimit=%dMiB ram_budget=%dMiB app_data_budget=%dMiB (host: cpu=%d ram_avail=%dMiB/%dMiB disk_free=%dMiB/%dMiB)",
			b.Workers, b.Burst, b.Gomaxprocs,
			b.GomemlimitBytes/(1<<20), b.RAMBudgetBytes/(1<<20), b.AppDataBudgetBytes/(1<<20),
			host.NumCPU,
			host.AvailableRAMBytes/(1<<20), host.TotalRAMBytes/(1<<20),
			host.FreeDiskBytes/(1<<20), host.TotalDiskBytes/(1<<20),
		)
	}
	if b.Shedding && (prev == nil || !prev.Shedding) {
		log.Printf("resource: WARNING: RAM load-shed engaged — available RAM below critical margin; parked workers to %d and burst to %d", b.Workers, b.Burst)
	}
	if b.MinViableBreached && (prev == nil || !prev.MinViableBreached) {
		log.Printf("resource: WARNING: host below minimum-viable resources (avail RAM=%dMiB, free disk=%dMiB) — holding smallest safe footprint; reduce targets or add resources",
			host.AvailableRAMBytes/(1<<20), host.FreeDiskBytes/(1<<20))
	}
}

func defaultProcessRSS() int64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	// Memory obtained from the OS and not yet returned: a stable, slightly
	// conservative proxy for resident footprint (P3 replaces with true RSS).
	rss := int64(m.Sys) - int64(m.HeapReleased)
	if rss < 0 {
		rss = int64(m.Sys)
	}
	return rss
}

// crossedBand reports a >=10% change (or any change crossing zero).
func crossedBand(prev, cur int) bool {
	if prev == cur {
		return false
	}
	if prev == 0 || cur == 0 {
		return true
	}
	diff := prev - cur
	if diff < 0 {
		diff = -diff
	}
	return float64(diff)/float64(prev) >= 0.10
}

func crossedBand64(prev, cur int64) bool {
	if prev == cur {
		return false
	}
	if prev == 0 || cur == 0 {
		return true
	}
	diff := prev - cur
	if diff < 0 {
		diff = -diff
	}
	return float64(diff)/float64(prev) >= 0.10
}

type boolGauge interface{ Set(float64) }

func setBool(g boolGauge, v bool) {
	if v {
		g.Set(1)
		return
	}
	g.Set(0)
}

func publishResourceMetrics(host HostStats, b Budgets) {
	metrics.HostTotalRAMBytes.Set(float64(host.TotalRAMBytes))
	metrics.HostAvailableRAMBytes.Set(float64(host.AvailableRAMBytes))
	metrics.HostTotalDiskBytes.Set(float64(host.TotalDiskBytes))
	metrics.HostFreeDiskBytes.Set(float64(host.FreeDiskBytes))
	metrics.HostCPUCount.Set(float64(host.NumCPU))

	metrics.ResourceAppDataBudgetBytes.Set(float64(b.AppDataBudgetBytes))
	metrics.ResourceRAMBudgetBytes.Set(float64(b.RAMBudgetBytes))
	metrics.ResourceGomemlimitBytes.Set(float64(b.GomemlimitBytes))
	metrics.ResourceEffectiveWorkers.Set(float64(b.Workers))
	metrics.ResourceEffectiveBurst.Set(float64(b.Burst))
	metrics.ResourceGomaxprocs.Set(float64(b.Gomaxprocs))
	metrics.ResourceDBMaxConns.Set(float64(b.DBMaxConns))
	setBool(metrics.ResourceShedding, b.Shedding)
	setBool(metrics.ResourceMinViableBreached, b.MinViableBreached)
}
