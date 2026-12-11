package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pinger/installer/internal/archive"
	"pinger/installer/internal/autostart"
	"pinger/installer/internal/layout"
	"pinger/installer/internal/manifest"
	"pinger/installer/internal/pgctl"
	"pinger/installer/internal/pgtune"
	"pinger/installer/internal/procs"
	"pinger/installer/internal/render"
	"pinger/installer/internal/secrets"
	"pinger/installer/internal/verify"
	"pinger/installer/internal/voltune"
)

// exeSuffix/binName let install logic stay OS-agnostic; the payload always
// carries the right binaries for the OS pinger-setup itself was built for.
var exeSuffix = map[bool]string{true: ".exe", false: ""}[runtime.GOOS == "windows"]

func pgsqlArchiveName() string {
	if runtime.GOOS == "windows" {
		return "pgsql-windows-amd64.zip"
	}
	return "pgsql-linux-amd64.tar.gz"
}

func componentArchiveName(base string) string {
	if runtime.GOOS == "windows" {
		return base + "-windows-amd64.zip"
	}
	return base + "-linux-amd64.tar.gz"
}

// extractPgsql handles a real asymmetry between the two pgsql payloads: the
// EDB Windows zip's own entries already start with "pgsql/" (so it must be
// extracted directly into versionDir, or the result double-nests as
// versionDir/pgsql/pgsql/...), while buildtools/pgbundle's Linux tar.gz has
// no such prefix (its entries start at bin/, lib/, client/) and needs to be
// extracted into an explicit versionDir/pgsql subdirectory to land in the
// same place. Both ultimately produce versionDir/pgsql/bin/... .
func extractPgsql(src, versionDir string) error {
	if runtime.GOOS == "windows" {
		if err := archive.ExtractZip(src, versionDir); err != nil {
			return err
		}
		return removePgAdmin(versionDir)
	}
	return archive.ExtractTarGz(src, filepath.Join(versionDir, "pgsql"))
}

// removePgAdmin deletes the pgAdmin 4 GUI tool that EDB's Windows Postgres
// zip bundles alongside the actual server binaries -- ~700MB (roughly 40% of
// a full install's footprint) for a fully interactive database-browsing GUI
// this headless service never launches and never references (it only ever
// calls pg_ctl/postgres/psql from pgsql/bin). Best-effort: pgAdmin's own
// directory name/version can shift between EDB releases, so a miss here
// just means an unstripped install, not an install failure.
func removePgAdmin(versionDir string) error {
	matches, err := filepath.Glob(filepath.Join(versionDir, "pgsql", "pgAdmin*"))
	if err != nil {
		return nil
	}
	for _, m := range matches {
		os.RemoveAll(m)
	}
	return nil
}

func extractArchiveFlatten(src, dst string) error {
	if runtime.GOOS == "windows" {
		return archive.ExtractZipFlatten(src, dst)
	}
	return archive.ExtractTarGzFlatten(src, dst)
}

func runInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	profile := fs.String("profile", "full", "full|minimal")
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	dataDir := fs.String("data-dir", "", "data root (default: OS user-mode default)")
	payloadDir := fs.String("payload-dir", "", "path to the extracted bundle's payload/ directory (required)")
	appPort := fs.Int("app-port", 8080, "backend HTTP port")
	dbPort := fs.Int("db-port", 5432, "PostgreSQL port")
	promPort := fs.Int("prometheus-port", 9090, "Prometheus port (full profile only)")
	grafanaPort := fs.Int("grafana-port", 3001, "Grafana port (full profile only)")
	adminUsername := fs.String("admin-username", "admin", "first-admin account username")
	adminPasswordFile := fs.String("admin-password-file", "", "file containing the first-admin password (defaults to \""+defaultAdminPassword+"\" if omitted)")
	adoptData := fs.Bool("adopt-data", false, "adopt an existing data directory (--data-dir) instead of initializing a fresh one -- run `pinger-setup validate-data` first to check compatibility")
	yes := fs.Bool("yes", false, "confirm a non-interactive install (required; there is no interactive wizard yet)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if !*yes {
		return fmt.Errorf("pass --yes to confirm (no interactive wizard implemented yet)")
	}
	if *payloadDir == "" {
		return fmt.Errorf("--payload-dir is required")
	}
	if *profile != "full" && *profile != "minimal" {
		return fmt.Errorf("--profile must be \"full\" or \"minimal\", got %q", *profile)
	}

	if *installDir == "" {
		d, err := layout.DefaultInstallRoot(layout.User)
		if err != nil {
			return fmt.Errorf("resolve default install dir: %w", err)
		}
		*installDir = d
	}
	if *dataDir == "" {
		d, err := layout.DefaultDataRoot(layout.User)
		if err != nil {
			return fmt.Errorf("resolve default data dir: %w", err)
		}
		*dataDir = d
	}

	paths := layout.New(*installDir, *dataDir)
	if manifest.Exists(paths.InstallManifestPath()) {
		return fmt.Errorf("already installed at %s (upgrade/uninstall aren't implemented yet)", *installDir)
	}

	if *adoptData {
		fmt.Println("Validating adoptable data at " + *dataDir + "...")
		var failed []string
		for _, c := range checkAdoptableData(*dataDir, *payloadDir, false) {
			fmt.Println("  " + c.String())
			if !c.OK {
				failed = append(failed, c.Name)
			}
		}
		if len(failed) > 0 {
			return fmt.Errorf("--adopt-data: %s failed validation (%s) -- run `pinger-setup validate-data --data-dir %s --payload-dir %s` for details",
				*dataDir, strings.Join(failed, ", "), *dataDir, *payloadDir)
		}
	} else if entries, err := os.ReadDir(filepath.Join(*dataDir, "pgdata")); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s already contains data (pgdata is non-empty) -- pass --adopt-data to reuse it (see `pinger-setup validate-data`), or point --data-dir at an empty directory", *dataDir)
	}

	full := *profile == "full"

	fmt.Println("[1/8] Creating install/data directories...")
	if err := paths.EnsureInstallDirs(); err != nil {
		return err
	}
	if err := paths.EnsureDataDirs(); err != nil {
		return err
	}

	fmt.Println("[2/8] Extracting payload...")
	// Copy the running pinger-setup binary itself into the install root:
	// start/stop/status and the autostart task must all point at a stable
	// path (Part B: "<install-root>/pinger-setup(.exe)"), not wherever the
	// extracted bundle happened to be run from -- the user may delete that
	// afterward.
	selfPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve running pinger-setup path: %w", err)
	}
	installedSetupPath := filepath.Join(*installDir, "pinger-setup"+exeSuffix)
	if err := archive.CopyFile(selfPath, installedSetupPath); err != nil {
		return fmt.Errorf("copy pinger-setup into install root: %w", err)
	}

	versionDir := paths.VersionDir(version)
	if err := archive.CopyDir(filepath.Join(*payloadDir, "app", "bin"), filepath.Join(versionDir, "bin")); err != nil {
		return fmt.Errorf("copy app/bin: %w", err)
	}
	if err := archive.CopyDir(filepath.Join(*payloadDir, "app", "frontend-dist"), filepath.Join(versionDir, "frontend", "dist")); err != nil {
		return fmt.Errorf("copy app/frontend-dist: %w", err)
	}
	if err := extractPgsql(filepath.Join(*payloadDir, pgsqlArchiveName()), versionDir); err != nil {
		return fmt.Errorf("extract postgres payload: %w", err)
	}
	if full {
		if err := extractArchiveFlatten(filepath.Join(*payloadDir, componentArchiveName("prometheus")), filepath.Join(versionDir, "prometheus")); err != nil {
			return fmt.Errorf("extract prometheus payload: %w", err)
		}
		if err := extractArchiveFlatten(filepath.Join(*payloadDir, componentArchiveName("grafana")), filepath.Join(versionDir, "grafana")); err != nil {
			return fmt.Errorf("extract grafana payload: %w", err)
		}
	}

	fmt.Println("[3/8] Pointing current -> " + version + "...")
	if err := layout.SetCurrent(paths, version); err != nil {
		return err
	}
	currentDir := paths.CurrentDir()

	dbPasswordPath := filepath.Join(paths.SecretsDir(), "db_password")
	var sec secrets.All
	if *adoptData {
		fmt.Println("[4/8] Reusing secrets from adopted data directory...")
		// db_password MUST already exist (checkAdoptableData already verified
		// this above) -- it has to match the "pinger" role's password baked
		// into pgdata by whatever initdb originally created it. The other
		// three secrets don't need to match anything already on disk, so any
		// missing one is simply generated and persisted like a fresh install.
		dbPasswordRaw, err := os.ReadFile(dbPasswordPath)
		if err != nil {
			return fmt.Errorf("--adopt-data: read existing db_password: %w", err)
		}
		sec.DBPassword = strings.TrimSpace(string(dbPasswordRaw))
		if sec.JWTSecret, err = loadOrGenerateSecret(filepath.Join(paths.SecretsDir(), "jwt.secret"), secrets.JWT); err != nil {
			return err
		}
		if sec.GrafanaAdminPassword, err = loadOrGenerateSecret(filepath.Join(paths.SecretsDir(), "grafana_admin_password"), func() (string, error) { return secrets.Token(24) }); err != nil {
			return err
		}
		if sec.GrafanaServiceKey, err = loadOrGenerateSecret(filepath.Join(paths.SecretsDir(), "grafana_service_key"), func() (string, error) { return secrets.Token(32) }); err != nil {
			return err
		}
	} else {
		fmt.Println("[4/8] Generating secrets...")
		var err error
		sec, err = secrets.Generate()
		if err != nil {
			return err
		}
		if err := secrets.WriteRestricted(filepath.Join(paths.SecretsDir(), "jwt.secret"), []byte(sec.JWTSecret)); err != nil {
			return err
		}
		if err := secrets.WriteRestricted(dbPasswordPath, []byte(sec.DBPassword)); err != nil {
			return err
		}
		if err := secrets.WriteRestricted(filepath.Join(paths.SecretsDir(), "grafana_admin_password"), []byte(sec.GrafanaAdminPassword)); err != nil {
			return err
		}
		if err := secrets.WriteRestricted(filepath.Join(paths.SecretsDir(), "grafana_service_key"), []byte(sec.GrafanaServiceKey)); err != nil {
			return err
		}
	}

	var adminPassword string
	if !*adoptData {
		adminPassword, err = resolveAdminPassword(*adminPasswordFile, paths)
		if err != nil {
			return err
		}
	}

	fmt.Println("[5/8] Initializing PostgreSQL...")
	pgBinDir := filepath.Join(currentDir, "pgsql", "bin")
	limits, err := pgtune.ComputeForHost()
	if err != nil {
		return fmt.Errorf("compute host memory limits: %w", err)
	}
	if *adoptData {
		fmt.Println("  --adopt-data: skipping initdb (reusing existing pgdata)")
	} else if err := pgctl.InitDB(filepath.Join(pgBinDir, "initdb"+exeSuffix), paths.PgDataDir(), "pinger", dbPasswordPath); err != nil {
		return err
	}
	if err := pgctl.WritePostgresConf(paths.PgDataDir(), *dbPort, limits); err != nil {
		return err
	}
	if err := pgctl.Start(filepath.Join(pgBinDir, "pg_ctl"+exeSuffix), paths.PgDataDir(), filepath.Join(paths.LogsDir(), "postgres.log")); err != nil {
		return err
	}
	if *adoptData {
		fmt.Println("  --adopt-data: skipping CREATE DATABASE (adopted pgdata already has \"pinger\")")
	} else if err := pgctl.CreateDatabase(filepath.Join(currentDir, "pgsql"), "127.0.0.1", *dbPort, "pinger", sec.DBPassword, "pinger"); err != nil {
		// initdb only creates the "pinger" superuser role plus the fixed
		// postgres/template0/template1 databases -- config.yaml.tmpl's DSN
		// connects to an application database named "pinger" that doesn't exist
		// until we create it.
		return err
	}

	fmt.Println("[6/8] Rendering config...")
	// mem-reduction-plan.md Step 1 partition-compaction disk-space gate:
	// size volume_capacity_gb from this host's free disk at install time
	// (voltune.Compute), same host-adaptive spirit as PostgresMemLimitMB
	// above. Windows-only -- the live compaction-gate check backing
	// host_free_space_path isn't implemented on other platforms (see
	// backend/internal/rollup/hostfreespace_other.go), so leaving both
	// fields zero there is correct, not a missed case.
	var volumeCapacityGB int
	var hostFreeSpacePath string
	if runtime.GOOS == "windows" {
		if _, free, err := diskFreeBytes(paths.DataRoot); err == nil {
			if gb := voltune.Compute(free); gb > 0 {
				volumeCapacityGB = gb
				hostFreeSpacePath = paths.DataRoot
			}
		}
	}

	templatesDir := filepath.Join(*payloadDir, "templates")
	rdata := render.Data{
		AppHost:                 "127.0.0.1",
		AppPort:                 *appPort,
		JWTSecret:               sec.JWTSecret,
		DBPort:                  *dbPort,
		DBPassword:              sec.DBPassword,
		PostgresMemLimitMB:      limits.PostgresMemLimitMB,
		VolumeCapacityGB:        volumeCapacityGB,
		HostFreeSpacePath:       hostFreeSpacePath,
		PrometheusEnabled:       full,
		PrometheusPort:          *promPort,
		GrafanaEnabled:          full,
		GrafanaPort:             *grafanaPort,
		GrafanaAdminPassword:    sec.GrafanaAdminPassword,
		GrafanaServiceKey:       sec.GrafanaServiceKey,
		DataDir:                 paths.DataRoot,
		CurrentDir:              currentDir,
		PgBinDir:                pgBinDir,
		// GrafanaDashboardsDir intentionally lives under paths.DataRoot, not currentDir:
		// currentDir is an NTFS junction (mklink /J) on Windows, and Grafana's dashboard
		// provisioner calls filepath.EvalSymlinks() on this directory every
		// updateIntervalSeconds (grafana-dashboards.yml.tmpl) -- that fails to resolve
		// through the junction ("Failed to read content of symlinked path"), and its
		// fallback to the un-resolved path then fails Lstat too, so dashboards never
		// actually get provisioned (404s on /api/dashboards/uid/...) even though the
		// JSON files are physically present. DataRoot is a real directory, matching how
		// grafana.ini.tmpl's data/logs/plugins paths already avoid the junction.
		GrafanaDashboardsDir:    filepath.Join(paths.DataRoot, "grafana", "provisioning", "dashboards"),
		ResourceGovernorEnabled: true,
	}
	if err := render.Render(templatesDir, "config.yaml.tmpl", rdata, paths.ConfigPath()); err != nil {
		return err
	}
	if full {
		if err := render.Render(templatesDir, "prometheus.yml.tmpl", rdata, paths.PrometheusYmlPath()); err != nil {
			return err
		}
		// prometheus.yml.tmpl's rule_files entry ("rules/pingo-recording.yml")
		// is relative to prometheus.yml itself (DataDir), matching this copy
		// destination. Copied verbatim, not templated (deploy/templates/README.md).
		if err := archive.CopyDir(filepath.Join(templatesDir, "prometheus-rules"), filepath.Join(paths.DataRoot, "rules")); err != nil {
			return fmt.Errorf("copy prometheus recording rules: %w", err)
		}
		if err := render.Render(templatesDir, "grafana.ini.tmpl", rdata, paths.GrafanaIniPath()); err != nil {
			return err
		}
		if err := render.Render(templatesDir, "grafana-datasources.yml.tmpl", rdata, filepath.Join(paths.DataRoot, "grafana", "provisioning", "datasources", "datasource.yml")); err != nil {
			return err
		}
		if err := render.Render(templatesDir, "grafana-dashboards.yml.tmpl", rdata, filepath.Join(paths.DataRoot, "grafana", "provisioning", "dashboards", "dashboard.yml")); err != nil {
			return err
		}
		if err := archive.CopyDir(filepath.Join(templatesDir, "dashboards"), rdata.GrafanaDashboardsDir); err != nil {
			fmt.Fprintf(os.Stderr, "  (skipping dashboard JSONs: %v)\n", err)
		}
	}

	fmt.Println("[7/8] Bootstrapping first admin and starting services...")
	if *adoptData {
		fmt.Println("  --adopt-data: skipping create-admin -- reusing whatever admin account(s) already exist in the adopted database")
	} else if err := runCreateAdminSubprocess(filepath.Join(currentDir, "bin", "pinger"+exeSuffix), paths.ConfigPath(), *adminUsername, adminPassword); err != nil {
		return fmt.Errorf("create-admin: %w", err)
	}

	if full {
		promArgs := []string{
			"--config.file=" + paths.PrometheusYmlPath(),
			"--storage.tsdb.path=" + paths.PrometheusDataDir(),
			"--storage.tsdb.retention.time=15d",
			"--storage.tsdb.retention.size=5GB",
			fmt.Sprintf("--web.listen-address=127.0.0.1:%d", *promPort),
			"--web.enable-lifecycle",
			"--query.timeout=30s",
			"--query.lookback-delta=75m",
		}
		if _, err := procs.Start(filepath.Join(currentDir, "prometheus", "prometheus"+exeSuffix), promArgs, os.Environ(),
			currentDir, filepath.Join(paths.LogsDir(), "prometheus.log"), filepath.Join(paths.RunDir(), "prometheus.pid")); err != nil {
			return fmt.Errorf("start prometheus: %w", err)
		}

		grafanaArgs := []string{"server", "--config", paths.GrafanaIniPath(), "--homepath", filepath.Join(currentDir, "grafana")}
		if _, err := procs.Start(filepath.Join(currentDir, "grafana", "bin", "grafana"+exeSuffix), grafanaArgs, os.Environ(),
			filepath.Join(currentDir, "grafana"), filepath.Join(paths.LogsDir(), "grafana.log"), filepath.Join(paths.RunDir(), "grafana.pid")); err != nil {
			return fmt.Errorf("start grafana: %w", err)
		}
	}

	backendEnv := append(os.Environ(),
		"CONFIG_PATH="+paths.ConfigPath(),
		"PINGER_FRONTEND_DIR="+filepath.Join(currentDir, "frontend", "dist"),
		"GIN_MODE=release",
	)
	if _, err := procs.Start(filepath.Join(currentDir, "bin", "pinger"+exeSuffix), nil, backendEnv,
		currentDir, filepath.Join(paths.LogsDir(), "pinger.log"), filepath.Join(paths.RunDir(), "pinger.pid")); err != nil {
		return fmt.Errorf("start backend: %w", err)
	}

	fmt.Println("[8/8] Verifying full mode...")
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", *appPort)
	var detail string
	if *adoptData {
		// We don't have valid admin credentials for whatever account(s)
		// already exist in the adopted database, so waitForFullMode's
		// login-based check would always fail here even on a healthy
		// backend -- fall back to the healthz-only readiness check
		// cmd_upgrade.go's revert decision already relies on.
		if !waitForHealthzOK(baseURL, 30*time.Second) {
			return fmt.Errorf("install completed but backend did not become healthy -- check %s", filepath.Join(paths.LogsDir(), "pinger.log"))
		}
		detail = "healthz OK (admin-login verification skipped for --adopt-data: adopted database's existing admin credentials are unknown to the installer)"
	} else {
		ok, d, err := waitForFullMode(baseURL, *adminUsername, adminPassword, 30*time.Second)
		if err != nil {
			return fmt.Errorf("verify: %w", err)
		}
		if !ok {
			return fmt.Errorf("install completed but backend did not reach full mode: %s", d)
		}
		detail = d
	}

	fmt.Println("Registering autostart...")
	autostartNote := ""
	autostartMethod, err := autostart.Install(autostart.Config{PingerSetupPath: installedSetupPath, InstallDir: *installDir})
	if err != nil {
		// Non-fatal: the install itself succeeded and is fully usable via
		// `pinger-setup start`; only reboot-survival is affected.
		autostartNote = fmt.Sprintf("autostart registration failed (%v) -- run `pinger-setup start` manually after reboot", err)
		fmt.Fprintln(os.Stderr, "  warning: "+autostartNote)
		autostartMethod = "none"
	} else {
		fmt.Println("  -> " + autostartMethod)
	}

	m := manifest.Manifest{
		Version:         version,
		Mode:            "native",
		Profile:         *profile,
		Privilege:       "user",
		InstallRoot:     *installDir,
		DataRoot:        *dataDir,
		AppHost:         "127.0.0.1",
		AppPort:         *appPort,
		DBPort:          *dbPort,
		PrometheusPort:  *promPort,
		GrafanaPort:     *grafanaPort,
		AutostartMethod: autostartMethod,
		AdminUsername:   *adminUsername,
	}
	if err := m.Save(paths.InstallManifestPath()); err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("Install complete: " + detail)
	fmt.Printf("URL: %s\n", baseURL)
	if *adoptData {
		fmt.Println("Adopted existing data -- log in with whatever admin account(s) already existed in that data directory.")
	} else {
		fmt.Printf("Admin username: %s\n", *adminUsername)
		if *adminPasswordFile == "" {
			fmt.Printf("Admin password (default -- change it after first login): %s\n", adminPassword)
		}
	}
	if autostartNote != "" {
		fmt.Println(autostartNote)
	}
	printLingerReminder()
	fmt.Printf("Data dir: %s\n", *dataDir)
	return nil
}

// defaultAdminPassword is used whenever --admin-password-file is omitted.
// NOTE: this is a known, guessable credential by design (user-requested
// default), not a generated secret -- change it after first login if this
// install is reachable from anywhere but localhost. backend/cmd/pinger/admin.go's
// minimum length was lowered from 8 to 5 specifically so this fits.
const defaultAdminPassword = "admin"

// loadOrGenerateSecret returns the existing secret at path if present
// (--adopt-data: reuse whatever this data directory already has), or
// generates and persists a fresh one via gen otherwise.
func loadOrGenerateSecret(path string, gen func() (string, error)) (string, error) {
	if data, err := os.ReadFile(path); err == nil {
		return strings.TrimSpace(string(data)), nil
	}
	v, err := gen()
	if err != nil {
		return "", err
	}
	if err := secrets.WriteRestricted(path, []byte(v)); err != nil {
		return "", err
	}
	return v, nil
}

func resolveAdminPassword(passwordFile string, paths layout.Paths) (string, error) {
	if passwordFile == "" {
		return defaultAdminPassword, nil
	}
	data, err := os.ReadFile(passwordFile)
	if err != nil {
		return "", fmt.Errorf("read --admin-password-file: %w", err)
	}
	return string(data), nil
}

func runCreateAdminSubprocess(pingerBin, configPath, username, password string) error {
	pwFile, err := os.CreateTemp("", "admin-pw-*.txt")
	if err != nil {
		return err
	}
	pwPath := pwFile.Name()
	defer os.Remove(pwPath)
	if _, err := pwFile.WriteString(password); err != nil {
		pwFile.Close()
		return err
	}
	pwFile.Close()

	cmd := exec.Command(pingerBin, "create-admin", "--username", username, "--password-file", pwPath)
	cmd.Env = append(os.Environ(), "CONFIG_PATH="+configPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// waitForFullMode polls verify.FullMode until it succeeds or timeout elapses
// — the backend needs a moment after Start() to bind its listener.
func waitForFullMode(baseURL, username, password string, timeout time.Duration) (bool, string, error) {
	deadline := time.Now().Add(timeout)
	var lastOK bool
	var lastDetail string
	var lastErr error
	for time.Now().Before(deadline) {
		lastOK, lastDetail, lastErr = verify.FullMode(baseURL, username, password, 5*time.Second)
		if lastErr == nil && lastOK {
			return true, lastDetail, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return lastOK, lastDetail, lastErr
}
