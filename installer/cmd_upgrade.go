package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"pinger/installer/internal/archive"
	"pinger/installer/internal/layout"
	"pinger/installer/internal/manifest"
	"pinger/installer/internal/pgctl"
	"pinger/installer/internal/procs"
	"pinger/installer/internal/verify"
)

// runUpgrade implements docs/offline-installer-plan.md Part G. It is invoked
// via the NEW version's pinger-setup binary (its own `version` build-time
// var names the upgrade target), pointed at the new bundle's payload/.
func runUpgrade(args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	payloadDir := fs.String("payload-dir", "", "path to the NEW version's extracted payload/ directory (required)")
	yes := fs.Bool("yes", false, "confirm (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm")
	}
	if *payloadDir == "" {
		return fmt.Errorf("--payload-dir is required")
	}

	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}
	if m.Version == version {
		return fmt.Errorf("already at version %s", version)
	}
	oldVersion := m.Version
	full := m.Profile == "full"
	oldPgsqlDir := filepath.Join(paths.VersionDir(oldVersion), "pgsql")

	fmt.Printf("Upgrading %s -> %s\n", oldVersion, version)

	fmt.Println("[1/7] Stopping backend/prometheus/grafana (keeping postgres up for the backup)...")
	if err := procs.Stop(filepath.Join(paths.RunDir(), "pinger.pid"), 10*time.Second); err != nil {
		return fmt.Errorf("stop backend: %w", err)
	}
	if full {
		if err := procs.Stop(filepath.Join(paths.RunDir(), "grafana.pid"), 10*time.Second); err != nil {
			return fmt.Errorf("stop grafana: %w", err)
		}
		if err := procs.Stop(filepath.Join(paths.RunDir(), "prometheus.pid"), 10*time.Second); err != nil {
			return fmt.Errorf("stop prometheus: %w", err)
		}
	}

	dbPassword, err := os.ReadFile(filepath.Join(paths.SecretsDir(), "db_password"))
	if err != nil {
		return fmt.Errorf("read db_password secret: %w", err)
	}

	fmt.Println("[2/7] Snapshotting migration state before backup...")
	preCount, err := pgctl.MigrationCount(oldPgsqlDir, "127.0.0.1", m.DBPort, "pinger", string(dbPassword), "pinger")
	if err != nil {
		return fmt.Errorf("read pre-upgrade migration count: %w", err)
	}

	fmt.Println("[3/7] Backing up (pg_dump --format=custom)...")
	if err := os.MkdirAll(paths.BackupsDir(), 0o755); err != nil {
		return err
	}
	backupPath := filepath.Join(paths.BackupsDir(), fmt.Sprintf("pre-%s-%s.dump", version, time.Now().UTC().Format("20060102-150405")))
	if err := pgctl.Dump(oldPgsqlDir, "127.0.0.1", m.DBPort, "pinger", string(dbPassword), "pinger", backupPath); err != nil {
		return fmt.Errorf("backup failed, upgrade aborted before touching anything: %w", err)
	}
	fmt.Println("  -> " + backupPath)

	fmt.Println("[4/7] Stopping postgres...")
	if err := pgctl.Stop(filepath.Join(oldPgsqlDir, "bin", "pg_ctl"+exeSuffix), paths.PgDataDir()); err != nil {
		return fmt.Errorf("stop postgres: %w", err)
	}

	fmt.Println("[5/7] Extracting new version and repointing current...")
	selfPath, err := os.Executable()
	if err != nil {
		return err
	}
	if err := archive.CopyFile(selfPath, filepath.Join(m.InstallRoot, "pinger-setup"+exeSuffix)); err != nil {
		return fmt.Errorf("update pinger-setup binary: %w", err)
	}
	newVersionDir := paths.VersionDir(version)
	if err := archive.CopyDir(filepath.Join(*payloadDir, "app", "bin"), filepath.Join(newVersionDir, "bin")); err != nil {
		return fmt.Errorf("copy app/bin: %w", err)
	}
	if err := archive.CopyDir(filepath.Join(*payloadDir, "app", "frontend-dist"), filepath.Join(newVersionDir, "frontend", "dist")); err != nil {
		return fmt.Errorf("copy app/frontend-dist: %w", err)
	}
	if err := extractPgsql(filepath.Join(*payloadDir, pgsqlArchiveName()), newVersionDir); err != nil {
		return fmt.Errorf("extract postgres payload: %w", err)
	}
	if full {
		if err := extractArchiveFlatten(filepath.Join(*payloadDir, componentArchiveName("prometheus")), filepath.Join(newVersionDir, "prometheus")); err != nil {
			return fmt.Errorf("extract prometheus payload: %w", err)
		}
		if err := extractArchiveFlatten(filepath.Join(*payloadDir, componentArchiveName("grafana")), filepath.Join(newVersionDir, "grafana")); err != nil {
			return fmt.Errorf("extract grafana payload: %w", err)
		}
	}
	if err := layout.SetCurrent(paths, version); err != nil {
		return err
	}
	// config.yaml/prometheus.yml/grafana.ini all reference paths.CurrentDir()
	// (the stable "current" link), never a concrete versioned path, so they
	// need no re-rendering -- repointing current is enough for every
	// already-rendered file to resolve into the new version automatically.

	fmt.Println("[6/7] Starting postgres (new binaries, existing data) and services...")
	// Deliberately NOT returning early on an error here: any failure in this
	// step (bad binary, port conflict, whatever) must fall through to the
	// same verify-then-revert-or-instruct-rollback decision below as a
	// timed-out healthz check, not bail out leaving current pointed at a
	// broken new version with nothing reverted. Confirmed by reproduction:
	// an intentionally corrupted backend binary made procs.Start fail
	// immediately, and an early `return err` here skipped the revert
	// entirely -- postgres/prometheus/grafana were left running on the new
	// version, current still pointed at it, and the backend simply dead.
	newPgsqlDir := filepath.Join(newVersionDir, "pgsql")
	if err := pgctl.Start(filepath.Join(newPgsqlDir, "bin", "pg_ctl"+exeSuffix), paths.PgDataDir(), filepath.Join(paths.LogsDir(), "postgres.log")); err != nil {
		fmt.Fprintf(os.Stderr, "  start postgres (new binaries) failed: %v\n", err)
	} else if err := startSupervisedServices(paths, m, nil); err != nil {
		fmt.Fprintf(os.Stderr, "  start services failed: %v\n", err)
	}

	fmt.Println("[7/7] Verifying full mode...")
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	ok := waitForHealthzOK(baseURL, 30*time.Second)
	if ok {
		m.Version = version
		if err := m.Save(paths.InstallManifestPath()); err != nil {
			return err
		}
		fmt.Println()
		fmt.Printf("Upgrade complete: %s -> %s, full mode confirmed.\n", oldVersion, version)
		fmt.Println("Backup retained at " + backupPath)
		fmt.Println("Old version retained at " + paths.VersionDir(oldVersion) + " (run `pinger-setup prune` when comfortable -- not yet implemented, remove by hand if needed)")
		return nil
	}

	fmt.Fprintln(os.Stderr, "  verify failed: backend did not reach full mode")
	postCount, countErr := pgctl.MigrationCount(newPgsqlDir, "127.0.0.1", m.DBPort, "pinger", string(dbPassword), "pinger")
	if countErr != nil || postCount == preCount {
		fmt.Println("No migrations ran (or migration state couldn't be confirmed) -- reverting to " + oldVersion + "...")
		return revertUpgrade(paths, m, oldVersion, oldPgsqlDir, backupPath)
	}

	return fmt.Errorf(
		"verify failed AFTER migrations already ran (schema_migrations grew from %d to %d rows) -- "+
			"forward-only, cannot swap binaries back safely. current still points at %s. "+
			"Run: pinger-setup rollback --to-backup %s --to-version %s --yes",
		preCount, postCount, version, backupPath, oldVersion,
	)
}

// revertUpgrade is the pre-migration auto-revert path: stop the new
// version's processes, repoint current back, restart the old binaries
// against the (untouched) old data directory.
func revertUpgrade(paths layout.Paths, m manifest.Manifest, oldVersion, oldPgsqlDir, backupPath string) error {
	if err := procs.Stop(filepath.Join(paths.RunDir(), "pinger.pid"), 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "  warning stopping new backend: %v\n", err)
	}
	if m.Profile == "full" {
		_ = procs.Stop(filepath.Join(paths.RunDir(), "grafana.pid"), 10*time.Second)
		_ = procs.Stop(filepath.Join(paths.RunDir(), "prometheus.pid"), 10*time.Second)
	}
	if err := pgctl.Stop(filepath.Join(filepath.Join(paths.VersionDir(m.Version), "pgsql"), "bin", "pg_ctl"+exeSuffix), paths.PgDataDir()); err != nil {
		fmt.Fprintf(os.Stderr, "  warning stopping new postgres: %v\n", err)
	}

	if err := layout.SetCurrent(paths, oldVersion); err != nil {
		return fmt.Errorf("repoint current back to %s: %w", oldVersion, err)
	}

	if err := pgctl.Start(filepath.Join(oldPgsqlDir, "bin", "pg_ctl"+exeSuffix), paths.PgDataDir(), filepath.Join(paths.LogsDir(), "postgres.log")); err != nil {
		return fmt.Errorf("restart old postgres after revert: %w", err)
	}
	if err := startSupervisedServices(paths, m, nil); err != nil {
		return fmt.Errorf("restart old services after revert: %w", err)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	if !waitForHealthzOK(baseURL, 30*time.Second) {
		return fmt.Errorf("reverted to %s but it did not come back to full mode either -- backup is at %s, manual investigation needed", oldVersion, backupPath)
	}
	fmt.Println("Reverted to " + oldVersion + ", full mode confirmed. Backup retained at " + backupPath)
	return nil
}

func waitForHealthzOK(baseURL string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		hz, err := verify.Healthz(baseURL, 5*time.Second)
		if err == nil && hz.OK {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}
