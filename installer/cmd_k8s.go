package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pinger/installer/internal/archive"
	"pinger/installer/internal/secrets"
)

// k8sConfig holds the flags shared by `k8s deploy` and `k8s repair` — both
// need to find the same add-on payload and target the same running cluster.
type k8sConfig struct {
	addonDir   string
	driver     string
	memory     int
	cpus       int
	k8sVersion string
	namespace  string
	rootless   bool
}

// detectRootlessDocker reports whether $DOCKER_HOST points at a rootless
// dockerd's per-user socket (/run/user/<uid>/docker.sock, set up by
// dockerd-rootless-setuptool.sh) -- lets `k8s deploy` auto-detect a rootless
// install without requiring the caller to remember an extra flag.
func detectRootlessDocker() bool {
	return strings.Contains(os.Getenv("DOCKER_HOST"), "/run/user/")
}

func parseK8sFlags(name string, args []string) (*k8sConfig, *bool, error) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	cfg := &k8sConfig{}
	fs.StringVar(&cfg.addonDir, "addon-dir", "", "path to the extracted k8s add-on directory (required): minikube(.exe), kubectl(.exe), minikube-cache/, images/, manifests/")
	fs.StringVar(&cfg.driver, "driver", "docker", "minikube driver")
	fs.IntVar(&cfg.memory, "memory", 4096, "minikube VM/container memory (MB)")
	fs.IntVar(&cfg.cpus, "cpus", 2, "minikube VM/container CPUs")
	fs.StringVar(&cfg.k8sVersion, "kubernetes-version", "v1.35.1", "must match the preload tarball harvested into the add-on")
	fs.StringVar(&cfg.namespace, "namespace", "pingo", "")
	fs.BoolVar(&cfg.rootless, "rootless", detectRootlessDocker(), "pass --rootless to minikube (auto-detected from $DOCKER_HOST by default; needed for a non-admin rootless Docker install)")
	yes := fs.Bool("yes", false, "confirm (required)")
	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	if cfg.addonDir == "" {
		return nil, nil, fmt.Errorf("--addon-dir is required")
	}
	return cfg, yes, nil
}

func (c *k8sConfig) minikubeBin() string      { return filepath.Join(c.addonDir, "minikube"+exeSuffix) }
func (c *k8sConfig) kubectlBin() string       { return filepath.Join(c.addonDir, "kubectl"+exeSuffix) }
func (c *k8sConfig) manifestsDir() string     { return filepath.Join(c.addonDir, "manifests") }
func (c *k8sConfig) imagesDir() string        { return filepath.Join(c.addonDir, "images") }
func (c *k8sConfig) minikubeCacheDir() string { return filepath.Join(c.addonDir, "minikube-cache") }

func runMinikube(cfg *k8sConfig, args ...string) ([]byte, error) {
	cmd := exec.Command(cfg.minikubeBin(), args...)
	return cmd.CombinedOutput()
}

func runKubectl(cfg *k8sConfig, args ...string) ([]byte, error) {
	cmd := exec.Command(cfg.kubectlBin(), args...)
	return cmd.CombinedOutput()
}

func runK8sDeploy(args []string) error {
	cfg, yes, err := parseK8sFlags("k8s deploy", args)
	if err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm")
	}

	fmt.Println("[1/9] Seeding minikube cache (offline, zero registry access)...")
	if err := seedMinikubeCache(cfg); err != nil {
		return fmt.Errorf("seed minikube cache: %w", err)
	}

	fmt.Println("[2/9] Starting minikube...")
	statusOut, _ := runMinikube(cfg, "status", "--format={{.Host}}")
	running := bytes.Contains(statusOut, []byte("Running"))
	if !running {
		startArgs := []string{"start",
			"--driver=" + cfg.driver,
			fmt.Sprintf("--memory=%d", cfg.memory),
			fmt.Sprintf("--cpus=%d", cfg.cpus),
			"--kubernetes-version=" + cfg.k8sVersion,
		}
		if isRoot() {
			// minikube's docker driver refuses to run as root without this
			// (confirmed by reproduction) -- Part H names "Docker Engine
			// (Linux, root or docker group)" as a valid gating condition, so
			// root is an expected case here, not a misconfiguration.
			startArgs = append(startArgs, "--force")
		}
		if cfg.rootless {
			// Confirmed by reproduction: without this, minikube's docker
			// driver doesn't reliably detect a rootless dockerd even when
			// $DOCKER_HOST already points at its per-user socket.
			startArgs = append(startArgs, "--rootless=true")
		}
		out, err := runMinikube(cfg, startArgs...)
		if err != nil {
			return fmt.Errorf("minikube start: %w: %s", err, out)
		}
	} else {
		fmt.Println("  minikube already running")
	}

	fmt.Println("[3/9] Loading images (minikube image load, no pulls)...")
	imageFiles, err := os.ReadDir(cfg.imagesDir())
	if err != nil {
		return fmt.Errorf("read images dir: %w", err)
	}
	for _, f := range imageFiles {
		if f.IsDir() {
			continue
		}
		imgPath := filepath.Join(cfg.imagesDir(), f.Name())
		fmt.Println("  loading " + f.Name() + "...")
		if out, err := runMinikube(cfg, "image", "load", imgPath); err != nil {
			return fmt.Errorf("minikube image load %s: %w: %s", f.Name(), err, out)
		}
	}

	fmt.Println("[4/9] Applying namespace...")
	if out, err := runKubectl(cfg, "apply", "-f", filepath.Join(cfg.manifestsDir(), "namespace.yaml")); err != nil {
		return fmt.Errorf("apply namespace: %w: %s", err, out)
	}

	fmt.Println("[5/9] Ensuring secrets (only generated if missing -- never overwrites live secrets)...")
	if err := ensureK8sSecrets(cfg); err != nil {
		return err
	}

	fmt.Println("[6/9] Applying configmap and deploying PostgreSQL...")
	if out, err := runKubectl(cfg, "apply", "-f", filepath.Join(cfg.manifestsDir(), "configmap.yaml")); err != nil {
		return fmt.Errorf("apply configmap: %w: %s", err, out)
	}
	if out, err := runKubectl(cfg, "apply", "-f", filepath.Join(cfg.manifestsDir(), "postgres.yaml")); err != nil {
		return fmt.Errorf("apply postgres: %w: %s", err, out)
	}
	if out, err := runKubectl(cfg, "rollout", "status", "statefulset/postgres", "-n", cfg.namespace, "--timeout=240s"); err != nil {
		return fmt.Errorf("postgres rollout: %w: %s", err, out)
	}

	fmt.Println("[7/9] Deploying backend, Prometheus, Grafana, volstat...")
	for _, m := range []string{"backend.yaml", "prometheus.yaml", "grafana.yaml", "volstat.yaml"} {
		if out, err := runKubectl(cfg, "apply", "-f", filepath.Join(cfg.manifestsDir(), m)); err != nil {
			return fmt.Errorf("apply %s: %w: %s", m, err, out)
		}
	}
	// Force a restart even on a from-scratch apply: harmless here, and keeps
	// this path identical to the repair/re-run path (idempotent either way).
	if out, err := runKubectl(cfg, "rollout", "restart", "deployment/pinger-backend", "-n", cfg.namespace); err != nil {
		return fmt.Errorf("restart backend: %w: %s", err, out)
	}
	if out, err := runKubectl(cfg, "rollout", "restart", "deployment/volstat", "-n", cfg.namespace); err != nil {
		return fmt.Errorf("restart volstat: %w: %s", err, out)
	}
	for _, d := range []string{"pinger-backend", "prometheus", "grafana", "volstat"} {
		if out, err := runKubectl(cfg, "rollout", "status", "deployment/"+d, "-n", cfg.namespace, "--timeout=240s"); err != nil {
			return fmt.Errorf("%s rollout: %w: %s", d, err, out)
		}
	}

	fmt.Println("[8/9] Bootstrapping first admin...")
	adminPassword, err := secrets.Token(12)
	if err != nil {
		return err
	}
	if err := k8sCreateAdmin(cfg, "admin", adminPassword); err != nil {
		return fmt.Errorf("create-admin: %w", err)
	}

	fmt.Println("[9/9] Verifying via NodePort 30080...")
	ip, err := minikubeIP(cfg)
	if err != nil {
		return err
	}
	baseURL := "http://" + ip + ":30080"
	// Degraded-mode note (Part H): the backend pod no longer crash-loops
	// while postgres is down -- it runs degraded and self-recovers -- so the
	// rollout waits above already succeeded even if the DB were unreachable.
	// The real success signal is /healthz reporting full mode, not pod
	// Running state, which is why this check happens after all the rollouts
	// rather than being folded into them.
	if !waitForHealthzOK(baseURL, 60*time.Second) {
		return fmt.Errorf("deployment applied but %s/healthz never reached full mode -- check `kubectl logs -n %s deployment/pinger-backend`", baseURL, cfg.namespace)
	}

	fmt.Println()
	fmt.Println("Deployment complete.")
	fmt.Println("Backend:    " + baseURL)
	fmt.Println("Health:     " + baseURL + "/healthz")
	fmt.Println("Grafana:    " + baseURL + "/grafana (via backend proxy)")
	fmt.Println("Admin username: admin")
	fmt.Println("Admin password (generated, save it now): " + adminPassword)
	return nil
}

func runK8sRepair(args []string) error {
	cfg, yes, err := parseK8sFlags("k8s repair", args)
	if err != nil {
		return err
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm")
	}

	fmt.Println("[1/4] Re-applying manifests...")
	for _, m := range []string{"namespace.yaml", "configmap.yaml", "postgres.yaml", "backend.yaml", "prometheus.yaml", "grafana.yaml", "volstat.yaml"} {
		if out, err := runKubectl(cfg, "apply", "-f", filepath.Join(cfg.manifestsDir(), m)); err != nil {
			return fmt.Errorf("apply %s: %w: %s", m, err, out)
		}
	}

	fmt.Println("[2/4] Restarting backend and volstat...")
	if out, err := runKubectl(cfg, "rollout", "restart", "deployment/pinger-backend", "-n", cfg.namespace); err != nil {
		return fmt.Errorf("restart backend: %w: %s", err, out)
	}
	if out, err := runKubectl(cfg, "rollout", "restart", "deployment/volstat", "-n", cfg.namespace); err != nil {
		return fmt.Errorf("restart volstat: %w: %s", err, out)
	}

	fmt.Println("[3/4] Waiting for rollouts...")
	if out, err := runKubectl(cfg, "rollout", "status", "statefulset/postgres", "-n", cfg.namespace, "--timeout=240s"); err != nil {
		return fmt.Errorf("postgres rollout: %w: %s", err, out)
	}
	for _, d := range []string{"pinger-backend", "prometheus", "grafana", "volstat"} {
		if out, err := runKubectl(cfg, "rollout", "status", "deployment/"+d, "-n", cfg.namespace, "--timeout=240s"); err != nil {
			return fmt.Errorf("%s rollout: %w: %s", d, err, out)
		}
	}

	fmt.Println("[4/4] Verifying via NodePort 30080...")
	ip, err := minikubeIP(cfg)
	if err != nil {
		return err
	}
	baseURL := "http://" + ip + ":30080"
	if !waitForHealthzOK(baseURL, 60*time.Second) {
		return fmt.Errorf("repair applied but %s/healthz never reached full mode", baseURL)
	}

	fmt.Println("Repair complete: " + baseURL + " is healthy.")
	return nil
}

// runK8sUninstall tears down what `k8s deploy` created. Mirrors the native
// uninstaller's data semantics (cmd_uninstall.go): by default it removes
// only compute (Deployments/StatefulSet/Services/ConfigMaps/CronJob/Secret),
// leaving the namespace and its PVCs (postgres-data, postgres-backups,
// prometheus-data, grafana-data) in place so a later `k8s deploy` can pick
// the data back up; --purge-data deletes the whole namespace instead, which
// cascades to the PVCs (and, since minikube's default StorageClass has
// reclaimPolicy=Delete, their backing PVs too). The minikube profile/VM
// itself is left running unless --delete-cluster is passed -- deploy never
// creates a dedicated profile (Part H), so wiping the default "minikube"
// profile could take out an unrelated workload the caller has on it.
func runK8sUninstall(args []string) error {
	fs := flag.NewFlagSet("k8s uninstall", flag.ExitOnError)
	addonDir := fs.String("addon-dir", "", "path to the extracted k8s add-on directory (required): minikube(.exe), kubectl(.exe)")
	namespace := fs.String("namespace", "pingo", "")
	purgeData := fs.Bool("purge-data", false, "also delete the namespace and its PVCs (postgres-data, postgres-backups, prometheus-data, grafana-data) -- irreversible")
	deleteCluster := fs.Bool("delete-cluster", false, "also delete the minikube profile/VM itself -- only safe if this minikube install isn't shared with other workloads")
	yes := fs.Bool("yes", false, "confirm (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *addonDir == "" {
		return fmt.Errorf("--addon-dir is required")
	}
	if !*yes {
		return fmt.Errorf("pass --yes to confirm")
	}
	cfg := &k8sConfig{addonDir: *addonDir, namespace: *namespace}

	if *purgeData {
		fmt.Println("Deleting namespace " + cfg.namespace + " (--purge-data: cascades to everything in it, including the postgres-data/postgres-backups/prometheus-data/grafana-data PVCs)...")
		if out, err := runKubectl(cfg, "delete", "namespace", cfg.namespace, "--ignore-not-found", "--timeout=180s"); err != nil {
			return fmt.Errorf("delete namespace: %w: %s", err, out)
		}
	} else {
		fmt.Println("Removing workloads (namespace and PVCs preserved -- pass --purge-data to remove them too)...")
		delArgs := []string{"delete", "--ignore-not-found", "-n", cfg.namespace,
			"deployment/pinger-backend", "deployment/prometheus", "deployment/grafana", "deployment/volstat",
			"statefulset/postgres",
			"service/pinger-backend", "service/prometheus", "service/grafana", "service/volstat", "service/postgres",
			"cronjob/postgres-nightly-backup",
			"configmap/pinger-config", "configmap/prometheus-config", "configmap/grafana-provisioning",
			"secret/pinger-secrets",
		}
		if out, err := runKubectl(cfg, delArgs...); err != nil {
			return fmt.Errorf("delete workloads: %w: %s", err, out)
		}
	}

	if *deleteCluster {
		fmt.Println("Deleting minikube profile (--delete-cluster)...")
		cmd := exec.Command(cfg.minikubeBin(), "delete")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("minikube delete: %w: %s", err, out)
		}
	} else {
		fmt.Println("minikube cluster left running (pass --delete-cluster to also remove the VM/container).")
	}

	fmt.Println("k8s uninstall complete.")
	return nil
}

// seedMinikubeCache copies the add-on's pre-harvested kicbase image and k8s
// preload tarball into minikube's own cache directory layout, so `minikube
// start` finds them locally instead of trying (and failing, air-gapped) to
// download them.
func seedMinikubeCache(cfg *k8sConfig) error {
	minikubeHome := os.Getenv("MINIKUBE_HOME")
	if minikubeHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		minikubeHome = home
	}
	destCacheDir := filepath.Join(minikubeHome, ".minikube", "cache")
	return archive.CopyDir(cfg.minikubeCacheDir(), destCacheDir)
}

// ensureK8sSecrets generates pinger-secrets from real random values only if
// it doesn't already exist -- re-running deploy must never rotate live
// secrets (breaks existing sessions / Grafana<->backend auth), matching the
// fix already applied to scripts/minikube-deploy.ps1. Uses `kubectl create
// secret generic --dry-run=client -o yaml | kubectl apply -f -` rather than
// hand-templating base64 into secrets.yaml, side-stepping an entire class of
// YAML/whitespace bugs -- and, unlike the .ps1 script, actually randomizes
// GRAFANA_ADMIN_PASSWORD too (the .ps1 left it as the literal "admin"
// placeholder; Part J's "no CHANGE_ME/pinger defaults ever land on disk"
// applies here just as much as it does to the native-mode installer).
func ensureK8sSecrets(cfg *k8sConfig) error {
	if _, checkErr := runKubectl(cfg, "get", "secret", "pinger-secrets", "-n", cfg.namespace); checkErr == nil {
		fmt.Println("  pinger-secrets already exists -- leaving it in place")
		return nil
	}

	dbPassword, err := secrets.Token(24)
	if err != nil {
		return err
	}
	jwtSecret, err := secrets.JWT()
	if err != nil {
		return err
	}
	grafanaAdminPassword, err := secrets.Token(16)
	if err != nil {
		return err
	}
	grafanaServiceKey, err := secrets.Token(32)
	if err != nil {
		return err
	}

	createCmd := exec.Command(cfg.kubectlBin(), "create", "secret", "generic", "pinger-secrets",
		"-n", cfg.namespace,
		"--from-literal=POSTGRES_PASSWORD="+dbPassword,
		"--from-literal=PINGER_JWT_SECRET="+jwtSecret,
		"--from-literal=GRAFANA_ADMIN_PASSWORD="+grafanaAdminPassword,
		"--from-literal=GRAFANA_SERVICE_KEY="+grafanaServiceKey,
		"--dry-run=client", "-o", "yaml",
	)
	yamlOut, err := createCmd.Output()
	if err != nil {
		return fmt.Errorf("render secret yaml: %w", err)
	}

	applyCmd := exec.Command(cfg.kubectlBin(), "apply", "-f", "-")
	applyCmd.Stdin = bytes.NewReader(yamlOut)
	if out, err := applyCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("apply secret: %w: %s", err, out)
	}
	fmt.Println("  generated and applied pinger-secrets")
	return nil
}

// k8sCreateAdmin bootstraps the first admin by piping the password over
// stdin to `pinger create-admin` inside the running backend pod -- avoids
// ever writing the password to a file or the process list inside the pod.
func k8sCreateAdmin(cfg *k8sConfig, username, password string) error {
	cmd := exec.Command(cfg.kubectlBin(), "exec", "-i", "-n", cfg.namespace,
		"deployment/pinger-backend", "-c", "pinger", "--",
		"/app/pinger", "create-admin", "--username", username)
	cmd.Stdin = bytes.NewReader([]byte(password + "\n"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

func minikubeIP(cfg *k8sConfig) (string, error) {
	out, err := runMinikube(cfg, "ip")
	if err != nil {
		return "", fmt.Errorf("minikube ip: %w: %s", err, out)
	}
	ip := string(bytes.TrimSpace(out))
	if ip == "" {
		return "", fmt.Errorf("minikube ip returned empty output")
	}
	return ip, nil
}
