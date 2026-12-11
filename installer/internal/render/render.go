// Package render executes the canonical deploy/templates/*.tmpl files
// (docs/offline-installer-plan.md Part D) against the one flat struct
// documented in deploy/templates/README.md's "template data contract".
// Keeping the field set here in lockstep with that README is intentional —
// see the README before changing either.
package render

import (
	"os"
	"path/filepath"
	"text/template"
)

// Data is the flat struct documented in deploy/templates/README.md. Every
// field there must have a matching field here, and vice versa.
type Data struct {
	AppHost string
	AppPort int

	JWTSecret string

	DBPort     int
	DBPassword string

	PostgresMemLimitMB int

	// VolumeCapacityGB/HostFreeSpacePath: mem-reduction-plan.md Step 1
	// partition-compaction disk-space gate. VolumeCapacityGB 0 leaves the
	// gate unset in config.yaml.tmpl, which disables compaction (see
	// backend/internal/rollup/compaction.go) -- the safe default when
	// install-time disk measurement fails or isn't supported (host_free_space_path's
	// live check is Windows-only; see hostfreespace_other.go).
	VolumeCapacityGB  int
	HostFreeSpacePath string

	PrometheusEnabled bool
	PrometheusPort    int

	GrafanaEnabled       bool
	GrafanaPort          int
	GrafanaAdminPassword string
	GrafanaServiceKey    string

	DataDir              string
	CurrentDir           string
	PgBinDir             string
	GrafanaDashboardsDir string

	ResourceGovernorEnabled bool

	// ServiceUser is set only for admin-mode systemd system units; empty
	// means user-mode (systemd --user, or Windows schtasks/no service).
	ServiceUser string
}

// Render executes the named template from templatesDir (e.g. "config.yaml.tmpl")
// against data and writes the result to destPath, creating parent directories
// as needed.
func Render(templatesDir, templateName string, data Data, destPath string) error {
	srcPath := filepath.Join(templatesDir, templateName)
	tmpl, err := template.New(templateName).ParseFiles(srcPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return tmpl.ExecuteTemplate(f, templateName, normalizePaths(data))
}

// normalizePaths forces every path field to forward slashes before
// rendering. On Windows, filepath.Join naturally produces backslash paths,
// and config.yaml.tmpl interpolates {{ .DataDir }} etc. inside YAML
// double-quoted strings — YAML treats backslash as an escape character, so
// e.g. "C:\Users\..." breaks parsing (`\U` is read as the start of an
// 8-hex-digit unicode escape). Forward slashes are accepted by every
// Windows API, every consumer here (YAML, ini, XML, systemd units), so
// normalizing once at render time is safe for all of them and avoids this
// class of bug entirely rather than special-casing each template.
func normalizePaths(d Data) Data {
	d.DataDir = filepath.ToSlash(d.DataDir)
	d.CurrentDir = filepath.ToSlash(d.CurrentDir)
	d.PgBinDir = filepath.ToSlash(d.PgBinDir)
	d.GrafanaDashboardsDir = filepath.ToSlash(d.GrafanaDashboardsDir)
	d.HostFreeSpacePath = filepath.ToSlash(d.HostFreeSpacePath)
	return d
}
