//go:build windows

package secrets

import (
	"fmt"
	"os/exec"
	"os/user"
)

// On Windows, os.Chmod(0600) only toggles the read-only attribute — it does
// not touch the NTFS ACL that actually gates other accounts' read access.
// icacls is the standard, always-present (System32) tool for that; shelling
// out to it avoids pulling in golang.org/x/sys/windows for one operation.
//
// perm must NOT include the (OI)(CI) (object-inherit/container-inherit)
// qualifiers when restricting a plain file: those flags only mean something
// on a container (they control what child objects inherit) and applying
// them to a file produces a malformed/no-op ACE — icacls "succeeds" but the
// resulting grant is empty, so even the owning user is immediately locked
// out of their own file. Confirmed by reproduction: restrictFile using
// "(OI)(CI)F" left `icacls <file>` showing no permissions at all, and the
// very next os.ReadFile in the same process failed with access denied.
func restrictACL(path, perm string) error {
	u, err := user.Current()
	if err != nil {
		return fmt.Errorf("resolve current user for ACL restriction: %w", err)
	}
	// /inheritance:r strips inherited (e.g. "Users" group) permissions;
	// /grant:r replaces the explicit ACL with exactly this one entry.
	cmd := exec.Command("icacls", path, "/inheritance:r", "/grant:r", u.Username+":"+perm)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls %s: %w: %s", path, err, out)
	}
	return nil
}

func restrictDir(path string) error  { return restrictACL(path, "(OI)(CI)F") }
func restrictFile(path string) error { return restrictACL(path, "F") }
