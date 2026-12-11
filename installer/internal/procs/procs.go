// Package procs starts/stops/tracks the long-running child processes a
// native-mode install supervises directly (Prometheus, Grafana, the pinger
// backend) — docs/offline-installer-plan.md Part F. PostgreSQL is
// deliberately NOT managed here: pg_ctl already daemonizes and tracks it via
// its own postmaster.pid, which is more correct than reimplementing that —
// see internal/pgctl.
package procs

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Start launches exePath as a detached background process, redirecting
// combined stdout+stderr to logPath (append), and records its pid at
// pidPath. The process is detached per-OS (see start_windows.go/start_linux.go)
// so it survives pinger-setup itself exiting.
func Start(exePath string, args []string, env []string, workDir, logPath, pidPath string) (int, error) {
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return 0, fmt.Errorf("open log file %s: %w", logPath, err)
	}
	defer logFile.Close()

	cmd := exec.Command(exePath, args...)
	cmd.Dir = workDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = env
	detach(cmd)

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start %s: %w", exePath, err)
	}
	pid := cmd.Process.Pid

	// Release so this process doesn't become a zombie-wait dependency of
	// pinger-setup's own process tree — the child is meant to outlive us.
	if err := cmd.Process.Release(); err != nil {
		return 0, fmt.Errorf("release %s (pid %d): %w", exePath, pid, err)
	}

	if err := os.MkdirAll(dirOf(pidPath), 0o755); err != nil {
		return 0, err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return 0, fmt.Errorf("write pidfile %s: %w", pidPath, err)
	}
	return pid, nil
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return "."
}

// ReadPID reads a pidfile written by Start.
func ReadPID(pidPath string) (int, error) {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("malformed pidfile %s: %w", pidPath, err)
	}
	return pid, nil
}

// Status reports whether the process recorded in pidPath is currently
// running. A missing pidfile is reported as "not running", not an error.
func Status(pidPath string) (pid int, running bool, err error) {
	pid, err = ReadPID(pidPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return pid, IsAlive(pid), nil
}

// Stop terminates the process recorded in pidPath, waiting up to grace for
// it to exit on its own (platform-specific graceful signal — see
// stop_windows.go/stop_linux.go) before forcing termination. Idempotent: a
// missing pidfile or already-dead process is not an error.
func Stop(pidPath string, grace time.Duration) error {
	pid, running, err := Status(pidPath)
	if err != nil {
		return err
	}
	if running {
		if err := requestGracefulStop(pid); err != nil {
			return fmt.Errorf("request graceful stop of pid %d: %w", pid, err)
		}
		deadline := time.Now().Add(grace)
		for time.Now().Before(deadline) {
			if !IsAlive(pid) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if IsAlive(pid) {
			if err := forceKill(pid); err != nil {
				return fmt.Errorf("force-kill pid %d: %w", pid, err)
			}
		}
	}
	_ = os.Remove(pidPath)
	return nil
}
