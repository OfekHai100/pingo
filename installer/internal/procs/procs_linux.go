//go:build linux

package procs

import (
	"os"
	"os/exec"
	"syscall"
)

// detach starts the child in its own session (setsid) so it survives
// pinger-setup exiting and isn't killed by signals sent to our process
// group (e.g. Ctrl+C in the terminal that ran `pinger-setup start`).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// IsAlive sends signal 0, which performs the kernel's existence/permission
// check without actually delivering a signal — the standard POSIX idiom.
// Known limitation shared with the Windows implementation: PIDs can be
// reused after a process exits, so this can't distinguish "still our
// process" from "a different, newer process reusing the same PID." Good
// enough for a supervised install where processes aren't expected to be
// replaced rapidly; not a substitute for a real process-start-time check.
func IsAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	// EPERM means it exists but we can't signal it (shouldn't happen for our
	// own child processes, but treat as alive rather than silently ignoring
	// a real process).
	return err == syscall.EPERM
}

func requestGracefulStop(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Signal(syscall.SIGTERM)
}

func forceKill(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}
