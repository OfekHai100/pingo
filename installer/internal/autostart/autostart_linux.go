//go:build linux

package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
)

const unitName = "pingo-autostart.service"

const unitTemplate = `[Unit]
Description=Pingo autostart (native mode)

[Service]
Type=oneshot
ExecStart=%s start --install-dir %s
RemainAfterExit=yes

[Install]
WantedBy=default.target
`

func unitDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user"), nil
}

// Install writes a systemd --user unit and enables it. Reboot survival also
// needs `loginctl enable-linger <user>`, which requires root — Install
// cannot do that itself (matching Part C: "needs root once, installer
// prints the one-liner if not root"), so LingerEnabled should be checked and
// surfaced to the user by the caller.
func Install(cfg Config) (method string, err error) {
	dir, err := unitDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	content := fmt.Sprintf(unitTemplate, cfg.PingerSetupPath, cfg.InstallDir)
	unitPath := filepath.Join(dir, unitName)
	if err := os.WriteFile(unitPath, []byte(content), 0o644); err != nil {
		return "", err
	}

	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl --user daemon-reload: %w: %s", err, out)
	}
	if out, err := exec.Command("systemctl", "--user", "enable", unitName).CombinedOutput(); err != nil {
		return "", fmt.Errorf("systemctl --user enable %s: %w: %s", unitName, err, out)
	}
	return Method, nil
}

func Uninstall() error {
	_, _ = exec.Command("systemctl", "--user", "disable", unitName).CombinedOutput()
	dir, err := unitDir()
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, unitName))
}

func IsInstalled() (bool, error) {
	dir, err := unitDir()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(filepath.Join(dir, unitName))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// LingerEnabled reports whether `loginctl enable-linger` has been run for
// the current user — required for the systemd --user unit to start at boot
// without an active login session. Checked via the same file systemd itself
// uses (/var/lib/systemd/linger/<user>) rather than shelling out to
// loginctl, so this works even when dbus/loginctl isn't reachable.
func LingerEnabled() (bool, error) {
	u, err := user.Current()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(filepath.Join("/var/lib/systemd/linger", u.Username))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// EnableLingerCommand is the one-liner to print when LingerEnabled is false.
func EnableLingerCommand() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return "sudo loginctl enable-linger " + u.Username, nil
}

// Method identifies the autostart mechanism this install used, recorded in
// install.json (Part B).
const Method = "systemd-user"
