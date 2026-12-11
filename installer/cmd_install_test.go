package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRemovePgAdminDeletesBundledGUI is a regression test for the ~700MB of
// dead weight EDB's Windows Postgres zip bundles alongside the actual server
// binaries: a full interactive database-browsing GUI this headless service
// never launches. removePgAdmin must delete it while leaving the real
// runtime (bin/lib/share/...) untouched.
func TestRemovePgAdminDeletesBundledGUI(t *testing.T) {
	versionDir := t.TempDir()
	pgsqlDir := filepath.Join(versionDir, "pgsql")

	mustMkdirAndFile(t, filepath.Join(pgsqlDir, "pgAdmin 4", "web", "pgadmin4.wsgi"))
	mustMkdirAndFile(t, filepath.Join(pgsqlDir, "bin", "pg_ctl.exe"))
	mustMkdirAndFile(t, filepath.Join(pgsqlDir, "lib", "some.dll"))

	if err := removePgAdmin(versionDir); err != nil {
		t.Fatalf("removePgAdmin: %v", err)
	}

	if _, err := os.Stat(filepath.Join(pgsqlDir, "pgAdmin 4")); !os.IsNotExist(err) {
		t.Fatalf("pgAdmin 4 directory still present after removePgAdmin (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(pgsqlDir, "bin", "pg_ctl.exe")); err != nil {
		t.Fatalf("pg_ctl.exe was removed alongside pgAdmin: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pgsqlDir, "lib", "some.dll")); err != nil {
		t.Fatalf("lib/some.dll was removed alongside pgAdmin: %v", err)
	}
}

// TestRemovePgAdminNoOpWhenAbsent covers the Linux pgbundle output (which
// never contains pgAdmin at all) and any EDB release that renames/drops it --
// removePgAdmin must never fail just because there was nothing to remove.
func TestRemovePgAdminNoOpWhenAbsent(t *testing.T) {
	versionDir := t.TempDir()
	mustMkdirAndFile(t, filepath.Join(versionDir, "pgsql", "bin", "pg_ctl"))

	if err := removePgAdmin(versionDir); err != nil {
		t.Fatalf("removePgAdmin on a tree with no pgAdmin dir: %v", err)
	}
}

func mustMkdirAndFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
