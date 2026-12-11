//go:build windows

package autostart

import (
	"fmt"
	"os/exec"
)

const taskName = "PingoAutostart"
const runKeyPath = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
const runKeyValue = "PingoAutostart"

// MethodSchtasks and MethodRunKey are the two mechanisms Install can end up
// using; Part C documents the Run-key path as a fallback for "schtasks
// GPO-blocked", but empirically (verified by actually running it) schtasks
// /create is denied for ANY non-elevated process on the single most common
// Windows desktop shape — one user account, that account an administrator,
// running non-elevated because UAC filters its token by default — not just
// under an actual GPO restriction. So Install always tries schtasks first
// and silently falls back rather than treating that one mechanism as
// load-bearing.
const (
	MethodSchtasks = "schtasks"
	MethodRunKey   = "hkcu-run-key"
)

// Install registers autostart, returning which mechanism actually worked.
func Install(cfg Config) (method string, err error) {
	cmdLine := fmt.Sprintf(`"%s" start --install-dir "%s"`, cfg.PingerSetupPath, cfg.InstallDir)

	schtasksCmd := exec.Command("schtasks", "/create", "/tn", taskName, "/tr", cmdLine, "/sc", "onlogon", "/rl", "limited", "/f")
	if out, schErr := schtasksCmd.CombinedOutput(); schErr == nil {
		return MethodSchtasks, nil
	} else {
		_ = out // schtasks failure is expected/common enough not to surface unless the fallback also fails
	}

	regCmd := exec.Command("reg", "add", runKeyPath, "/v", runKeyValue, "/t", "REG_SZ", "/d", cmdLine, "/f")
	if out, regErr := regCmd.CombinedOutput(); regErr != nil {
		return "", fmt.Errorf("both schtasks and the HKCU Run-key fallback failed: %w: %s", regErr, out)
	}
	return MethodRunKey, nil
}

func Uninstall() error {
	_, _ = exec.Command("schtasks", "/delete", "/tn", taskName, "/f").CombinedOutput()
	_, _ = exec.Command("reg", "delete", runKeyPath, "/v", runKeyValue, "/f").CombinedOutput()
	return nil
}

func IsInstalled() (bool, error) {
	if err := exec.Command("schtasks", "/query", "/tn", taskName).Run(); err == nil {
		return true, nil
	}
	if err := exec.Command("reg", "query", runKeyPath, "/v", runKeyValue).Run(); err == nil {
		return true, nil
	}
	return false, nil
}

// Method is kept for callers that only need a fixed label (e.g. install.json
// before the actual mechanism is known); prefer the value Install returns.
const Method = MethodSchtasks
