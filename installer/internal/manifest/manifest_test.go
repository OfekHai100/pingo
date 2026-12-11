package manifest

import (
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "install.json")

	m := Manifest{
		Version:         "0.1.0",
		Mode:            "native",
		Profile:         "full",
		Privilege:       "user",
		InstallRoot:     `C:\Users\test\AppData\Local\Pingo`,
		DataRoot:        `C:\Users\test\AppData\Local\Pingo-data`,
		AppHost:         "127.0.0.1",
		AppPort:         8080,
		DBPort:          5432,
		PrometheusPort:  9090,
		GrafanaPort:     3001,
		AutostartMethod: "schtasks",
		AdminUsername:   "admin",
	}
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}

	if Exists(path) != true {
		t.Fatal("Exists should be true right after Save")
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != m.Version || got.AppPort != m.AppPort || got.AdminUsername != m.AdminUsername {
		t.Fatalf("round-trip mismatch: got %+v, want fields matching %+v", got, m)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatal("CreatedAt/UpdatedAt should be set by Save")
	}
}

func TestExistsFalseForMissingFile(t *testing.T) {
	if Exists(filepath.Join(t.TempDir(), "nope.json")) {
		t.Fatal("Exists should be false for a nonexistent path")
	}
}
