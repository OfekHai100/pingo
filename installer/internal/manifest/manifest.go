// Package manifest reads/writes install.json — the record of an install's
// version, mode, profile, ports, and paths that pinger-setup's start/stop/
// status/uninstall subcommands all key off of (docs/offline-installer-plan.md
// Part B/F). Everything needed at boot must live in this file plus the
// rendered config.yaml — no installer rerun should ever be required.
package manifest

import (
	"encoding/json"
	"os"
	"time"
)

type Manifest struct {
	Version   string `json:"version"`
	Mode      string `json:"mode"`      // "native" (only mode implemented so far)
	Profile   string `json:"profile"`   // "full" | "minimal"
	Privilege string `json:"privilege"` // "user" | "admin"

	InstallRoot string `json:"install_root"`
	DataRoot    string `json:"data_root"`

	AppHost        string `json:"app_host"`
	AppPort        int    `json:"app_port"`
	DBPort         int    `json:"db_port"`
	PrometheusPort int    `json:"prometheus_port"`
	GrafanaPort    int    `json:"grafana_port"`

	AutostartMethod string `json:"autostart_method"` // "schtasks" | "systemd-user" | "none"
	AdminUsername   string `json:"admin_username"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func Load(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func (m Manifest) Save(path string) error {
	m.UpdatedAt = time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = m.UpdatedAt
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Exists reports whether an install.json is present at path (used to decide
// between "install" and "already installed" flows).
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
