package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"pinger/installer/internal/layout"
	"pinger/installer/internal/pgctl"
)

// bundledPGMajorVersion is the Postgres major version this offline bundle
// ships (third_party/manifest.json pins 16.14.x across the EDB Windows zip,
// zonky's Linux binaries, and the PGDG client tools). A pgdata directory
// initialized by any other major version cannot be adopted -- Postgres data
// directories aren't forward/backward compatible across major versions
// without running pg_upgrade, which pinger-setup does not implement.
const bundledPGMajorVersion = "16"

// dataCheck is one pass/fail line item in a validate-data report.
type dataCheck struct {
	Name string
	OK   bool
	Msg  string
}

func (c dataCheck) String() string {
	status := "FAIL"
	if c.OK {
		status = "OK"
	}
	return fmt.Sprintf("[%s] %-24s %s", status, c.Name, c.Msg)
}

func runValidateData(args []string) error {
	fs := flag.NewFlagSet("validate-data", flag.ExitOnError)
	dataDir := fs.String("data-dir", "", "existing data directory to check for adoption (required)")
	payloadDir := fs.String("payload-dir", "", "path to a bundle's extracted payload/ directory -- if given, actually starts postgres against this data using the bundled binaries and verifies db_password authenticates (recommended). Omitted: a quick structural-only check.")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dataDir == "" {
		return fmt.Errorf("--data-dir is required")
	}

	fmt.Printf("Checking %s for adoption...\n\n", *dataDir)
	checks := checkAdoptableData(*dataDir, *payloadDir, *payloadDir != "")
	ok := true
	for _, c := range checks {
		fmt.Println("  " + c.String())
		if !c.OK {
			ok = false
		}
	}
	fmt.Println()
	if !ok {
		return fmt.Errorf("not adoptable -- fix the FAIL line(s) above")
	}
	fmt.Printf("OK: %s looks adoptable.\n", *dataDir)
	fmt.Printf("Run: pinger-setup install --payload-dir <payload> --data-dir %s --adopt-data --yes\n", *dataDir)
	return nil
}

// checkAdoptableData runs every static (non-destructive) check that decides
// whether dataDir looks like a previously-initialized Pingo data directory
// safe to adopt into a fresh install. When liveCheck is true (payloadDir
// must then be non-empty), it also starts postgres against the existing
// pgdata using payloadDir's bundled binaries and the existing db_password
// secret, runs a trivial query as the "pinger" role against the "pinger"
// database, then stops it again -- proving the adopted secret and pgdata
// actually agree, rather than assuming a file being present means it's
// correct (this project's "measure, don't guess" DB-ops discipline).
func checkAdoptableData(dataDir, payloadDir string, liveCheck bool) []dataCheck {
	var checks []dataCheck

	info, err := os.Stat(dataDir)
	if err != nil || !info.IsDir() {
		return append(checks, dataCheck{"data-dir", false, fmt.Sprintf("does not exist or is not a directory: %s", dataDir)})
	}
	checks = append(checks, dataCheck{"data-dir", true, dataDir})

	paths := layout.Paths{DataRoot: dataDir}

	pgVersionRaw, err := os.ReadFile(filepath.Join(paths.PgDataDir(), "PG_VERSION"))
	pgdataOK := false
	if err != nil {
		checks = append(checks, dataCheck{"pgdata", false, fmt.Sprintf("no PG_VERSION file under %s (%v) -- not an initialized Postgres data directory", paths.PgDataDir(), err)})
	} else if got := strings.TrimSpace(string(pgVersionRaw)); got != bundledPGMajorVersion {
		checks = append(checks, dataCheck{"pgdata", false, fmt.Sprintf("PG_VERSION is %q, this bundle ships Postgres %s -- cross-major adoption isn't supported (would need pg_upgrade)", got, bundledPGMajorVersion)})
	} else {
		pgdataOK = true
		checks = append(checks, dataCheck{"pgdata", true, fmt.Sprintf("PG_VERSION %s matches bundled major version", got)})
	}

	dbPasswordPath := filepath.Join(paths.SecretsDir(), "db_password")
	dbPasswordRaw, err := os.ReadFile(dbPasswordPath)
	dbPassword := strings.TrimSpace(string(dbPasswordRaw))
	dbPasswordOK := err == nil && dbPassword != ""
	if !dbPasswordOK {
		checks = append(checks, dataCheck{"db_password", false, fmt.Sprintf("missing or empty %s -- required to authenticate as the \"pinger\" role this pgdata was initialized with", dbPasswordPath)})
	} else {
		checks = append(checks, dataCheck{"db_password", true, "present"})
	}

	for _, name := range []string{"jwt.secret", "grafana_admin_password", "grafana_service_key"} {
		p := filepath.Join(paths.SecretsDir(), name)
		if _, err := os.Stat(p); err != nil {
			checks = append(checks, dataCheck{name, true, "missing -- install will generate a fresh one (safe: nothing baked into pgdata depends on this value)"})
		} else {
			checks = append(checks, dataCheck{name, true, "present -- install will reuse it"})
		}
	}

	if !liveCheck {
		return checks
	}
	if !pgdataOK || !dbPasswordOK {
		return append(checks, dataCheck{"live-connect", false, "skipped: fix the failing check(s) above first"})
	}
	if payloadDir == "" {
		return append(checks, dataCheck{"live-connect", false, "skipped: --payload-dir is required for the live check"})
	}
	return append(checks, checkLiveConnect(paths, payloadDir, dbPassword))
}

var portConfRe = regexp.MustCompile(`(?m)^\s*port\s*=\s*(\d+)`)

// lastConfiguredPort returns the effective port from a postgresql.conf's
// contents. Postgres applies the LAST occurrence of a repeated setting, and
// pgctl.WritePostgresConf always appends its own uncommented "port = N" line
// after initdb's own commented-out default, so the last match is authoritative.
func lastConfiguredPort(conf string) (int, error) {
	matches := portConfRe.FindAllStringSubmatch(conf, -1)
	if len(matches) == 0 {
		return 0, fmt.Errorf("no \"port = N\" line found in postgresql.conf")
	}
	return strconv.Atoi(matches[len(matches)-1][1])
}

// checkLiveConnect extracts payloadDir's bundled postgres binaries to a
// scratch directory, starts them against the real pgdata being validated
// (on whatever port that data's own postgresql.conf already specifies),
// authenticates as "pinger" with dbPassword and queries the "pinger"
// database, then always stops postgres again before returning -- this is
// exactly what --adopt-data is going to do for real later, just torn down
// immediately afterward instead of left running.
func checkLiveConnect(paths layout.Paths, payloadDir, dbPassword string) dataCheck {
	tmpDir, err := os.MkdirTemp("", "pingo-validate-pg-*")
	if err != nil {
		return dataCheck{"live-connect", false, fmt.Sprintf("could not create scratch dir: %v", err)}
	}
	defer os.RemoveAll(tmpDir)

	if err := extractPgsql(filepath.Join(payloadDir, pgsqlArchiveName()), tmpDir); err != nil {
		return dataCheck{"live-connect", false, fmt.Sprintf("could not extract postgres payload for the live check: %v", err)}
	}
	pgsqlDir := filepath.Join(tmpDir, "pgsql")

	confBytes, err := os.ReadFile(filepath.Join(paths.PgDataDir(), "postgresql.conf"))
	if err != nil {
		return dataCheck{"live-connect", false, fmt.Sprintf("could not read postgresql.conf: %v", err)}
	}
	port, err := lastConfiguredPort(string(confBytes))
	if err != nil {
		return dataCheck{"live-connect", false, err.Error()}
	}

	pgCtlBin := filepath.Join(pgsqlDir, "bin", "pg_ctl"+exeSuffix)
	logPath := filepath.Join(tmpDir, "validate-postgres.log")
	if err := pgctl.Start(pgCtlBin, paths.PgDataDir(), logPath); err != nil {
		return dataCheck{"live-connect", false, fmt.Sprintf("postgres would not start against this data directory (port %d): %v", port, err)}
	}
	defer func() { _ = pgctl.Stop(pgCtlBin, paths.PgDataDir()) }()

	args := []string{
		"-h", "127.0.0.1", "-p", strconv.Itoa(port),
		"-U", "pinger", "-d", "pinger",
		"-v", "ON_ERROR_STOP=1", "-c", "SELECT 1;",
	}
	if out, err := pgctl.RunClientTool(pgsqlDir, "psql", args, "PGPASSWORD="+dbPassword); err != nil {
		return dataCheck{"live-connect", false, fmt.Sprintf("connected to postgres but the query as \"pinger\"/\"pinger\" failed (wrong db_password, or the \"pinger\" application database doesn't exist in this pgdata): %v: %s", err, out)}
	}

	return dataCheck{"live-connect", true, fmt.Sprintf("started postgres on port %d, authenticated as \"pinger\", queried the \"pinger\" database successfully", port)}
}
