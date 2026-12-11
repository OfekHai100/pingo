package db

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// openTestPool connects to TEST_DATABASE_URL for a raw pool, without running
// the embedded migration set. Skips when the env var is unset — these tests
// exercise applyMigrationAtomically in isolation and must never run against
// a database holding real data (see mem-reduction-plan.md Step 4: this
// implementation session deliberately did not run RunMigrations against the
// live dev database).
func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping DB integration test")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Fatalf("pool.Ping: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// TestApplyMigrationAtomicallyCommitsSQLAndMarkerTogether verifies the happy
// path: a successful migration's SQL and its schema_migrations marker are
// both visible after applyMigrationAtomically returns.
func TestApplyMigrationAtomicallyCommitsSQLAndMarkerTogether(t *testing.T) {
	// Not t.Parallel(): both tests in this file race on
	// `CREATE TABLE IF NOT EXISTS schema_migrations` against the same test
	// database — Postgres's IF NOT EXISTS check-then-create is not atomic
	// across concurrent sessions and can raise a duplicate pg_type key error.
	pool := openTestPool(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS atomicity_probe_ok`); err != nil {
		t.Fatalf("cleanup atomicity_probe_ok: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DROP TABLE IF EXISTS atomicity_probe_ok`)                      //nolint:errcheck
		pool.Exec(context.Background(), `DELETE FROM schema_migrations WHERE filename = 'test_ok.sql'`) //nolint:errcheck
	})

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	const filename = "test_ok.sql"
	if err := applyMigrationAtomically(ctx, conn, filename, `CREATE TABLE atomicity_probe_ok (id INT)`); err != nil {
		t.Fatalf("applyMigrationAtomically: %v", err)
	}

	var markerCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE filename = $1`, filename).Scan(&markerCount); err != nil {
		t.Fatalf("query marker: %v", err)
	}
	if markerCount != 1 {
		t.Errorf("schema_migrations marker count = %d, want 1", markerCount)
	}

	var tableExists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'atomicity_probe_ok')`).Scan(&tableExists); err != nil {
		t.Fatalf("query table existence: %v", err)
	}
	if !tableExists {
		t.Error("atomicity_probe_ok table was not created")
	}
}

// TestApplyMigrationAtomicallyRollsBackBothOnFailure is the atomicity
// regression test for the bug this fix closes: before it, the migration SQL
// and the marker INSERT were two separate statements, so a process death (or
// any failure) between them could leave a completed-but-unmarked migration —
// which, for a deliberately non-idempotent CREATE TABLE (no IF NOT EXISTS,
// as migration 054 uses on purpose), would permanently brick boot on replay.
// This simulates that failure with a migration whose SQL partially succeeds
// (creates one table) and then fails (a second, invalid statement) inside
// the same string passed to Exec, and verifies BOTH the partial DDL and the
// marker are absent afterward — a real crash mid-transaction and a SQL error
// mid-transaction give Postgres the identical rollback guarantee, so this is
// a faithful proxy for "kill between exec and marker insert."
func TestApplyMigrationAtomicallyRollsBackBothOnFailure(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS atomicity_probe_partial`); err != nil {
		t.Fatalf("cleanup atomicity_probe_partial: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DROP TABLE IF EXISTS atomicity_probe_partial`)                           //nolint:errcheck
		pool.Exec(context.Background(), `DELETE FROM schema_migrations WHERE filename = 'test_partial_fail.sql'`) //nolint:errcheck
	})

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer conn.Release()

	const filename = "test_partial_fail.sql"
	// First statement succeeds; second is invalid SQL, forcing the whole
	// multi-statement Exec (and therefore the wrapping transaction) to fail.
	badSQL := `CREATE TABLE atomicity_probe_partial (id INT); THIS IS NOT VALID SQL;`
	if err := applyMigrationAtomically(ctx, conn, filename, badSQL); err == nil {
		t.Fatal("expected applyMigrationAtomically to return an error for invalid SQL")
	}

	var markerCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE filename = $1`, filename).Scan(&markerCount); err != nil {
		t.Fatalf("query marker: %v", err)
	}
	if markerCount != 0 {
		t.Errorf("schema_migrations marker count = %d, want 0 (failed migration must leave no marker)", markerCount)
	}

	var tableExists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'atomicity_probe_partial')`).Scan(&tableExists); err != nil {
		t.Fatalf("query table existence: %v", err)
	}
	if tableExists {
		t.Error("atomicity_probe_partial table exists after a failed migration — rollback did not undo the partial DDL")
	}
}
