package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"pinger/installer/internal/layout"
	"pinger/installer/internal/manifest"
	"pinger/installer/internal/pgctl"
	"pinger/installer/internal/procs"
	"pinger/installer/internal/verify"
)

// loadInstall resolves the install/data paths and manifest for an existing
// install, defaulting to the same OS/user-mode paths runInstall uses.
func loadInstall(installDirFlag string) (layout.Paths, manifest.Manifest, error) {
	installDir := installDirFlag
	if installDir == "" {
		d, err := layout.DefaultInstallRoot(layout.User)
		if err != nil {
			return layout.Paths{}, manifest.Manifest{}, err
		}
		installDir = d
	}
	tmpPaths := layout.New(installDir, "")
	if !manifest.Exists(tmpPaths.InstallManifestPath()) {
		return layout.Paths{}, manifest.Manifest{}, fmt.Errorf("no install found at %s (run `pinger-setup install` first)", installDir)
	}
	m, err := manifest.Load(tmpPaths.InstallManifestPath())
	if err != nil {
		return layout.Paths{}, manifest.Manifest{}, err
	}
	return layout.New(m.InstallRoot, m.DataRoot), m, nil
}

func runStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}

	useColor := setupConsole()
	c := colorizer(useColor)
	printStartupBanner(c)
	fmt.Println(c("Starting Pingo - please do not close this window until it finishes.", ansiBold+ansiYellow))
	fmt.Println()

	currentDir := paths.CurrentDir()
	pgBinDir := filepath.Join(currentDir, "pgsql", "bin")

	// Idempotent: each step below skips anything already running.
	running, err := pgctl.Running(filepath.Join(pgBinDir, "pg_ctl"+exeSuffix), paths.PgDataDir())
	if err != nil {
		return fmt.Errorf("check postgres status: %w", err)
	}
	if !running {
		fmt.Println(c("  ... starting database", ansiYellow))
		if err := pgctl.Start(filepath.Join(pgBinDir, "pg_ctl"+exeSuffix), paths.PgDataDir(), filepath.Join(paths.LogsDir(), "postgres.log")); err != nil {
			return fmt.Errorf("start postgres: %w", err)
		}
		fmt.Println(c("  [OK] Database", ansiGreen))
	} else {
		fmt.Println(c("  [OK] Database (already running)", ansiGreen))
	}

	serviceLabels := map[string]string{"prometheus": "Prometheus", "grafana": "Grafana", "backend": "Pingo service"}
	if err := startSupervisedServices(paths, m, func(service string, alreadyRunning bool) {
		label := serviceLabels[service]
		if label == "" {
			label = service
		}
		if alreadyRunning {
			fmt.Println(c("  [OK] "+label+" (already running)", ansiGreen))
		} else {
			fmt.Println(c("  ... starting "+label, ansiYellow))
		}
	}); err != nil {
		return err
	}
	// startSupervisedServices reports each service as it *begins* starting,
	// so without this the last one would sit at "... starting" with nothing
	// ever confirming it. A nil error above means they all launched.
	fmt.Println(c("  [OK] All services started", ansiGreen))

	fmt.Println()
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	if waitForHealthzOKAnimated(baseURL, c, 30*time.Second) {
		fmt.Println()
		fmt.Println(c("  [OK] Pingo is ready.", ansiBold+ansiGreen))
		fmt.Println()
		fmt.Println(c("        Open in your browser:  ", ansiBold) + c(baseURL, ansiBold+ansiBlue))
	} else {
		fmt.Println()
		fmt.Println(c("  [!] Services started, but Pingo is not responding yet.", ansiYellow))
		fmt.Println(c("      Run `pinger-setup status` in a few moments to check.", ansiYellow))
	}
	fmt.Println()

	closeCountdown(c, 5*time.Second)
	return nil
}

// bannerLines is the PINGO wordmark as plain ASCII art. Deliberately ASCII
// only -- not Unicode box-drawing, and not Hebrew: a real Windows logon
// console renders neither reliably (the default console font simply has no
// glyphs for them), which is exactly why this whole banner was rewritten
// from its first Hebrew/box-drawing version.
var bannerLines = []string{
	"  ____  _                    ",
	" |  _ \\(_)_ __   __ _  ___   ",
	" | |_) | | '_ \\ / _` |/ _ \\  ",
	" |  __/| | | | | (_| | (_) | ",
	" |_|   |_|_| |_|\\__, |\\___/  ",
	"                |___/        ",
}

func printStartupBanner(c func(text, code string) string) {
	// Match the ASCII art's own width so the subtitle and rule line up
	// under the wordmark instead of overhanging it.
	width := 0
	for _, line := range bannerLines {
		if n := utf8.RuneCountInString(line); n > width {
			width = n
		}
	}
	fmt.Println()
	for _, line := range bannerLines {
		fmt.Println(c(line, ansiBold+ansiBlue))
	}
	fmt.Println(c(centerPad("Network Monitoring System", width), ansiBlue))
	fmt.Println(c(strings.Repeat("-", width), ansiBlue))
	fmt.Println()
}

func centerPad(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	left := (width - n) / 2
	right := width - n - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}

// waitForHealthzOKAnimated is waitForHealthzOK (cmd_upgrade.go) with a
// visible dot-trail printed as it polls, so the console doesn't look frozen
// during the wait -- the exact symptom being fixed here for the startup
// console (the GUI installer had the analogous "looks done/stuck" problem
// fixed separately via the progress bar).
func waitForHealthzOKAnimated(baseURL string, c func(text, code string) string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	fmt.Print(c("  ... waiting for Pingo to be ready", ansiYellow))
	for time.Now().Before(deadline) {
		hz, err := verify.Healthz(baseURL, 5*time.Second)
		if err == nil && hz.OK {
			fmt.Println()
			return true
		}
		fmt.Print(c(".", ansiYellow))
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Println()
	return false
}

// closeCountdown shows a visible countdown before this process exits on its
// own -- the console this runs in is launched fresh at every Windows logon
// (Task Scheduler / HKCU Run, see internal/autostart), so leaving it open
// indefinitely would mean a stray window after every single login; a silent
// immediate exit would instead read as the window vanishing without warning
// right after telling the user Pingo is ready. The countdown splits the
// difference.
func closeCountdown(c func(text, code string) string, d time.Duration) {
	secs := int(d.Seconds())
	for i := secs; i > 0; i-- {
		// Trailing spaces pad over the previous, longer line ("10" -> "9"),
		// since \r only moves the cursor, it doesn't clear what's there.
		fmt.Printf("\r%s", c(fmt.Sprintf("  This window will close in %d...  ", i), ansiBlue))
		time.Sleep(1 * time.Second)
	}
	fmt.Println()
}

// startSupervisedServices starts prometheus/grafana (full profile only) and
// the backend, idempotently (skips anything already running). Postgres is
// NOT included -- callers that need it started use pgctl.Start directly,
// since upgrade/revert flows need to sequence it separately from these three.
// Shared by runStart, runUpgrade, and revertUpgrade so the exact same
// idempotent start logic backs all three. status, if non-nil, is called as
// (service, alreadyRunning) instead of the default plain English line --
// runStart passes a Hebrew/colored callback; upgrade/rollback leave it nil
// and keep their original plain-English output unchanged.
func startSupervisedServices(paths layout.Paths, m manifest.Manifest, status func(service string, alreadyRunning bool)) error {
	report := status
	if report == nil {
		report = func(service string, alreadyRunning bool) {
			if alreadyRunning {
				fmt.Println(service + " already running")
			} else {
				fmt.Println("starting " + service + "...")
			}
		}
	}
	currentDir := paths.CurrentDir()

	if m.Profile == "full" {
		if _, alreadyUp, _ := procs.Status(filepath.Join(paths.RunDir(), "prometheus.pid")); !alreadyUp {
			report("prometheus", false)
			promArgs := []string{
				"--config.file=" + paths.PrometheusYmlPath(),
				"--storage.tsdb.path=" + paths.PrometheusDataDir(),
				"--storage.tsdb.retention.time=15d",
				"--storage.tsdb.retention.size=5GB",
				fmt.Sprintf("--web.listen-address=127.0.0.1:%d", m.PrometheusPort),
				"--web.enable-lifecycle",
				"--query.timeout=30s",
				"--query.lookback-delta=75m",
			}
			if _, err := procs.Start(filepath.Join(currentDir, "prometheus", "prometheus"+exeSuffix), promArgs, os.Environ(),
				currentDir, filepath.Join(paths.LogsDir(), "prometheus.log"), filepath.Join(paths.RunDir(), "prometheus.pid")); err != nil {
				return fmt.Errorf("start prometheus: %w", err)
			}
		} else {
			report("prometheus", true)
		}

		if _, alreadyUp, _ := procs.Status(filepath.Join(paths.RunDir(), "grafana.pid")); !alreadyUp {
			report("grafana", false)
			grafanaArgs := []string{"server", "--config", paths.GrafanaIniPath(), "--homepath", filepath.Join(currentDir, "grafana")}
			if _, err := procs.Start(filepath.Join(currentDir, "grafana", "bin", "grafana"+exeSuffix), grafanaArgs, os.Environ(),
				filepath.Join(currentDir, "grafana"), filepath.Join(paths.LogsDir(), "grafana.log"), filepath.Join(paths.RunDir(), "grafana.pid")); err != nil {
				return fmt.Errorf("start grafana: %w", err)
			}
		} else {
			report("grafana", true)
		}
	}

	if _, alreadyUp, _ := procs.Status(filepath.Join(paths.RunDir(), "pinger.pid")); !alreadyUp {
		report("backend", false)
		backendEnv := append(os.Environ(),
			"CONFIG_PATH="+paths.ConfigPath(),
			"PINGER_FRONTEND_DIR="+filepath.Join(currentDir, "frontend", "dist"),
			"GIN_MODE=release",
		)
		if _, err := procs.Start(filepath.Join(currentDir, "bin", "pinger"+exeSuffix), nil, backendEnv,
			currentDir, filepath.Join(paths.LogsDir(), "pinger.log"), filepath.Join(paths.RunDir(), "pinger.pid")); err != nil {
			return fmt.Errorf("start backend: %w", err)
		}
	} else {
		report("backend", true)
	}
	return nil
}

func runStop(args []string) error {
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}
	currentDir := paths.CurrentDir()
	pgBinDir := filepath.Join(currentDir, "pgsql", "bin")

	fmt.Println("stopping backend...")
	if err := procs.Stop(filepath.Join(paths.RunDir(), "pinger.pid"), 10*time.Second); err != nil {
		return fmt.Errorf("stop backend: %w", err)
	}

	if m.Profile == "full" {
		fmt.Println("stopping grafana...")
		if err := procs.Stop(filepath.Join(paths.RunDir(), "grafana.pid"), 10*time.Second); err != nil {
			return fmt.Errorf("stop grafana: %w", err)
		}
		fmt.Println("stopping prometheus...")
		if err := procs.Stop(filepath.Join(paths.RunDir(), "prometheus.pid"), 10*time.Second); err != nil {
			return fmt.Errorf("stop prometheus: %w", err)
		}
	}

	fmt.Println("stopping postgres...")
	if err := pgctl.Stop(filepath.Join(pgBinDir, "pg_ctl"+exeSuffix), paths.PgDataDir()); err != nil {
		return fmt.Errorf("stop postgres: %w", err)
	}

	fmt.Println("stop complete")
	return nil
}

func runRestart(args []string) error {
	if err := runStop(args); err != nil {
		return err
	}
	return runStart(args)
}

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}
	currentDir := paths.CurrentDir()
	pgBinDir := filepath.Join(currentDir, "pgsql", "bin")

	pgUp, err := pgctl.Running(filepath.Join(pgBinDir, "pg_ctl"+exeSuffix), paths.PgDataDir())
	if err != nil {
		fmt.Printf("postgres: error checking status: %v\n", err)
	} else {
		printBool("postgres", pgUp)
	}

	if m.Profile == "full" {
		_, promUp, _ := procs.Status(filepath.Join(paths.RunDir(), "prometheus.pid"))
		printBool("prometheus", promUp)
		_, grafanaUp, _ := procs.Status(filepath.Join(paths.RunDir(), "grafana.pid"))
		printBool("grafana", grafanaUp)
	}

	_, backendUp, _ := procs.Status(filepath.Join(paths.RunDir(), "pinger.pid"))
	if !backendUp {
		fmt.Println("backend: not running")
		return nil
	}

	// This is the single most useful line status can print: a running
	// backend proves nothing about whether Postgres is actually reachable
	// (degraded mode keeps serving HTTP either way) — see Part F.
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	hz, err := verify.Healthz(baseURL, 5*time.Second)
	if err != nil {
		fmt.Printf("backend: running (but /healthz unreachable: %v)\n", err)
		return nil
	}
	if hz.OK {
		fmt.Println("backend: running (FULL MODE)")
	} else {
		reason := "unknown"
		if !hz.DatabaseOK {
			reason = "database unreachable"
		}
		fmt.Printf("backend: running (DEGRADED -- %s)\n", reason)
	}
	return nil
}

func printBool(name string, up bool) {
	if up {
		fmt.Printf("%s: running\n", name)
	} else {
		fmt.Printf("%s: not running\n", name)
	}
}
