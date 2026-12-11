package procs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// longRunningCmd returns a real, non-interactive process that stays alive
// for roughly the given number of seconds, so Start/Status/Stop can be
// exercised against an actual OS process rather than mocked.
func longRunningCmd(seconds int) (exe string, args []string) {
	if runtime.GOOS == "windows" {
		// ping's -n counts echo requests, ~1s apart, with no console/stdin
		// requirement (unlike timeout.exe, which refuses to run without an
		// interactive console — exactly the environment pinger-setup runs a
		// detached child in).
		return "ping", []string{"-n", itoa(seconds + 5), "127.0.0.1"}
	}
	return "sleep", []string{itoa(seconds)}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestStartStatusStop(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "proc.log")
	pidPath := filepath.Join(dir, "proc.pid")

	exe, args := longRunningCmd(20)
	pid, err := Start(exe, args, os.Environ(), dir, logPath, pidPath)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if pid == 0 {
		t.Fatal("Start returned pid 0")
	}

	gotPID, running, err := Status(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	if !running {
		t.Fatal("Status reports not running immediately after Start")
	}
	if gotPID != pid {
		t.Fatalf("Status pid = %d, want %d", gotPID, pid)
	}

	if err := Stop(pidPath, 5*time.Second); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatal("pidfile should be removed after Stop")
	}
	if IsAlive(pid) {
		t.Fatal("process still alive after Stop")
	}
}

func TestStopIsIdempotentOnMissingPidfile(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "does-not-exist.pid")
	if err := Stop(pidPath, time.Second); err != nil {
		t.Fatalf("Stop on missing pidfile should be a no-op, got: %v", err)
	}
}

func TestStatusOnStalePidfile(t *testing.T) {
	// A pid that is extremely unlikely to be a live process right now.
	pidPath := filepath.Join(t.TempDir(), "stale.pid")
	if err := os.WriteFile(pidPath, []byte("999999"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, running, err := Status(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	if running {
		t.Fatal("Status reports a clearly-nonexistent pid as running")
	}
}
