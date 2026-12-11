package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"pinger/installer/internal/layout"
	"pinger/installer/internal/pgctl"
	"pinger/installer/internal/pgtune"
	"pinger/installer/internal/procs"
)

// runRollback implements the post-migration recovery path from Part G: a
// verify failure AFTER migrations already ran can't be fixed by just
// swapping binaries back (the schema no longer matches the old binary's
// expectations), so this re-initializes a fresh cluster on --to-version and
// restores the pre-upgrade pg_dump into it.
func runRollback(args []string) error {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	toBackup := fs.String("to-backup", "", "path to the pre-upgrade pg_dump --format=custom file (required)")
	toVersion := fs.String("to-version", "", "version to roll back to; must already exist under versions/ (required)")
	yes := fs.Bool("yes", false, "confirm (required, this re-initializes the database)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm (this re-initializes the database from the backup)")
	}
	if *toBackup == "" || *toVersion == "" {
		return fmt.Errorf("--to-backup and --to-version are both required")
	}
	if _, err := os.Stat(*toBackup); err != nil {
		return fmt.Errorf("backup file: %w", err)
	}

	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}
	targetVersionDir := paths.VersionDir(*toVersion)
	if _, err := os.Stat(targetVersionDir); err != nil {
		return fmt.Errorf("--to-version %s not found at %s (versions/ only keeps what hasn't been pruned): %w", *toVersion, targetVersionDir, err)
	}
	pgsqlDir := filepath.Join(targetVersionDir, "pgsql")

	dbPassword, err := os.ReadFile(filepath.Join(paths.SecretsDir(), "db_password"))
	if err != nil {
		return fmt.Errorf("read db_password secret: %w", err)
	}

	fmt.Println("[1/6] Stopping everything...")
	_ = procs.Stop(filepath.Join(paths.RunDir(), "pinger.pid"), 10*time.Second)
	if m.Profile == "full" {
		_ = procs.Stop(filepath.Join(paths.RunDir(), "grafana.pid"), 10*time.Second)
		_ = procs.Stop(filepath.Join(paths.RunDir(), "prometheus.pid"), 10*time.Second)
	}
	// Best-effort: whatever's currently pointed at by current/ might be a
	// half-broken post-upgrade state, so ignore stop errors here.
	_ = pgctl.Stop(filepath.Join(paths.CurrentDir(), "pgsql", "bin", "pg_ctl"+exeSuffix), paths.PgDataDir())

	fmt.Println("[2/6] Re-initializing PostgreSQL data directory from scratch...")
	if err := os.RemoveAll(paths.PgDataDir()); err != nil {
		return fmt.Errorf("remove old pgdata: %w", err)
	}
	if err := pgctl.InitDB(filepath.Join(pgsqlDir, "bin", "initdb"+exeSuffix), paths.PgDataDir(), "pinger", filepath.Join(paths.SecretsDir(), "db_password")); err != nil {
		return err
	}
	limits, err := pgtune.ComputeForHost()
	if err != nil {
		return err
	}
	if err := pgctl.WritePostgresConf(paths.PgDataDir(), m.DBPort, limits); err != nil {
		return err
	}

	fmt.Println("[3/6] Repointing current -> " + *toVersion + "...")
	if err := layout.SetCurrent(paths, *toVersion); err != nil {
		return err
	}

	fmt.Println("[4/6] Starting postgres and restoring backup...")
	if err := pgctl.Start(filepath.Join(pgsqlDir, "bin", "pg_ctl"+exeSuffix), paths.PgDataDir(), filepath.Join(paths.LogsDir(), "postgres.log")); err != nil {
		return err
	}
	if err := pgctl.CreateDatabase(pgsqlDir, "127.0.0.1", m.DBPort, "pinger", string(dbPassword), "pinger"); err != nil {
		return err
	}
	if err := pgctl.Restore(pgsqlDir, "127.0.0.1", m.DBPort, "pinger", string(dbPassword), "pinger", *toBackup); err != nil {
		return fmt.Errorf("pg_restore: %w", err)
	}

	fmt.Println("[5/6] Starting services...")
	if err := startSupervisedServices(paths, m, nil); err != nil {
		return err
	}

	fmt.Println("[6/6] Verifying full mode...")
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	if !waitForHealthzOK(baseURL, 30*time.Second) {
		return fmt.Errorf("rollback completed but backend did not reach full mode -- check logs at %s", paths.LogsDir())
	}

	m.Version = *toVersion
	if err := m.Save(paths.InstallManifestPath()); err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("Rollback complete: restored to " + *toVersion + " from " + *toBackup + ", full mode confirmed.")
	return nil
}
