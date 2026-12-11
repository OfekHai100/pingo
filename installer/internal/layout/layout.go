// Package layout implements the on-disk install/data directory structure
// from docs/offline-installer-plan.md Part B ("Installed layout (native
// mode)"). The data root is intentionally never inside the install root's
// versions/ tree, so upgrades preserve data by construction (plan
// requirement 9).
package layout

import (
	"os"
	"path/filepath"
)

type Privilege int

const (
	User Privilege = iota
	Admin
)

// Paths holds the two independent roots an install is built from.
type Paths struct {
	InstallRoot string
	DataRoot    string
}

func New(installRoot, dataRoot string) Paths {
	return Paths{InstallRoot: installRoot, DataRoot: dataRoot}
}

func (p Paths) VersionsDir() string              { return filepath.Join(p.InstallRoot, "versions") }
func (p Paths) VersionDir(version string) string { return filepath.Join(p.VersionsDir(), version) }
func (p Paths) CurrentDir() string               { return filepath.Join(p.InstallRoot, "current") }
func (p Paths) InstallManifestPath() string      { return filepath.Join(p.InstallRoot, "install.json") }
func (p Paths) SetupLogPath() string             { return filepath.Join(p.DataRoot, "logs", "setup.log") }

func (p Paths) ConfigPath() string         { return filepath.Join(p.DataRoot, "config.yaml") }
func (p Paths) SecretsDir() string         { return filepath.Join(p.DataRoot, "secrets") }
func (p Paths) PgDataDir() string          { return filepath.Join(p.DataRoot, "pgdata") }
func (p Paths) PrometheusDataDir() string  { return filepath.Join(p.DataRoot, "prometheus") }
func (p Paths) GrafanaDataDir() string     { return filepath.Join(p.DataRoot, "grafana") }
func (p Paths) ReportArtifactsDir() string { return filepath.Join(p.DataRoot, "report-artifacts") }
func (p Paths) BackupsDir() string         { return filepath.Join(p.DataRoot, "backups") }
func (p Paths) LogsDir() string            { return filepath.Join(p.DataRoot, "logs") }
func (p Paths) RunDir() string             { return filepath.Join(p.DataRoot, "run") }
func (p Paths) TargetsCachePath() string   { return filepath.Join(p.DataRoot, "targets_cache.json") }
func (p Paths) GrafanaIniPath() string     { return filepath.Join(p.DataRoot, "grafana.ini") }
func (p Paths) PrometheusYmlPath() string  { return filepath.Join(p.DataRoot, "prometheus.yml") }

// EnsureDataDirs creates every subdirectory the data root needs, per Part B.
func (p Paths) EnsureDataDirs() error {
	for _, dir := range []string{
		p.DataRoot,
		p.SecretsDir(),
		p.PgDataDir(),
		p.PrometheusDataDir(),
		p.GrafanaDataDir(),
		p.ReportArtifactsDir(),
		p.BackupsDir(),
		p.LogsDir(),
		p.RunDir(),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// EnsureInstallDirs creates the install root's own subdirectories (versions/).
func (p Paths) EnsureInstallDirs() error {
	return os.MkdirAll(p.VersionsDir(), 0o755)
}
