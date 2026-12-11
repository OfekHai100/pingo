package layout

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDataDirsCreatesEverything(t *testing.T) {
	dataRoot := filepath.Join(t.TempDir(), "data")
	p := New(filepath.Join(t.TempDir(), "install"), dataRoot)

	if err := p.EnsureDataDirs(); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{
		p.SecretsDir(), p.PgDataDir(), p.PrometheusDataDir(), p.GrafanaDataDir(),
		p.ReportArtifactsDir(), p.BackupsDir(), p.LogsDir(), p.RunDir(),
	} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("expected dir %s to exist: %v", dir, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s exists but is not a directory", dir)
		}
	}
}

func TestDefaultRootsAreDistinctFromDataRoot(t *testing.T) {
	installRoot, err := DefaultInstallRoot(User)
	if err != nil {
		t.Fatal(err)
	}
	dataRoot, err := DefaultDataRoot(User)
	if err != nil {
		t.Fatal(err)
	}
	if installRoot == dataRoot {
		t.Fatal("install root and data root must never be the same directory (Part B requirement 9)")
	}
	// Data root must not be nested inside the install root's versions/ tree.
	p := New(installRoot, dataRoot)
	rel, err := filepath.Rel(p.VersionsDir(), dataRoot)
	if err == nil && len(rel) < 3 || rel == "." {
		t.Fatalf("data root %s appears nested inside versions dir %s", dataRoot, p.VersionsDir())
	}
	t.Logf("install=%s data=%s", installRoot, dataRoot)
}

func TestSetCurrentPointsAtVersionDir(t *testing.T) {
	installRoot := filepath.Join(t.TempDir(), "install")
	p := New(installRoot, filepath.Join(t.TempDir(), "data"))
	if err := p.EnsureInstallDirs(); err != nil {
		t.Fatal(err)
	}

	v1Dir := p.VersionDir("0.1.0")
	if err := os.MkdirAll(v1Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v1Dir, "marker.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := SetCurrent(p, "0.1.0"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(p.CurrentDir(), "marker.txt"))
	if err != nil {
		t.Fatalf("read through current link: %v", err)
	}
	if string(got) != "v1" {
		t.Fatalf("marker.txt = %q, want v1", got)
	}

	// Repointing to a second version must replace the link, not merge/nest it.
	v2Dir := p.VersionDir("0.2.0")
	if err := os.MkdirAll(v2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v2Dir, "marker.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetCurrent(p, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(p.CurrentDir(), "marker.txt"))
	if err != nil {
		t.Fatalf("read through repointed current link: %v", err)
	}
	if string(got) != "v2" {
		t.Fatalf("marker.txt after repoint = %q, want v2", got)
	}

	// v1's own directory must be untouched (repointing current must not
	// delete or modify prior versions — instant-rollback relies on this).
	got, err = os.ReadFile(filepath.Join(v1Dir, "marker.txt"))
	if err != nil {
		t.Fatalf("v1 dir was affected by repointing current: %v", err)
	}
	if string(got) != "v1" {
		t.Fatalf("v1 marker.txt was mutated: %q", got)
	}
}
