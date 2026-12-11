//go:build linux

package layout

import (
	"fmt"
	"os"
	"path/filepath"
)

// DefaultInstallRoot returns ~/pingo (user mode) or /opt/pingo (admin/root
// mode) per Part B.
func DefaultInstallRoot(priv Privilege) (string, error) {
	if priv == Admin {
		return "/opt/pingo", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "pingo"), nil
}

// DefaultDataRoot mirrors DefaultInstallRoot (see the Windows variant's
// comment for why it's a sibling rather than nested inside it).
func DefaultDataRoot(priv Privilege) (string, error) {
	root, err := DefaultInstallRoot(priv)
	if err != nil {
		return "", err
	}
	return root + "-data", nil
}

// SetCurrent (re)points <installRoot>/current at versions/<version> using a
// plain symlink — real symlinks are unprivileged on POSIX, unlike Windows.
func SetCurrent(p Paths, version string) error {
	current := p.CurrentDir()
	target := p.VersionDir(version)

	if _, err := os.Lstat(current); err == nil {
		if err := os.Remove(current); err != nil {
			return fmt.Errorf("remove existing current symlink: %w", err)
		}
	}
	if err := os.Symlink(target, current); err != nil {
		return fmt.Errorf("symlink %s -> %s: %w", current, target, err)
	}
	return nil
}
