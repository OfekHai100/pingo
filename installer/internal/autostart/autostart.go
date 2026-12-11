// Package autostart wires reboot survival for native, non-admin installs
// (docs/offline-installer-plan.md Part C/F): Windows schtasks "on logon" for
// the current user, and systemd --user on Linux. Admin-mode WinSW/systemd
// system units are Part C's separate admin-only path and are not
// implemented here — the locked decision is that non-admin/non-root native
// mode is the primary path that must work.
package autostart

// Config is the information autostart needs to (re)build its launch command:
// `<pingerSetupPath> start --install-dir <installDir>`.
type Config struct {
	PingerSetupPath string
	InstallDir      string
}
