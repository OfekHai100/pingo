package db

import (
	"context"
	"log"
	"time"

	"pinger/backend/internal/config"
)

// healthCheckInterval is how often MonitorHealth either tries to establish
// the first connection or, once one exists, verifies it's still alive.
// pgxpool has its own internal per-connection HealthCheckPeriod (config.yaml
// db.health_check_period_minutes, minutes-scale) — this is a separate,
// lightweight, seconds-scale liveness flag (Available()) that the API
// middleware and the WebSocket hub gate on, so a fixed short interval is
// worth the extra pings.
const healthCheckInterval = 10 * time.Second

// MonitorHealth keeps a Store's Available() flag accurate for the life of
// the process, covering two distinct cases with one loop:
//
//  1. No pool yet (Open failed at boot, or every attempt since has failed):
//     retries connect(cfg); on success, installs the pool and — the first
//     time only — calls onFirstConnect so the caller can run migrations and
//     start the DB-dependent background workers it deferred at boot.
//  2. A pool already exists (installed here or by a successful Open): pings
//     it to confirm it's still reachable *right now*. Postgres going down
//     mid-run doesn't need a new pool — pgxpool's own connection handling
//     recovers once Postgres is back — but Available() must flip to false
//     the moment a live connection is lost (so requireDB/the WS hub degrade
//     immediately) and back to true the moment it's restored, not just
//     reflect "did we ever connect once".
//
// onFirstConnect may be nil (Store already connected when this is called —
// startDBDependentWorkers already ran synchronously) and is never called
// more than once regardless of how many times the connection drops and
// recovers afterward. Runs until ctx is done.
func (s *Store) MonitorHealth(ctx context.Context, cfg config.DBConfig, onFirstConnect func(context.Context)) {
	ticker := time.NewTicker(healthCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		pool := s.rawPool()
		if pool == nil {
			// No pool at all yet — this is the "never connected" case.
			newPool, connectErr := connect(cfg)
			if connectErr != nil {
				log.Printf("db: still degraded, connect attempt failed: %v", connectErr)
				continue
			}
			log.Printf("db: connected")
			s.setPool(newPool)
			if onFirstConnect != nil {
				onFirstConnect(ctx)
				onFirstConnect = nil
			}
			continue
		}

		// A pool exists — confirm it's actually reachable right now rather
		// than trusting a possibly-stale Available()==true from before an
		// outage started.
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		pingErr := pool.Ping(pingCtx)
		cancel()

		wasAvailable := s.connected.Load()
		if pingErr != nil {
			if wasAvailable {
				log.Printf("db: connection lost, degrading to core-monitoring-only mode: %v", pingErr)
			}
			s.connected.Store(false)
			continue
		}
		if !wasAvailable {
			log.Printf("db: connection restored, resuming full mode")
		}
		s.connected.Store(true)
	}
}
