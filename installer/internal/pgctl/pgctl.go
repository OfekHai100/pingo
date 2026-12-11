// Package pgctl drives PostgreSQL through initdb/pg_ctl rather than treating
// it like the other supervised processes (Prometheus/Grafana/backend) —
// docs/offline-installer-plan.md Part E/F. pg_ctl already daemonizes and
// tracks the server via its own postmaster.pid, and `pg_ctl start -w`
// performs real startup-readiness waiting internally, so reimplementing any
// of that in installer/internal/procs would just be worse.
//
// Port/host/memory settings are baked directly into postgresql.conf at
// initdb time rather than passed via `pg_ctl start -o "..."` on every start:
// that sidesteps quoting a multi-flag options string through pg_ctl (a real
// problem on Windows when a data dir path contains spaces, e.g. a home
// directory like "C:\Users\John Doe\...").
package pgctl

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"pinger/installer/internal/pgtune"
)

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// ClientBinDir returns where psql/pg_dump/pg_restore/pg_isready live for
// this platform's payload layout. On Windows the EDB zip ships everything
// (server + client tools) in one bin/, so it's the same as the server bin
// dir. On Linux, buildtools/pgbundle deliberately keeps the PGDG-sourced
// client tools in their own client/bin (with matching client/lib) separate
// from zonky's server bin/lib, to avoid mixing two independently-built
// Postgres packages' shared libraries — see that tool's doc comment.
func ClientBinDir(pgsqlDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(pgsqlDir, "bin")
	}
	return filepath.Join(pgsqlDir, "client", "bin")
}

func clientToolEnv(pgsqlDir string) []string {
	env := os.Environ()
	if runtime.GOOS != "windows" {
		env = append(env, "LD_LIBRARY_PATH="+filepath.Join(pgsqlDir, "client", "lib"))
	}
	return env
}

// RunClientTool runs one of psql/pg_dump/pg_restore/pg_isready with the
// correct library path wired up (a no-op on Windows).
func RunClientTool(pgsqlDir, toolName string, args []string, extraEnv ...string) ([]byte, error) {
	binPath := filepath.Join(ClientBinDir(pgsqlDir), toolName+exeSuffix())
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(clientToolEnv(pgsqlDir), extraEnv...)
	return run(cmd)
}

// CreateDatabase connects to the always-present "postgres" maintenance
// database as superuser and creates dbName — initdb only creates a
// superuser role plus the fixed postgres/template0/template1 databases, not
// an application database matching config.yaml.tmpl's DSN.
func CreateDatabase(pgsqlDir, host string, port int, superuser, superuserPassword, dbName string) error {
	sql := fmt.Sprintf("CREATE DATABASE %s OWNER %s;", dbName, superuser)
	args := []string{
		"-h", host, "-p", strconv.Itoa(port),
		"-U", superuser, "-d", "postgres",
		"-v", "ON_ERROR_STOP=1", "-c", sql,
	}
	out, err := RunClientTool(pgsqlDir, "psql", args, "PGPASSWORD="+superuserPassword)
	if err != nil {
		return fmt.Errorf("create database %s: %w: %s", dbName, err, out)
	}
	return nil
}

// Dump runs `pg_dump --format=custom` -- the pre-upgrade backup checkpoint
// (Part G: "explicit checkpoint before the irreversible step").
func Dump(pgsqlDir, host string, port int, superuser, superuserPassword, dbName, outPath string) error {
	args := []string{
		"-h", host, "-p", strconv.Itoa(port),
		"-U", superuser, "-d", dbName,
		"--format=custom", "-f", outPath,
	}
	out, err := RunClientTool(pgsqlDir, "pg_dump", args, "PGPASSWORD="+superuserPassword)
	if err != nil {
		return fmt.Errorf("pg_dump: %w: %s", err, out)
	}
	return nil
}

// Restore runs `pg_restore` into an already-created (empty) database --
// used by `rollback --to-backup` after a fresh initdb.
func Restore(pgsqlDir, host string, port int, superuser, superuserPassword, dbName, dumpPath string) error {
	args := []string{
		"-h", host, "-p", strconv.Itoa(port),
		"-U", superuser, "-d", dbName,
		"--no-owner", "--role=" + superuser,
		dumpPath,
	}
	out, err := RunClientTool(pgsqlDir, "pg_restore", args, "PGPASSWORD="+superuserPassword)
	if err != nil {
		return fmt.Errorf("pg_restore: %w: %s", err, out)
	}
	return nil
}

// MigrationCount reads how many rows are in schema_migrations -- the signal
// upgrade uses to tell a pre-migration verify failure (safe to auto-revert:
// swap binaries back) from a post-migration one (forward-only; needs
// `rollback --to-backup`, per Part G).
func MigrationCount(pgsqlDir, host string, port int, superuser, superuserPassword, dbName string) (int, error) {
	args := []string{
		"-h", host, "-p", strconv.Itoa(port),
		"-U", superuser, "-d", dbName,
		"-t", "-A", "-c", "SELECT COUNT(*) FROM schema_migrations;",
	}
	out, err := RunClientTool(pgsqlDir, "psql", args, "PGPASSWORD="+superuserPassword)
	if err != nil {
		return 0, fmt.Errorf("query schema_migrations: %w: %s", err, out)
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(string(out)))
	if convErr != nil {
		return 0, fmt.Errorf("parse schema_migrations count %q: %w", out, convErr)
	}
	return n, nil
}

// run executes cmd with stdout/stderr redirected to a real temp file rather
// than captured via an in-memory os/exec pipe. This matters specifically for
// `pg_ctl start`: pg_ctl daemonizes postgres.exe as a detached grandchild,
// and on Windows that grandchild can inherit pg_ctl's stdout/stderr handles.
// CombinedOutput() reads until the pipe sees EOF, which never happens while
// postgres — a process meant to run forever — still holds a write handle to
// it, so the call hangs indefinitely even though pg_ctl itself already
// exited successfully. Writing to a plain file sidesteps this: a held-open
// file handle doesn't block anything reading it after the fact.
func run(cmd *exec.Cmd) ([]byte, error) {
	tmp, err := os.CreateTemp("", "pgctl-*.log")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	cmd.Stdout = tmp
	cmd.Stderr = tmp
	runErr := cmd.Run()
	tmp.Close()

	out, readErr := os.ReadFile(tmpPath)
	if readErr != nil {
		return nil, readErr
	}
	return out, runErr
}

// InitDB runs initdb to create a fresh cluster, authenticating the bundled
// pinger role with scram-sha-256 using the password read from pwFilePath
// (never passed as a CLI argument, which would leak it via the process
// list/history).
func InitDB(initdbBin, dataDir, username, pwFilePath string) error {
	cmd := exec.Command(initdbBin,
		"-D", dataDir,
		"-U", username,
		"--auth=scram-sha-256",
		"--pwfile="+pwFilePath,
	)
	out, err := run(cmd)
	if err != nil {
		return fmt.Errorf("initdb: %w: %s", err, out)
	}
	return nil
}

// WritePostgresConf appends the installer-managed settings block to the
// postgresql.conf initdb just created. Loopback-only per Part J (security);
// memory values from the host-RAM formula (internal/pgtune); max_connections
// fixed at 50 to match config.yaml.tmpl's documented pool-ceiling comment.
func WritePostgresConf(dataDir string, port int, limits pgtune.Limits) error {
	confPath := filepath.Join(dataDir, "postgresql.conf")
	f, err := os.OpenFile(confPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", confPath, err)
	}
	defer f.Close()

	block := fmt.Sprintf(`
# --- pinger-setup managed block (native-mode install) ---
listen_addresses = '127.0.0.1'
port = %d
shared_buffers = %dMB
effective_cache_size = %dMB
max_connections = %d
temp_file_limit = %dMB
# --- end pinger-setup managed block ---
`, port, limits.SharedBuffersMB, limits.EffectiveCacheSizeMB, limits.MaxConnections, limits.TempFileLimitMB)

	_, err = f.WriteString(block)
	return err
}

// Start runs `pg_ctl start -w`, which blocks until the server is accepting
// connections (or the internal timeout elapses) — no separate readiness
// polling needed on our side. The 300s timeout (not Postgres's own 60s
// default) accounts for crash recovery after an unclean shutdown, which on
// slower disks (observed: a nested-virtualized VM) can itself take over a
// minute before the server even starts accepting connections.
func Start(pgCtlBin, dataDir, logPath string) error {
	cmd := exec.Command(pgCtlBin, "start", "-D", dataDir, "-l", logPath, "-w", "-t", "300")
	out, err := run(cmd)
	if err != nil {
		return fmt.Errorf("pg_ctl start: %w: %s", err, out)
	}
	return nil
}

// Stop runs `pg_ctl stop -m fast` — the safe, correct shutdown path (unlike
// signaling the postmaster directly, which internal/procs uses for the
// other supervised processes).
func Stop(pgCtlBin, dataDir string) error {
	cmd := exec.Command(pgCtlBin, "stop", "-D", dataDir, "-m", "fast")
	out, err := run(cmd)
	if err != nil {
		return fmt.Errorf("pg_ctl stop: %w: %s", err, out)
	}
	return nil
}

// Running reports whether pg_ctl considers the server running, using its
// own documented exit codes: 0 = running, 3 = not running, 4 = data
// directory doesn't exist/unreadable. Any other exit code is a real error.
func Running(pgCtlBin, dataDir string) (bool, error) {
	cmd := exec.Command(pgCtlBin, "status", "-D", dataDir)
	out, err := run(cmd)
	if err == nil {
		return true, nil
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		return false, fmt.Errorf("pg_ctl status: %w: %s", err, out)
	}
	switch exitErr.ExitCode() {
	case 3:
		return false, nil
	case 4:
		return false, fmt.Errorf("pg_ctl status: data directory %s is unreadable or does not exist", dataDir)
	default:
		return false, fmt.Errorf("pg_ctl status: unexpected exit code %d: %s", exitErr.ExitCode(), out)
	}
}
