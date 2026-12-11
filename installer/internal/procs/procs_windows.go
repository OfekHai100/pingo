//go:build windows

package procs

import (
	"os/exec"
	"syscall"
)

const stillActive = 259 // STILL_ACTIVE, per GetExitCodeProcess docs

// detach runs the child outside our own console/process group and with no
// visible console window — appropriate for a supervised background service
// (Prometheus/Grafana/the backend), not an interactive tool.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
}

// IsAlive uses OpenProcess+GetExitCodeProcess directly rather than
// os.FindProcess: FindProcess succeeding only means the PID still resolves
// to *some* process kernel object, which — confirmed by reproduction — can
// still be true for a moment after the process has actually exited (long
// enough that a second TerminateProcess against it fails with "Access is
// denied" instead of "not found"). GetExitCodeProcess's STILL_ACTIVE check
// is the documented, correct way to ask "is this PID's process still
// running." Same PID-reuse caveat as the Linux implementation applies (see
// its doc comment).
func IsAlive(pid int) bool {
	handle, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)

	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	return exitCode == stillActive
}

// requestGracefulStop: Windows has no POSIX-style SIGTERM, and the
// alternative (GenerateConsoleCtrlEvent) only works reliably when the
// target shares our console/process group in specific ways that don't hold
// for a detached background process. Known simplification: this goes
// straight to a hard terminate. Acceptable here because PostgreSQL — the
// one process where an ungraceful stop risks real harm — is never managed
// through this package (see internal/pgctl, which always uses `pg_ctl stop`).
func requestGracefulStop(pid int) error {
	return forceKill(pid)
}

func forceKill(pid int) error {
	handle, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		// ERROR_INVALID_PARAMETER (or similar) here means the PID is already
		// gone — Stop()'s caller only reaches forceKill after IsAlive()
		// reported true, but exiting can race with our check, so treat "no
		// such process to open" as success rather than an error.
		return nil
	}
	defer syscall.CloseHandle(handle)
	return syscall.TerminateProcess(handle, 1)
}
