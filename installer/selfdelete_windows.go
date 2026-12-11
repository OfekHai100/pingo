//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// removeInstallRoot deletes the entire install root, including the
// currently-running pinger-setup.exe inside it. Windows refuses to delete
// an executable image while it's running (unlike Linux, which allows
// unlinking a file a process still has open), so this re-execs
// pinger-setup itself with a hidden internal subcommand that waits for our
// pid to exit, then removes the tree in pure Go.
//
// This deliberately does NOT go through `cmd /c "ping & rmdir"`: that was
// the first approach tried, and it reliably died the instant this process
// exited even with CREATE_BREAKAWAY_FROM_JOB set, whereas re-execing the Go
// binary directly (no cmd.exe hop) uses the exact same
// CREATE_NEW_PROCESS_GROUP+CREATE_NO_WINDOW detach pattern that
// internal/procs already uses for postgres/prometheus/grafana/backend --
// proven (by this session's own testing, repeatedly, across many separate
// tool invocations) to survive the parent exiting in this environment.
// Whatever tears down a `cmd.exe` child's tree apparently doesn't do the
// same to a directly-exec'd child.
//
// The helper must NOT re-exec the on-disk file at installRoot\pinger-setup.exe
// directly: confirmed by reproduction, doing so leaves that exact file
// behind as the sole survivor in an otherwise-emptied install root on every
// single default-mode uninstall. Cause: the helper IS that file while it
// runs, so Windows holds its own image locked against deletion, and
// os.RemoveAll silently deletes everything else in installRoot but skips
// the one entry it can't touch -- with no one watching the fully-detached
// helper's stderr to notice. Copying to a uniquely-named temp file first
// means the helper's own locked image lives outside installRoot, so
// installRoot can be removed in full. The temp copy itself is deliberately
// left behind: Windows gives a running process no way to delete its own
// image file (MOVEFILE_DELAY_UNTIL_REBOOT would, but requires admin, which
// this installer's non-admin primary mode can't assume) -- %TEMP% is where
// OS/user cleanup is expected to reclaim it, unlike the user's actual
// chosen install directory.
func removeInstallRoot(installRoot string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	helperExe, err := copySelfToTemp(self)
	if err != nil {
		return err
	}
	cmd := exec.Command(helperExe, selfDeleteHelperArg, strconv.Itoa(os.Getpid()), installRoot)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func copySelfToTemp(self string) (string, error) {
	data, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(os.TempDir(), fmt.Sprintf("pinger-setup-selfdelete-%d.exe", os.Getpid()))
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		return "", err
	}
	return dst, nil
}
