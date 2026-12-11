package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // embed the IANA timezone DB: air-gapped hosts have no $GOROOT/lib/time/zoneinfo.zip

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"pinger/backend/internal/api"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/hostnet"
	"pinger/backend/internal/logsretention"
	"pinger/backend/internal/metrics"
	"pinger/backend/internal/reports"
	"pinger/backend/internal/resource"
	"pinger/backend/internal/rollup"
	"pinger/backend/internal/sched"
	"pinger/backend/internal/storagewatch"
	"pinger/backend/internal/topology"
	"pinger/backend/internal/ws"
)

func main() {
	// volstat is a separate, minimal HTTP server (mem-reduction-plan.md Step
	// 1's k8s live free-space check) — deliberately bypasses all normal
	// backend startup (config load, DB connection) below.
	if len(os.Args) > 1 && os.Args[1] == "volstat" {
		runVolstat(os.Args[2:])
		return
	}

	// create-admin bootstraps the first admin account (register + approval
	// can't — see admin.go). Like volstat, it bypasses normal server startup.
	if len(os.Args) > 1 && os.Args[1] == "create-admin" {
		runCreateAdmin(os.Args[2:])
		return
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfgPath := "config.yaml"
	if p := os.Getenv("CONFIG_PATH"); p != "" {
		cfgPath = p
	}
	cfg := config.MustLoad(cfgPath)

	metrics.MustRegister()

	// When the resource governor is enabled, size the DB pool to the host once
	// here — before the pool is built. pgx pools cannot be resized after
	// construction, so this is a boot-time decision; the governor continues to
	// own the live knobs (workers / GOMEMLIMIT / GOMAXPROCS / burst).
	govCfg := resourceGovernorConfig(cfg)
	sizeDBPoolToHost(&cfg.DB, govCfg)

	// Open never panics: if Postgres is unreachable (or its volume is down),
	// pg is still a usable *db.Store — every method it exposes that's
	// reachable from the always-on path below (scheduler, hub, healthz)
	// tolerates a missing pool and returns db.ErrUnavailable instead of
	// panicking. The app boots in degraded mode (core ping/scheduler/status
	// only) and a background watcher keeps retrying; see reconnect.go.
	pg, dbErr := db.Open(cfg.DB)
	if dbErr != nil {
		log.Printf("db: starting in DEGRADED MODE (core monitoring only, no persistence): %v", dbErr)
	}
	defer pg.Close()
	pg.ConfigureTargetFallback(cfg.DB.TargetsCachePath, db.StaticTargetsFromConfig(cfg.FallbackTargets))

	hub := ws.NewHub(rootCtx, pg, cfg.Server.WSWriteBuffer, cfg.Server.WSReadBuffer)
	scheduler := sched.NewScheduler(pg, hub, cfg)
	var workers sync.WaitGroup

	workers.Add(1)
	go func() {
		defer workers.Done()
		hub.Run()
	}()

	workers.Add(1)
	go func() {
		defer workers.Done()
		scheduler.Run(rootCtx)
	}()

	// Host-network-disconnection monitor: distinguishes the host itself
	// losing its own gateway/domain connectivity from a genuine
	// all-devices-down outage. Enabled by default on Windows (opt out via
	// host_network.enabled: false); StartMonitor always returns a non-nil,
	// safely-inert Monitor when disabled or on a non-Windows GOOS, so it's
	// always safe to wire in. Passed the full cfg (not just cfg.HostNetwork)
	// so the gateway/domain-controller pseudo-targets are probed with the
	// exact same ping.burst/timeout_ms/thresholds every real device uses.
	hostNetworkMonitor := hostnet.StartMonitor(rootCtx, &workers, cfg, hub, scheduler, pg)
	// While the host itself can't reach its default gateway, every device
	// probe would fail for that reason alone — freeze probing entirely
	// rather than let ~all devices cascade into false DOWN transitions (and
	// the resulting alert/history/WS-broadcast flood). A disabled/inactive
	// monitor's IsGatewayDown always returns false, so this is a no-op when
	// host_network is off or unsupported (non-Windows).
	//
	// Exception: a device configured at the gateway/domain-controller's own
	// IP is exempted from the freeze — its DOWN status IS the signal this
	// monitor exists to surface, not the false-positive noise every other
	// device's probe would produce right now.
	scheduler.SetHostNetworkFreezeGate(func(ip string) bool {
		return hostNetworkMonitor.IsGatewayDown() && !hostNetworkMonitor.IsMonitoredIP(ip)
	})

	// retention is a stable handle to the (possibly not-yet-created)
	// PingHistoryRetentionController: RetentionStatus()/HistoryWritePaused()/
	// SetAppDataBudgetBytes() all forward to the real controller once
	// startDBDependentWorkers below creates one, and degrade to safe zero
	// values until then. This lets the scheduler, resource governor, and
	// admin API be wired once, unconditionally, and still promote correctly
	// when a currently-unreachable DB connects later without a restart.
	retention := &retentionHolder{}
	scheduler.SetHistoryWriteGate(retention.HistoryWritePaused)

	// Resource governor: when enabled, sense the host and cap our footprint to a
	// share of its disk/RAM/CPU. It drives GOMEMLIMIT/GOMAXPROCS directly and
	// reuses the existing enforcers — the scheduler (effective workers/burst →
	// adaptive intervals) and the storage guard (dynamic app_data budget). Off by
	// default: a disabled governor only publishes pinger_resource_enabled=0 and
	// never senses, so behaviour is unchanged. See docs/resource-auto-tuning-plan.md.
	// Runs unconditionally (not deferred): GetStorageStats degrades to 0 and
	// retention's setter is a no-op until the DB-dependent workers below start.
	resource.StartGovernor(rootCtx, &workers, govCfg,
		resource.Providers{
			DBBytes: func(ctx context.Context) int64 {
				stats, err := pg.GetStorageStats(ctx)
				if err != nil {
					return 0
				}
				return stats.DatabaseBytes
			},
		},
		resource.Appliers{
			SetMemoryLimitBytes:   func(b int64) { debug.SetMemoryLimit(b) },
			SetGOMAXPROCS:         func(n int) { runtime.GOMAXPROCS(n) },
			SetWorkers:            scheduler.SetEffectiveWorkers,
			SetBurst:              scheduler.SetEffectiveBurst,
			SetAppDataBudgetBytes: retention.SetAppDataBudgetBytes,
		},
	)

	// reports.NewStorage only touches the filesystem (report artifact
	// directory), never the DB — safe to create unconditionally so artifact
	// download/delete/zip handlers work as soon as they're reachable,
	// independent of DB timing. The DB-backed report workers/schedule
	// runner/retention below are deferred like everything else that needs a
	// live pool.
	var reportStorage *reports.Storage
	if cfg.Report.EffectiveEnabled() {
		reportStorage = reports.NewStorage(cfg.Report.StoragePath)
	} else {
		log.Printf("reports: report.enabled=false — worker pool, schedule runner, and retention worker are not started")
	}

	// startDBDependentWorkers brings up every subsystem that genuinely
	// requires a live Postgres connection (migrations, ping_history
	// rollup/retention/compaction, topology/logs retention, report
	// workers) — none of it is safe to run against a nil pool. Called
	// synchronously below if Open succeeded, or once by the reconnect
	// watcher (reconnect.go) the first time a later connection attempt
	// succeeds; either way it runs at most once per process.
	startDBDependentWorkers := func(ctx context.Context) {
		pg.RunMigrations(ctx)

		// Must run before EnsureCurrentAndNextPartitions and before the
		// scheduler starts writing (see MigrateISOWeekPartitions doc
		// comment) - fatal on failure, like RunMigrations, rather than a
		// soft warning: proceeding with legacy ISO-week partitions still
		// attached would make the very next EnsurePartition call below fail
		// too (its Sunday-week range would overlap the still-attached
		// legacy partition), so there is no safe degraded mode to continue
		// in — but note this only runs once we've already confirmed a live
		// connection, so a failure here is a real schema problem, not a
		// connectivity one.
		if err := pg.MigrateISOWeekPartitions(ctx); err != nil {
			log.Fatalf("db: failed to migrate legacy ISO-week ping_history partitions: %v", err)
		}
		if err := pg.EnsureCurrentAndNextPartitions(ctx); err != nil {
			log.Printf("warning: failed to ensure partitions: %v", err)
		}

		retentionController := rollup.StartPingHistoryRetention(
			ctx,
			&workers,
			pg,
			cfg.Rollup,
			func() rollup.ProbeRateSnapshot {
				status := scheduler.AdaptiveStatus()
				return rollup.ProbeRateSnapshot{
					TargetCount:       status.TargetCount,
					UpCount:           status.StatusCounts.Up,
					FlickeringCount:   status.StatusCounts.Flickering,
					DownCount:         status.StatusCounts.Down,
					UpSeconds:         status.Effective.UpSec,
					FlickeringSeconds: status.Effective.FlickSec,
					DownMinSeconds:    status.Effective.DownMinSec,
					DownMaxSeconds:    status.Effective.DownMaxSec,
				}
			},
		)
		retention.set(retentionController)
		storagewatch.Start(ctx, &workers, pg, cfg.Rollup.PingHistoryRetentionDays)

		// Auto-created (correlated-outage) topologies are frozen snapshots of
		// ping-history-derived events; once that history ages past the current
		// effective retention window, keep only ones the user explicitly saved.
		topology.StartRetentionWorker(ctx, &workers, pg, func() int {
			return retentionController.RetentionStatus().EffectiveRetentionDays
		})

		// mem-reduction-plan.md Step 6: bounds logs table regrowth on a rolling
		// window (user decision: 180d status_change / 90d audit); Step 0's
		// one-time VACUUM FULL addresses the pre-existing bloat.
		logsretention.StartRetentionWorker(ctx, &workers, pg, logsretention.Config{
			StatusChangeRetentionDays: cfg.Logs.StatusChangeRetentionDays,
			AuditRetentionDays:        cfg.Logs.AuditRetentionDays,
		})

		if cfg.Rollup.Enable {
			rollupJob := rollup.NewRollupJob(pg, cfg)
			workers.Add(1)
			go func() {
				defer workers.Done()
				rollupJob.Start(ctx)
			}()
			// Backfill analytics on startup. Today is processed first so intraday
			// Grafana panels show data immediately; historical days follow.
			workers.Add(1)
			go func() {
				defer workers.Done()
				today := time.Now()
				log.Printf("rollup: computing today's intraday rollup (%s)", today.Format("2006-01-02"))
				if err := rollupJob.BackfillAnalytics(ctx, today, today); err != nil {
					log.Printf("rollup: intraday backfill error: %v", err)
				} else {
					log.Printf("rollup: intraday rollup complete")
				}
				// Historical backfill (30 days back through yesterday).
				from := time.Now().AddDate(0, 0, -30)
				to := time.Now().AddDate(0, 0, -1)
				log.Printf("rollup: starting historical backfill (%s → %s)",
					from.Format("2006-01-02"), to.Format("2006-01-02"))
				if err := rollupJob.BackfillAnalytics(ctx, from, to); err != nil {
					log.Printf("rollup: historical backfill error: %v", err)
				} else {
					log.Printf("rollup: historical backfill complete")
				}
			}()
		}

		if cfg.Report.EffectiveEnabled() {
			reports.StartWorkers(ctx, &workers, cfg.Report.WorkerCount, pg, reportStorage, cfg)
			reports.StartStaleJobRecovery(ctx, &workers, pg)

			// Schedule runner: fires recurring report schedules at their due times.
			// Not started when reports are disabled — a fired schedule would just
			// enqueue a job no worker will ever process.
			delivery := reports.NewAdapter(reports.DeliveryConfig{
				WebhookURL: cfg.Report.Delivery.WebhookURL,
			})
			reports.StartScheduleRunner(ctx, &workers, pg, cfg, delivery)

			// Retention worker: purges expired report artifacts and DB rows.
			if cfg.Report.RetentionDays > 0 {
				reports.StartRetentionWorker(ctx, &workers, pg, reportStorage)
			}
		}
	}

	// MonitorHealth runs for the life of the process either way: if we're not
	// connected yet, it retries until startDBDependentWorkers can run (once);
	// if we're already connected, it keeps Available() accurate (and
	// therefore requireDB / the WS hub's degraded broadcast correct) across a
	// later live disconnect and recovery — Postgres going down mid-run must
	// degrade the app the same way an unreachable DB at boot does, and come
	// back on its own once Postgres is reachable again, with no restart.
	onFirstConnect := startDBDependentWorkers
	if pg.Available() {
		startDBDependentWorkers(rootCtx)
		onFirstConnect = nil
	}
	workers.Add(1)
	go func() {
		defer workers.Done()
		pg.MonitorHealth(rootCtx, cfg.DB, onFirstConnect)
	}()

	r := gin.Default()

	r.GET("/healthz", healthzHandler(rootCtx, pg, scheduler, hub))

	if cfg.Prometheus.Enable {
		r.GET(cfg.Prometheus.Path, gin.WrapH(promhttp.Handler()))
	}

	api.Register2(r, pg, hub, cfg, reportStorage, scheduler, retention, hostNetworkMonitor)

	// Serve frontend static files (production)
	if distDir := resolveFrontendDist(); distDir != "" {
		log.Printf("serving frontend from %s", distDir)
		r.Static("/assets", filepath.Join(distDir, "assets"))
		indexPath := filepath.Join(distDir, "index.html")
		r.NoRoute(func(c *gin.Context) {
			// Root-level dist files (favicon.png, logo.png, ...) live outside
			// the /assets mount; serve them by name before the SPA fallback.
			// Only the path's final element is used, so traversal can't
			// escape the dist root.
			if name := path.Base(c.Request.URL.Path); name != "/" && name != "." {
				candidate := filepath.Join(distDir, name)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					c.File(candidate)
					return
				}
			}
			c.File(indexPath)
		})
	}

	server := &http.Server{
		Addr:    cfg.Server.Addr,
		Handler: r,
		BaseContext: func(net.Listener) context.Context {
			return rootCtx
		},
	}
	serverErr := make(chan error, 1)

	log.Printf("listening on %s", cfg.Server.Addr)
	go func() {
		err := server.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			serverErr <- nil
			return
		}
		serverErr <- err
	}()

	select {
	case <-rootCtx.Done():
		log.Printf("shutdown signal received: %v", rootCtx.Err())
	case err := <-serverErr:
		if err != nil {
			log.Printf("http server failed: %v", err)
		}
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	hub.Shutdown(shutdownCtx)

	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("http shutdown error: %v", err)
	}

	workers.Wait()
}

// resolveFrontendDist locates the built frontend. Priority: the
// PINGER_FRONTEND_DIR env var; frontend/dist next to the executable (Docker:
// /app/pinger + /app/frontend/dist); frontend/dist one level above the
// executable (installed layout bin/pinger + frontend/dist, and a repo
// checkout's backend/pinger.exe + frontend/dist); finally CWD-relative
// frontend/dist (previous behavior). Exe-relative candidates make the lookup
// independent of CWD, which is arbitrary under service managers. Returns ""
// when no dist exists, in which case no static routes are mounted (dev with
// Vite serving the frontend).
func resolveFrontendDist() string {
	var candidates []string
	if p := os.Getenv("PINGER_FRONTEND_DIR"); p != "" {
		candidates = append(candidates, p)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "frontend", "dist"),
			filepath.Join(exeDir, "..", "frontend", "dist"),
		)
	}
	candidates = append(candidates, filepath.Join("frontend", "dist"))
	for _, dir := range candidates {
		if info, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(dir)
			if err != nil {
				return dir
			}
			return abs
		}
	}
	return ""
}

// resourceGovernorConfig translates the static YAML resource block (plus the
// ping/rollup ceilings the governor must respect) into the resolved numeric
// GovernorConfig the resource package consumes. MB/GB knobs become bytes here so
// the budget math stays in one unit. ping.workers / ping.burst /
// rollup.app_data_budget_gb act as the hard upper bounds the governor cannot
// exceed; app_data_budget_gb=0 leaves disk management off.
// sizeDBPoolToHost overrides the DB pool size with a host-derived value when the
// resource governor is enabled. pgx pools are fixed at construction, so the pool
// is sized once here from the same budget math the governor uses live; the
// configured db.max_conns acts as the ceiling. No-op when the governor is off or
// the host cannot be sensed (the configured value stands).
func sizeDBPoolToHost(dbCfg *config.DBConfig, gcfg resource.GovernorConfig) {
	if !gcfg.Enabled {
		return
	}
	host, err := resource.SenseHost(gcfg.DataPath)
	if err != nil {
		log.Printf("db: host sense for pool sizing failed (using configured max_conns=%d): %v", dbCfg.MaxConns, err)
		return
	}
	plan := resource.ComputeBudgets(resource.Inputs{
		Host:                   host,
		MaxWorkers:             gcfg.MaxWorkers,
		MaxBurst:               gcfg.MaxBurst,
		AppDataBudgetCeilBytes: gcfg.AppDataBudgetCeilBytes,
		Settings:               gcfg.Settings,
	})
	if plan.DBMaxConns <= 0 {
		return
	}
	log.Printf("db: pool sized to host: max_conns=%d min_conns=%d (ceiling=%d, cpu=%d, ram_avail=%dMiB/%dMiB)",
		plan.DBMaxConns, plan.DBMinConns, dbCfg.MaxConns,
		host.NumCPU, host.AvailableRAMBytes>>20, host.TotalRAMBytes>>20)
	dbCfg.MaxConns = plan.DBMaxConns
	dbCfg.MinConns = plan.DBMinConns
}

func resourceGovernorConfig(cfg *config.Config) resource.GovernorConfig {
	const mb, gb = int64(1) << 20, int64(1) << 30
	r := cfg.Resource
	return resource.GovernorConfig{
		Enabled:                r.Enabled,
		DataPath:               r.DataPath,
		PollInterval:           time.Duration(r.PollIntervalSeconds) * time.Second,
		MaxWorkers:             cfg.Ping.Workers,
		MaxBurst:               cfg.Ping.Burst,
		AppDataBudgetCeilBytes: int64(cfg.Rollup.AppDataBudgetGB) * gb,
		Settings: resource.Settings{
			DiskShareTotal:  r.Disk.ShareOfTotal,
			DiskShareAvail:  r.Disk.ShareOfAvailable,
			DiskMarginBytes: int64(r.Disk.MarginGB) * gb,
			DiskFloorBytes:  int64(r.Disk.FloorMB) * mb,

			RAMShareTotal:        r.RAM.ShareOfTotal,
			RAMShareAvail:        r.RAM.ShareOfAvailable,
			RAMMarginBytes:       int64(r.RAM.MarginMB) * mb,
			RAMCapBytes:          int64(r.RAM.CapMB) * mb,
			GomemlimitFraction:   r.RAM.GomemlimitFraction,
			GomemlimitFloorBytes: int64(r.Floors.GomemlimitMB) * mb,
			PerWorkerBytes:       int64(r.RAM.PerWorkerMB) * mb,
			WorkerRAMShare:       r.RAM.WorkerRAMShare,
			CriticalMarginBytes:  int64(r.RAM.CriticalMarginMB) * mb,

			WorkersPerCPU:      r.CPU.WorkersPerCPU,
			GomaxprocsFraction: r.CPU.GomaxprocsFraction,
			WorkerFloor:        r.Floors.Workers,
			BurstFloor:         r.Floors.Burst,

			DBConnsPerCPU:  r.DB.ConnsPerCPU,
			DBConnFloor:    r.DB.ConnFloor,
			DBMaxConnsCeil: cfg.DB.MaxConns,
			DBPerConnBytes: int64(r.DB.PerConnMB) * mb,
			DBConnRAMShare: r.DB.ConnRAMShare,

			MinViableRAMBytes:  int64(r.MinViable.AvailableRAMMB) * mb,
			MinViableDiskBytes: int64(r.MinViable.FreeDiskMB) * mb,
		},
	}
}
