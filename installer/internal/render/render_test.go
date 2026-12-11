package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoTemplatesDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "deploy", "templates")
	if _, err := os.Stat(filepath.Join(dir, "config.yaml.tmpl")); err != nil {
		t.Fatalf("deploy/templates not found relative to test (got %s): %v", dir, err)
	}
	return dir
}

func testData(dataDir, currentDir string) Data {
	return Data{
		AppHost:                 "127.0.0.1",
		AppPort:                 8080,
		JWTSecret:               "test-jwt-secret-value",
		DBPort:                  5432,
		DBPassword:              "abc123deadbeef",
		PostgresMemLimitMB:      1024,
		VolumeCapacityGB:        20,
		HostFreeSpacePath:       dataDir,
		PrometheusEnabled:       true,
		PrometheusPort:          9090,
		GrafanaEnabled:          true,
		GrafanaPort:             3001,
		GrafanaAdminPassword:    "grafanaadminpw",
		GrafanaServiceKey:       "grafanaservicekey",
		DataDir:                 dataDir,
		CurrentDir:              currentDir,
		PgBinDir:                filepath.Join(currentDir, "pgsql", "bin"),
		GrafanaDashboardsDir:    filepath.Join(currentDir, "grafana", "provisioning", "dashboards"),
		ResourceGovernorEnabled: true,
	}
}

func TestRenderConfigYaml(t *testing.T) {
	templatesDir := repoTemplatesDir(t)
	dataDir := t.TempDir()
	currentDir := t.TempDir()
	data := testData(dataDir, currentDir)

	destPath := filepath.Join(dataDir, "config.yaml")
	if err := Render(templatesDir, "config.yaml.tmpl", data, destPath); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)

	for _, want := range []string{
		`addr: "127.0.0.1:8080"`,
		`jwt_secret: "test-jwt-secret-value"`,
		"postgres://pinger:abc123deadbeef@127.0.0.1:5432/pinger",
		"postgres_mem_limit_mb: 1024",
		"enable: true",
		"url: \"http://127.0.0.1:9090\"",
		"grafana_url: \"http://127.0.0.1:3001/grafana\"",
		"grafana_key: \"grafanaservicekey\"",
		"resource:\n  enabled: true",
		"volume_capacity_gb: 20",
		"host_free_space_path: \"" + filepath.ToSlash(dataDir) + "\"",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rendered config.yaml missing %q\n--- full output ---\n%s", want, s)
		}
	}

	// No placeholder defaults should ever survive rendering.
	for _, forbidden := range []string{"CHANGE_ME_IN_PRODUCTION", "pinger/pinger"} {
		if strings.Contains(s, forbidden) {
			t.Errorf("rendered config.yaml contains forbidden placeholder %q", forbidden)
		}
	}
}

func TestRenderConfigYamlOmitsCompactionGateWhenVolumeCapacityUnset(t *testing.T) {
	templatesDir := repoTemplatesDir(t)
	dataDir := t.TempDir()
	currentDir := t.TempDir()
	data := testData(dataDir, currentDir)
	data.VolumeCapacityGB = 0
	data.HostFreeSpacePath = ""

	destPath := filepath.Join(dataDir, "config.yaml")
	if err := Render(templatesDir, "config.yaml.tmpl", data, destPath); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)
	if strings.Contains(s, "volume_capacity_gb:") || strings.Contains(s, "host_free_space_path:") {
		t.Error("expected compaction gate fields to be omitted when VolumeCapacityGB is 0 (e.g. non-Windows installs)")
	}
}

func TestRenderMinimalProfileOmitsGrafanaAndPrometheus(t *testing.T) {
	templatesDir := repoTemplatesDir(t)
	dataDir := t.TempDir()
	currentDir := t.TempDir()
	data := testData(dataDir, currentDir)
	data.PrometheusEnabled = false
	data.GrafanaEnabled = false

	destPath := filepath.Join(dataDir, "config.yaml")
	if err := Render(templatesDir, "config.yaml.tmpl", data, destPath); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)

	if strings.Contains(s, "grafana_url") || strings.Contains(s, "grafana_key") {
		t.Error("minimal profile should omit grafana_url/grafana_key entirely (backend 501s -> frontend hides embeds)")
	}
	if !strings.Contains(s, "enable: false") {
		t.Error("expected prometheus.enable: false in minimal profile")
	}
}

func TestRenderPrometheusYaml(t *testing.T) {
	templatesDir := repoTemplatesDir(t)
	data := testData(t.TempDir(), t.TempDir())
	destPath := filepath.Join(t.TempDir(), "prometheus.yml")
	if err := Render(templatesDir, "prometheus.yml.tmpl", data, destPath); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)
	if !strings.Contains(s, "remote_read:") {
		t.Error("rendered prometheus.yml missing the remote_read bridge block")
	}
	if !strings.Contains(s, "127.0.0.1:8080") {
		t.Error("rendered prometheus.yml missing the AppPort scrape target")
	}
}

func TestRenderGrafanaIni(t *testing.T) {
	templatesDir := repoTemplatesDir(t)
	dataDir := t.TempDir()
	currentDir := t.TempDir()
	data := testData(dataDir, currentDir)
	destPath := filepath.Join(dataDir, "grafana.ini")
	if err := Render(templatesDir, "grafana.ini.tmpl", data, destPath); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)
	if !strings.Contains(s, "admin_password = grafanaadminpw") {
		t.Error("rendered grafana.ini missing admin_password")
	}
	if !strings.Contains(s, "root_url = http://127.0.0.1:8080/grafana/") {
		t.Error("rendered grafana.ini missing the backend-proxied root_url")
	}
}
