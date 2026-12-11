package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrUnavailable is returned by Store methods when there is no live database
// connection — Open never managed to connect, MonitorHealth (reconnect.go)
// hasn't succeeded yet, or a connection that was live has since been lost
// (MonitorHealth's periodic ping caught it). Callers on the always-on path
// (scheduler, hub, healthz) already treat a returned error as "log and keep
// going", so this degrades those call sites automatically.
var ErrUnavailable = errors.New("db: not connected (degraded mode)")

type Store struct {
	poolMu sync.RWMutex
	pool   *pgxpool.Pool
	connected atomic.Bool

	// Target list cache (see targets.go). Per-Store so two Store instances
	// backed by different pools (e.g. tests, or a second connection) never
	// share or cross-contaminate each other's cached target list.
	targetCache          []domain.Target
	targetCacheMu        sync.RWMutex
	targetCacheTime      time.Time
	targetCacheVersion   uint64
	targetCacheRefreshMu sync.Mutex

	// Degraded-mode target fallback (see targets_fallback.go). Set once at
	// boot via ConfigureTargetFallback, before any goroutine reads targets —
	// no locking needed.
	targetsCachePath      string
	staticFallbackTargets []domain.Target
}

const migrationAdvisoryLockID int64 = 772904381

// Open attempts to connect to Postgres and returns a usable *Store either
// way: on success its pool is live; on failure the returned Store has no
// pool (Available() reports false) and every DB-touching method returns
// ErrUnavailable instead of panicking, so callers can boot in degraded mode
// rather than exiting. The error is returned for logging, not as a signal
// the Store is unusable.
func Open(cfg config.DBConfig) (*Store, error) {
	s := &Store{}
	pool, err := connect(cfg)
	if err != nil {
		return s, err
	}
	s.setPool(pool)
	return s, nil
}

// MustOpen is Open followed by a panic on failure — used by one-shot CLI
// paths (create-admin) and tests that require a real database to proceed at
// all. The main server boot path uses Open instead so it can degrade.
func MustOpen(cfg config.DBConfig) *Store {
	s, err := Open(cfg)
	if err != nil {
		panic(err.Error())
	}
	return s
}

func connect(cfg config.DBConfig) (*pgxpool.Pool, error) {
	poolConfig, err := buildPoolConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("db: failed to create pool config: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		return nil, fmt.Errorf("db: failed to create pool: %w", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: failed to ping: %w", err)
	}
	log.Printf(
		"db: connected to PostgreSQL (max_conns=%d min_conns=%d max_conn_lifetime=%s max_conn_idle=%s health_check_period=%s)",
		poolConfig.MaxConns,
		poolConfig.MinConns,
		poolConfig.MaxConnLifetime,
		poolConfig.MaxConnIdleTime,
		poolConfig.HealthCheckPeriod,
	)
	return pool, nil
}

// setPool installs a live pool and marks the Store connected. Used by Open
// and by MonitorHealth (reconnect.go) once a connect retry succeeds.
func (s *Store) setPool(pool *pgxpool.Pool) {
	s.poolMu.Lock()
	s.pool = pool
	s.poolMu.Unlock()
	s.connected.Store(true)
}

// Available reports whether the Store currently has a live database
// connection. Safe to call from any goroutine; it's the switch the API
// middleware and the WebSocket hub use to decide whether to serve
// DB-dependent functionality or degrade.
func (s *Store) Available() bool {
	return s.connected.Load()
}

// getPool returns the live pool, or ErrUnavailable if there is none *or*
// MonitorHealth's last check found it unreachable — checking connected here
// (not just pool != nil) makes every guarded method fail fast during a live
// outage instead of blocking on a doomed query against a pool that exists
// but currently can't reach Postgres. Every Store method reachable from the
// always-on path (scheduler/hub/healthz) must go through this instead of
// touching the pool field directly.
func (s *Store) getPool() (*pgxpool.Pool, error) {
	if !s.connected.Load() {
		return nil, ErrUnavailable
	}
	s.poolMu.RLock()
	defer s.poolMu.RUnlock()
	if s.pool == nil {
		return nil, ErrUnavailable
	}
	return s.pool, nil
}

// rawPool returns whatever pool object is installed, ignoring the connected
// flag — unlike getPool, this doesn't treat "installed but currently marked
// unreachable" as absent. Used only by MonitorHealth to tell "no pool
// exists yet" (needs connect()) apart from "a pool exists but its last
// health check failed" (needs a re-ping, not a brand new pool — rebuilding
// one on every failed check would leak the old pool and is unnecessary:
// pgxpool already recovers its own connections once Postgres is back).
func (s *Store) rawPool() *pgxpool.Pool {
	s.poolMu.RLock()
	defer s.poolMu.RUnlock()
	return s.pool
}

func buildPoolConfig(cfg config.DBConfig) (*pgxpool.Config, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, err
	}

	poolConfig.MaxConns = int32(cfg.MaxConns)
	poolConfig.MinConns = int32(cfg.MinConns)
	poolConfig.MaxConnLifetime = time.Duration(cfg.MaxConnLifetimeMinutes) * time.Minute
	poolConfig.MaxConnIdleTime = time.Duration(cfg.MaxConnIdleTimeMinutes) * time.Minute
	poolConfig.HealthCheckPeriod = time.Duration(cfg.HealthCheckPeriodMinutes) * time.Minute

	return poolConfig, nil
}

func (s *Store) Close() {
	if pool, err := s.getPool(); err == nil {
		pool.Close()
	}
}

func (s *Store) Ping(ctx context.Context) error {
	pool, err := s.getPool()
	if err != nil {
		return err
	}
	return pool.Ping(ctx)
}

// Pool returns the live pool, or nil if the Store isn't connected.
func (s *Store) Pool() *pgxpool.Pool {
	pool, _ := s.getPool()
	return pool
}

// RunMigrations requires a live pool — only ever called right after a
// successful Open/reconnect (see main.go / reconnect.go), never on a
// degraded Store, so it keeps its existing panic-on-failure behavior: a
// migration failing against a database we just connected to is a real
// schema problem, not a connectivity one.
func (s *Store) RunMigrations(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	pool, err := s.getPool()
	if err != nil {
		panic(fmt.Sprintf("db: RunMigrations called without a live connection: %v", err))
	}

	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		panic(fmt.Sprintf("db: failed to read migrations dir: %v", err))
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		panic(fmt.Sprintf("db: failed to acquire migration connection: %v", err))
	}

	locked := false
	defer func() {
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			var unlocked bool
			if err := conn.QueryRow(unlockCtx, "SELECT pg_advisory_unlock($1)", migrationAdvisoryLockID).Scan(&unlocked); err != nil {
				log.Printf("db: failed to release migration advisory lock: %v", err)
			} else if !unlocked {
				log.Printf("db: migration advisory lock was not held when release was attempted")
			}
		}
		conn.Release()
	}()

	log.Printf("db: waiting for migration advisory lock %d", migrationAdvisoryLockID)
	_, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationAdvisoryLockID)
	if err != nil {
		panic(fmt.Sprintf("db: failed to acquire migration advisory lock: %v", err))
	}
	locked = true
	log.Printf("db: acquired migration advisory lock %d", migrationAdvisoryLockID)

	_, err = conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`)
	if err != nil {
		panic(fmt.Sprintf("db: failed to create schema_migrations table: %v", err))
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}

		var count int
		err := conn.QueryRow(ctx,
			"SELECT COUNT(*) FROM schema_migrations WHERE filename = $1", entry.Name()).Scan(&count)
		if err != nil {
			panic(fmt.Sprintf("db: failed to check migration %s: %v", entry.Name(), err))
		}
		if count > 0 {
			continue
		}

		data, err := migrationsFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			panic(fmt.Sprintf("db: failed to read migration %s: %v", entry.Name(), err))
		}

		log.Printf("db: applying migration %s", entry.Name())
		// The migration SQL and its schema_migrations marker commit together
		// in one transaction. Before this, a process death between the Exec
		// and the INSERT left a completed migration unmarked; on restart the
		// runner would replay it — harmless for an idempotent
		// CREATE-IF-NOT-EXISTS migration, but a deliberately plain
		// (non-idempotent) migration would then fail with "already exists"
		// on every subsequent startup, permanently blocking boot (migrations
		// run before serving). All 001-053 migrations are plain DDL/DML with
		// no CONCURRENTLY/VACUUM/other statement that cannot run inside a
		// transaction block — verified by grep, not assumed; any future
		// migration needing one of those must use a documented exception
		// here rather than silently breaking this invariant.
		if err := applyMigrationAtomically(ctx, conn, entry.Name(), string(data)); err != nil {
			panic(fmt.Sprintf("db: failed to apply migration %s: %v", entry.Name(), err))
		}
	}
	log.Println("db: migrations complete")
}

// applyMigrationAtomically runs a migration file's SQL and inserts its
// schema_migrations marker inside one transaction, so a crash between the two
// can never leave a completed-but-unmarked migration (see RunMigrations).
func applyMigrationAtomically(ctx context.Context, conn *pgxpool.Conn, filename, sql string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("exec migration sql: %w", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (filename) VALUES ($1)", filename); err != nil {
		return fmt.Errorf("insert schema_migrations marker: %w", err)
	}
	return tx.Commit(ctx)
}
