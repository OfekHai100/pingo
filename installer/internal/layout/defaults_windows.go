//go:build windows

package layout

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// DefaultInstallRoot returns %LOCALAPPDATA%\Pingo (user mode, no admin
// needed) or C:\Program Files\Pingo (admin mode) per Part B.
func DefaultInstallRoot(priv Privilege) (string, error) {
	if priv == Admin {
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		return filepath.Join(pf, "Pingo"), nil
	}
	lad := os.Getenv("LOCALAPPDATA")
	if lad == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	return filepath.Join(lad, "Pingo"), nil
}

// DefaultDataRoot mirrors DefaultInstallRoot's choice of root but under a
// "data" subdirectory of the same parent, keeping both roots discoverable
// together while remaining structurally independent (Part B requirement 9:
// data must never live inside versions/).
func DefaultDataRoot(priv Privilege) (string, error) {
	root, err := DefaultInstallRoot(priv)
	if err != nil {
		return "", err
	}
	return root + "-data", nil
}

// SetCurrent (re)points <installRoot>/current at versions/<version> using an
// NTFS junction (mklink /J) — junctions, unlike symlinks, need no elevated
// privilege (no SeCreateSymbolicLinkPrivilege) since Windows Vista, which
// matters because the primary install mode must work without admin/root.
func SetCurrent(p Paths, version string) error {
	current := p.CurrentDir()
	target := p.VersionDir(version)

	if _, err := os.Lstat(current); err == nil {
		// Reparse points (junctions) must be removed with RemoveAll's normal
		// path — os.Remove/RemoveAll on a junction removes the link itself,
		// not the target directory's contents, matching symlink semantics.
		if err := os.Remove(current); err != nil {
			return fmt.Errorf("remove existing current link: %w", err)
		}
	}

	cmd := exec.Command("cmd", "/c", "mklink", "/J", current, target)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mklink /J %s -> %s: %w: %s", current, target, err, out)
	}
	return nil
}
