package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"time"

	"pinger/installer/internal/pgctl"
	"pinger/installer/internal/verify"
)

// redactPatterns strips secret values out of a rendered config.yaml before
// it goes in a diagnose zip (Part K: "redacted config.yaml"). Matches the
// exact fields config.yaml.tmpl renders secrets into.
var redactPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(jwt_secret:\s*").*(")`),
	regexp.MustCompile(`(dsn:\s*"postgres://[^:]+:).*(@)`),
	regexp.MustCompile(`(grafana_key:\s*").*(")`),
}

func redactConfig(content []byte) []byte {
	s := string(content)
	for _, re := range redactPatterns {
		s = re.ReplaceAllString(s, "${1}REDACTED${2}")
	}
	return []byte(s)
}

func runDiagnose(args []string) error {
	fs := flag.NewFlagSet("diagnose", flag.ExitOnError)
	installDir := fs.String("install-dir", "", "install root (default: OS user-mode default)")
	out := fs.String("out", "", "output zip path (default: <data-dir>/diagnose-<timestamp>.zip)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	paths, m, err := loadInstall(*installDir)
	if err != nil {
		return err
	}

	outPath := *out
	if outPath == "" {
		outPath = filepath.Join(paths.DataRoot, fmt.Sprintf("diagnose-%s.zip", time.Now().UTC().Format("20060102-150405")))
	}

	zf, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer zf.Close()
	zw := zip.NewWriter(zf)
	defer zw.Close()

	add := func(name string, content []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	addFile := func(name, path string) {
		content, err := os.ReadFile(path)
		if err != nil {
			_ = add(name, []byte(fmt.Sprintf("(unavailable: %v)", err)))
			return
		}
		_ = add(name, content)
	}
	addTail := func(name, path string, maxBytes int64) {
		f, err := os.Open(path)
		if err != nil {
			_ = add(name, []byte(fmt.Sprintf("(unavailable: %v)", err)))
			return
		}
		defer f.Close()
		info, _ := f.Stat()
		start := int64(0)
		if info != nil && info.Size() > maxBytes {
			start = info.Size() - maxBytes
		}
		f.Seek(start, io.SeekStart)
		content, _ := io.ReadAll(f)
		_ = add(name, content)
	}

	// install.json -- no secrets in it, safe as-is.
	addFile("install.json", paths.InstallManifestPath())

	// config.yaml, redacted.
	if content, err := os.ReadFile(paths.ConfigPath()); err == nil {
		_ = add("config.yaml.redacted", redactConfig(content))
	} else {
		_ = add("config.yaml.redacted", []byte(fmt.Sprintf("(unavailable: %v)", err)))
	}

	// Log tails (last 256KB each is plenty for troubleshooting a specific
	// failure without ballooning the zip).
	const tailSize = 256 * 1024
	for _, logName := range []string{"pinger.log", "postgres.log", "prometheus.log", "grafana.log", "setup.log"} {
		addTail("logs/"+logName, filepath.Join(paths.LogsDir(), logName), tailSize)
	}

	// status output (reuses the same logic `pinger-setup status` prints).
	statusOut, statusErr := captureStatus(*installDir)
	if statusErr != nil {
		statusOut = []byte(fmt.Sprintf("(status failed: %v)\n%s", statusErr, statusOut))
	}
	_ = add("status.txt", statusOut)

	// /healthz (unauthenticated -- diagnose has no persisted admin
	// credentials to log in with, so this is /healthz only, not the
	// authenticated /api/status/summary; status.txt above already carries
	// the same full-vs-degraded signal via /healthz alone).
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", m.AppPort)
	hz, hzErr := verify.Healthz(baseURL, 5*time.Second)
	if hzErr != nil {
		_ = add("healthz.txt", []byte(fmt.Sprintf("(unreachable: %v)", hzErr)))
	} else {
		_ = add("healthz.txt", []byte(fmt.Sprintf("HTTP status meaning ok=%v database.ok=%v\n", hz.OK, hz.DatabaseOK)))
	}

	// targets_cache.json: presence/age only, never contents (it lists
	// monitored IPs -- Part K is explicit that only the manifest notes this).
	if info, err := os.Stat(paths.TargetsCachePath()); err == nil {
		_ = add("targets_cache.meta.txt", []byte(fmt.Sprintf(
			"present: true\nsize_bytes: %d\nmodified: %s\nage: %s\n(contents intentionally omitted -- lists monitored IPs)\n",
			info.Size(), info.ModTime().Format(time.RFC3339), time.Since(info.ModTime())),
		))
	} else {
		_ = add("targets_cache.meta.txt", []byte("present: false\n"))
	}

	// Disk free + OS version.
	_ = add("environment.txt", []byte(fmt.Sprintf(
		"OS: %s/%s\nData dir: %s\nDisk free: %s\n",
		runtime.GOOS, runtime.GOARCH, paths.DataRoot, diskFreeString(paths.DataRoot),
	)))

	// pg_controldata -- informative even if the server is currently
	// stopped; non-fatal if it fails (e.g. no data directory yet).
	pgBinDir := filepath.Join(paths.CurrentDir(), "pgsql", "bin")
	controlDataBin := filepath.Join(pgctl.ClientBinDir(filepath.Join(paths.CurrentDir(), "pgsql")), "pg_controldata"+exeSuffix)
	if _, statErr := os.Stat(controlDataBin); statErr != nil {
		controlDataBin = filepath.Join(pgBinDir, "pg_controldata"+exeSuffix)
	}
	cdOut, cdErr := exec.Command(controlDataBin, paths.PgDataDir()).CombinedOutput()
	if cdErr != nil {
		cdOut = append(cdOut, []byte(fmt.Sprintf("\n(pg_controldata failed: %v)", cdErr))...)
	}
	_ = add("pg_controldata.txt", cdOut)

	fmt.Println("Wrote " + outPath)
	return nil
}

// captureStatus re-runs the exact same status logic as `pinger-setup status`,
// capturing its stdout instead of printing directly, by shelling out to the
// currently-running binary. Simpler and more honest than duplicating
// runStatus's printing logic into a string-returning twin.
func captureStatus(installDir string) ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"status"}
	if installDir != "" {
		args = append(args, "--install-dir", installDir)
	}
	return exec.Command(self, args...).CombinedOutput()
}
