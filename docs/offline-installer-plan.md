# Pingo Offline Installer — Implementation Plan

## Context

Pingo (NetWatch pinger) today deploys three ways — dev docker-compose + local processes (`/deploy-dev` skill), NSSM Windows services (`scripts/install_services.ps1`, admin-only, incomplete: `tools/nssm.exe` absent), and Minikube (`scripts/minikube-deploy.ps1`). None is a self-contained offline installer: the existing air-gap bundle (`scripts/build.ps1`) ships only the app, assuming Postgres/Prometheus/Grafana are pre-installed, and there is no Linux path, no first-admin bootstrap, and no upgrade/uninstall story.

Goal: one offline installer package per OS (Windows desktop/server, Linux x86_64 glibc) that installs and runs the full stack on a machine with **nothing** preinstalled and **no internet**, preferring **no admin/root**, with install/launch/repair/upgrade/uninstall lifecycle, data-directory choice + validation, reboot survival, and offline diagnostics.

**Key architectural insight from exploration:** the app itself needs only the Go binary (no cgo, deps vendored, migrations embedded via go:embed, `time/tzdata` embedded) + PostgreSQL. Prometheus/Grafana are optional and degrade gracefully (Grafana embeds hide on backend 501; Prom summary tiles go null). Docker/Minikube are *current deployment vehicles*, not app requirements — so the primary install mode is container-free.

**Update 2026-07-31 — degraded-mode no-DB support landed (separate work, after Phase 0).** The backend now boots and keeps running without Postgres: `db.Open` never fatals, core ping/scheduler/state-machine run off a fallback target list (in-memory cache → on-disk JSON cache at `db.targets_cache_path` → config `fallback_targets`), DB-backed routes 503 via `requireDB`, and a continuous `Store.MonitorHealth` loop auto-promotes back to full mode (running migrations on first connect) with no restart. Two consequences for this plan, folded into Parts D–G/K below:
1. **"Backend process up" proves nothing about the install being correct.** A misrendered DSN, a Postgres that failed initdb, or a dead `pg_ctl` all still yield a running backend answering `/api/status/summary`. Every installer readiness gate and verify step must assert **full mode** — `/healthz` returning 200 (it 503s with `database.ok=false` in degraded mode) and `/api/status/summary` reporting `degraded: false` — never process/port liveness.
2. **Hard service coupling backend→Postgres is now wrong**, not just unnecessary: a failed Postgres unit should leave monitoring running in degraded mode (it self-recovers), not take the backend down with it.

Two already-written Phase-0 artifacts predated this and were updated 2026-07-31: `deploy/templates/systemd/pingo-backend.service.tmpl` now uses `Wants=pingo-postgres.service` (was `Requires=`), and `deploy/templates/config.yaml.tmpl` sets `db.targets_cache_path: {{ .DataDir }}/targets_cache.json` plus a commented `fallback_targets` example (see Part D; render verified against `config.MustLoad`).

## Locked decisions (confirmed with user)

- **Runtime modes:** (1) Native-process mode — primary, must work without admin/root; (2) Minikube/K8s mode — optional admin-only add-on reusing `k8s/` manifests. (No plain-Docker-Compose mode.)
- **Observability:** Prometheus + Grafana bundled; installer offers "Full stack" vs "Minimal (app + PostgreSQL)".
- **Installer UX:** one Go console-wizard program (`pinger-setup.exe` / `pinger-setup`), interactive TUI + non-interactive flags, identical flow on all OSes.
- **Linux target:** x86_64 glibc distros (RHEL/Rocky/Ubuntu/Debian class), amd64 only.

---

## Part A — Prerequisite app code changes (Phase 0)

Small, additive, and independently valuable:

| # | Change | Files |
|---|--------|-------|
| **C1** | `pinger create-admin` subcommand: `pinger create-admin --username U --password-file F` → INSERT user with `auth.HashPassword` (exists at `backend/internal/auth/auth.go:31`), `role='admin'`, `approved_at=now()`; idempotent. Today there is **no** first-admin path (register always creates unapproved `user`; the `cmd/seed` referenced in DEPLOYMENT.md doesn't exist). | `backend/cmd/pinger/main.go` (+ new `admin.go` beside it) |
| **C2** | Frontend dir resolution: replace CWD-relative `frontend/dist` (`backend/cmd/pinger/main.go:252-257`) with `PINGER_FRONTEND_DIR` env → executable-relative `frontend/dist` → CWD fallback. Also serve dist-root static files (`favicon.png`, `logo.png`, `pingo-wordmark.png`) currently uncovered by the `/assets` mount (today `/favicon.png` returns the SPA HTML). | `backend/cmd/pinger/main.go` |
| **C3** | Linux unprivileged ICMP: `NewICMPProbe` currently falls back to **TCP** probing when CAP_NET_RAW is missing (`backend/internal/ping/icmpprobe_linux.go:62-72`). Add a middle tier: DGRAM ICMP via `icmp.ListenPacket("udp4", ...)` — real ping without root wherever `net.ipv4.ping_group_range` covers the user (Ubuntu default: yes; RHEL: needs one-time root sysctl, which the installer preflight reports with the exact command). Match replies on Seq only (kernel rewrites IDs). Keep TCP as final fallback. | `backend/internal/ping/icmpprobe_linux.go` |
| **C4** | Gate the DeviceDetails header "open in Grafana" link on runtime availability, not just the build-time `grafanaBaseUrl` (`v-if` at `frontend/src/views/DeviceDetails.vue:20`; reuse the `embedNotConfigured` state already set by the 501 handler at line 1564). This lets **one** dist build (built with `VITE_GRAFANA_BASE_URL=/grafana`) serve both Full and Minimal profiles with no dead links — embeds already hide on 501 in both `NetworkHealth.vue:240-256` and `DeviceDetails.vue`. | `frontend/src/views/DeviceDetails.vue` |

No change needed for: config path (`CONFIG_PATH` env already honored, `main.go:49`), report artifacts (`report.storage_path` already configurable), DB pool sizing (resource governor handles it).

## Part B — Architecture

### `pinger-setup`: one binary = installer + launcher + lifecycle tool

New Go module `installer/` in the repo (its own `go.mod`, vendored like the backend), cross-compiled windows-amd64 + linux-amd64. TUI via `charmbracelet/bubbletea` + `huh` (pure Go, works in conhost/Windows Terminal/Linux TTY). Subcommands:

```
pinger-setup                     # wizard; auto-offers install/launch/repair/upgrade/uninstall based on detection
pinger-setup install --mode native|k8s --profile full|minimal --dir X --data-dir Y [--port ...] --yes
pinger-setup start|stop|restart|status
pinger-setup launch              # start all + open browser at the app URL
pinger-setup upgrade / rollback --to-backup <file>
pinger-setup uninstall [--purge-data]
pinger-setup validate-data --data-dir <path>
pinger-setup diagnose            # offline diagnostics zip
pinger-setup k8s deploy|repair   # add-on mode
```

Every wizard prompt has a flag equivalent → unattended server installs (`--yes --defaults`).

The installer binary sits at the **root of a plain archive** next to `payload/` — deliberately *not* a self-extracting exe:
- **Windows format:** `pingo-offline-<ver>-windows-amd64.zip` (extract anywhere, run `pinger-setup.exe`). *Rejected:* MSI/WiX (admin-biased, Windows-only authoring), SFX exe (AV false-positives on ~400 MB packed exes are a real air-gap support burden; no way to "verify then run").
- **Linux format:** `pingo-offline-<ver>-linux-amd64.tar.gz` (`tar xzf`, `./pinger-setup`). *Rejected:* rpm/deb (root-required, per-distro matrix), makeself (adds little over tar + binary).
- Consistent UX comes from the shared wizard, not the archive format. `SHA256SUMS` shipped in-archive for transfer-integrity verification on the air-gapped side.

### Bundle layout (per OS)

```
pingo-offline-<ver>-<os>/
  pinger-setup(.exe)
  SHA256SUMS   README-OFFLINE.md   LICENSES/
  payload/
    app/bin/pinger(.exe)
    app/frontend-dist/                 # built once, VITE_GRAFANA_BASE_URL=/grafana
    pgsql-<os>-amd64.zip|txz           # portable PostgreSQL 16 (kept compressed)
    prometheus-<os>-amd64.zip|tar.gz   # v2.55.1 (matches compose/k8s pins)
    grafana-<os>-amd64.zip|tar.gz      # 11.4.0
    winsw.exe                          # Windows only (admin service mode)
    templates/                         # canonical config templates (see Part D)
```

k8s add-on ships separately as `pingo-k8s-addon-<ver>-<os>.tar` (~2.5–3 GB) so the base bundle stays ~350–400 MB.

### Installed layout (native mode)

```
<install-root>/                # no-admin default: %LOCALAPPDATA%\Pingo | ~/pingo
                               # admin default:    C:\Program Files\Pingo | /opt/pingo
  pinger-setup(.exe)
  install.json                 # manifest: version, mode, profile, data-dir path, ports, autostart method, payload checksums
  versions/<ver>/              # bin/pinger, frontend/dist, pgsql/, prometheus/, grafana/, winsw or unit templates
  current -> versions/<ver>    # symlink (Linux) / junction (Windows — junctions need no admin)

<data-root>/                   # chosen in wizard; NEVER inside versions/ → survives upgrades by construction
  config.yaml                  # rendered; CONFIG_PATH points here
  secrets/                     # jwt.secret, db_password, grafana_admin_password, grafana_service_key (0600/owner-only ACL)
  pgdata/                      # initdb'd cluster
  prometheus/  grafana/        # TSDB, grafana.db
  report-artifacts/            # report.storage_path → here
  targets_cache.json           # db.targets_cache_path → here (degraded-boot target list, backend-managed)
  backups/                     # pre-upgrade pg_dumps (+ optional nightly)
  logs/                        # pinger.log, postgres.log, prometheus.log, grafana.log, setup.log (rotated)
  run/                         # pidfiles
```

Backend launched with `CONFIG_PATH=<data>/config.yaml` and `PINGER_FRONTEND_DIR=<current>/frontend/dist` (C2).

## Part C — Third-party components

| Component | Recommended | Privileges | Alternatives / notes |
|---|---|---|---|
| PostgreSQL 16, Windows | EDB **"binaries only" zip** — user-mode `initdb`/`pg_ctl`, no registry/admin | none | Full EDB installer rejected (admin, registry) |
| PostgreSQL 16, Linux | **zonky.io embedded-postgres binaries** (`embedded-postgres-binaries-linux-amd64`, extract the `.txz` at package-build time) — glibc, relocatable, includes initdb/pg_ctl/pg_dump/psql | none | Fallback if a contrib module/locale is missing on RHEL: build minimal relocatable Postgres in CI once (risk spike in Phase 1) |
| Prometheus v2.55.1 | official standalone zip/tarball | none | — |
| Grafana 11.4.0 | official standalone zip/tarball | none | — |
| Windows service wrapper (admin mode only) | **WinSW** (single exe, maintained, XML config) | admin | NSSM rejected (not vendored today, stagnant); raw sc.exe rejected (no stdout capture/rotation) |
| Windows user autostart | `schtasks /create /sc onlogon` for current user | **none** | HKCU Run key fallback if schtasks GPO-blocked |
| Linux admin services | systemd system units (`pingo-postgres` → `pingo-prometheus` → `pingo-grafana` → `pingo-backend`, `After=` ordering + `Wants=` — **not** `Requires=`: the backend runs degraded and self-recovers if Postgres is down, so a failed `pingo-postgres` must not stop/prevent `pingo-backend`; `Restart=on-failure`) | root | — |
| Linux user autostart | systemd `--user` units; `loginctl enable-linger <user>` (needs root **once** — installer prints the one-liner if not root) | none after linger | cron `@reboot pinger-setup start` fallback |
| Minikube/kubectl (add-on) | pinned binaries + kicbase tar + preload tarball + `docker save` image tars | admin/root always | See Part H |

Docker itself is **not** bundled (installing Docker Desktop/Engine offline is its own admin-only project); k8s mode is prereq-gated on an existing Docker/Hyper-V capability.

## Part D — Canonical config templates (kills the 3-way drift)

Today prometheus/grafana config exists in ≥3 divergent copies (`deploy/docker-compose.dev.yml` + `deploy/prometheus.yml` + provisioning files; `scripts/build.ps1` here-strings — which *omit* the `remote_read` block and the backend-bridge datasource; `k8s/configmap.yaml` via `generate-k8s-configmap.ps1`). Create **`deploy/templates/`** (Go `text/template`) as the single source, consumed by the installer at install time and by the build pipeline's drift checks:

- `config.yaml.tmpl` — from `config.example.yaml`, slots for ports, DSN, jwt, `prometheus.url`, `grafana_url` (empty in Minimal profile → backend 501 → embeds hide), `report.storage_path`, `resource.data_path`, Postgres memory value. Also set `db.targets_cache_path: <data>/targets_cache.json` (the data dir always exists and is writable in native mode, so degraded boots get the last real target list instead of nothing); leave `fallback_targets` as a commented example — with the disk cache in place it only matters before the first successful DB fetch ever, and README-OFFLINE documents it.
- `prometheus.yml.tmpl` — scrape `127.0.0.1:{{.AppPort}}/metrics`, **including the `remote_read` bridge** (`/api/internal/remote-read`); rules copied verbatim from `deploy/prometheus-rules/`.
- `grafana.ini.tmpl` + `datasource.yml.tmpl` — `serve_from_sub_path=true`, `root_url=http://127.0.0.1:{{.AppPort}}/grafana/`, datasources pointing at the backend bridge (`http://127.0.0.1:{{.AppPort}}/api/grafana/prometheus` with `X-Grafana-Service-Key`) + `Prometheus-Direct`; dashboards provisioned from `deploy/grafana-provisioning/dashboards/*.json` (fixes build.ps1's missing dashboards).
- Service templates: `pingo-*.service.tmpl`, `pingo-*.user.service.tmpl`, `winsw-*.xml.tmpl`, schtasks XML.

Native-mode Postgres memory: replace the Docker-only `postgres-mem-limit.ps1` concept with the same host-RAM formula computed in Go, written into `postgresql.conf` (`shared_buffers` = 25% of limit, `effective_cache_size` = 50%, `max_connections=50`, `temp_file_limit=2GB` — matching today's compose flags).

## Part E — Installation workflow (wizard states, same on all OSes)

1. **Detect existing install** — scan default roots + `install.json`; found → menu {Launch, Repair, Upgrade, Uninstall, New install elsewhere}; else → Install.
2. **Privilege detection** — Windows elevation token / `os.Geteuid()`. Non-admin → native mode only (k8s shown greyed with reason); admin → native (user or system services) + k8s if prereqs present.
3. **Profile** — Full stack vs Minimal.
4. **Install dir + Data dir** — data dir prompt with two paths:
   - **New:** create tree; `initdb -U pinger --auth=scram-sha-256 --pwfile=<generated>`; write `postgresql.conf` (loopback listen, chosen port, memory params per Part D).
   - **Existing:** run validation gauntlet before accepting (each check reported pass/fail; hard fail returns to prompt):
     a. `pgdata/PG_VERSION` == 16; b. no live postmaster (`postmaster.pid`/`pg_ctl status`); c. start it, verify role+db `pinger` and `schema_migrations` presence (empty DB → will migrate on first app boot); d. `config.yaml`/`secrets/` present — offer "regenerate config, keep data"; e. writability + free-space threshold.
5. **Preflight** — port conflicts (8080/5432/9090/3001; offer alternates, propagated through all templates), disk space, Linux `ping_group_range` + traceroute presence (warnings + exact remediation commands), Windows schtasks availability.
6. **Extract & render** — unpack payload → `versions/<ver>/`; render templates; generate secrets (48-byte jwt, DB password, Grafana admin password + service key) with 0600/owner-only ACLs. **No `CHANGE_ME_IN_PRODUCTION` or `pinger/pinger` defaults ever land on disk.**
7. **Initialize** — start Postgres → `pinger create-admin` (C1; wizard prompts admin username/password) → start Prometheus → Grafana → backend, each with readiness waits → **verify** (Go port of `scripts/smoke_test.ps1`: `/healthz`, authenticated API roundtrip, Prometheus `/-/ready`, Grafana health via the backend `/grafana` proxy). **Degraded-mode trap:** the backend starts and serves `/api/status/summary` even with a broken DSN or dead Postgres, so the backend readiness gate and verify must require `/healthz` **200** (it 503s with `database.ok=false` in degraded mode) and `/api/status/summary` → `degraded: false`. On verify failure, report which side is broken: backend up + degraded ⇒ Postgres/DSN problem, not an app problem.
8. **Autostart** — per privilege level (Part C rows); method recorded in `install.json` for uninstall.
9. **Launcher + summary** — Start Menu `.lnk` / XDG `.desktop` entry invoking `pinger-setup launch`; print URL, admin username, data dir, log paths, and "run `pinger-setup diagnose` if anything fails".

**Failure handling during install:** every step appends to `<data>/logs/setup.log`; on error, stop any started processes; for a *fresh* install offer to remove the created `versions/<ver>/` and the data dir **only if the installer created it**. A pre-existing data dir is never deleted on failure.

## Part F — Runtime supervision, reboot survival, launcher

- `pinger-setup start`: starts children detached, ordered with readiness gates (pg_isready loop → HTTP readiness), stdout/stderr → rotating logs in `<data>/logs/`, pidfiles in `run/`. Idempotent — skips already-running components (this doubles as "repair after partial crash").
- `stop`: reverse order, `pg_ctl stop -m fast`. `status`: pid + HTTP probes per service; for the backend it must distinguish **full** vs **degraded** (from `/api/status/summary`'s `degraded` field / `/healthz`'s `database.ok`) — "backend: running (DEGRADED — database unreachable)" is the single most useful line status can print, because a running-but-degraded backend is exactly how a Postgres failure now presents.
- The backend's own readiness gate in `start` waits for the HTTP port only, **not** for full mode — Postgres is started first anyway, but if it's genuinely broken, `start` should surface "backend up, degraded, Postgres failed: <pg log tail>" rather than hang waiting for a 200 that will never come.
- **Reboot survival:** user mode = logon task (Windows) / systemd `--user` + linger (Linux) running `pinger-setup start --silent`; admin mode = WinSW services / systemd system units with restart policies. In all cases no installer rerun, no setup repetition — everything needed at boot lives in `install.json` + `<data>/config.yaml`.
- Crash restart: systemd (`Restart=on-failure`) and WinSW give it natively; pure user-mode Windows relies on idempotent `start` at logon + documented `pinger-setup start` as the recovery action. Degraded-mode support shifts the supervision priority to **Postgres**: a Postgres crash no longer takes the backend down (it degrades and auto-recovers within ~10s of Postgres returning, via `Store.MonitorHealth`), so the failure mode to guard against is a *silently degraded* backend, not a dead one — which is why `status` reports mode (above) and the Windows WinSW/schtasks story supervises `pg_ctl` with the same care as the backend.

## Part G — Upgrade / rollback

- `upgrade`: detect old install → stop stack → **`pg_dump --format=custom` to `<data>/backups/pre-<newver>-<ts>.dump`** (explicit checkpoint before the irreversible step) → unpack `versions/<newver>/` alongside old → repoint `current` → start (backend runs its forward-only embedded migrations under advisory lock 772904381 — note: migrations now run on *first successful DB connect*, not unconditionally at boot, so if Postgres fails to start under the new version the backend comes up degraded with migrations **not yet applied**) → verify with the same full-mode assertion as install (Part E step 7): `/healthz` 200 + `degraded: false`. A degraded-but-running new backend is a verify **failure** — and a pre-migration one, so plain binary rollback still applies.
- Verify fails → stop, repoint `current` back, restart old version… **unless migrations already ran** (forward-only): then the automated path is `pinger-setup rollback --to-backup <file>` = re-initdb + `pg_restore` + old version. The installer prints exactly which situation applies.
- Old `versions/<oldver>/` retained until the user runs `pinger-setup prune` (or uninstall) — instant binary-level rollback for non-migration failures.
- Data dir is physically outside `versions/`, so relaunch/reboot/upgrade preserve data by construction (requirement 9).

## Part H — Minikube/K8s mode (admin-only add-on)

- **Gating:** offered only when the installer detects a viable driver — Docker Engine (Linux, root or docker group) or Docker Desktop / Hyper-V capability (Windows admin). Otherwise it explains exactly what an admin must enable. Docker itself is documented-prerequisite, not bundled.
- **Add-on archive:** minikube + kubectl (pinned), kicbase image tar, k8s preload tarball (harvested on the connected build machine via `minikube start --download-only` + `~/.minikube/cache`), `docker save` tars for `postgres:16`, `prom/prometheus:v2.55.1`, `grafana/grafana:11.4.0`, and the app image `pingo/pinger:latest` built by the pipeline from the existing root `Dockerfile`.
- **Deploy flow** (`pinger-setup k8s deploy`, a Go port of `scripts/minikube-deploy.ps1` incl. its exit-code rigor): seed `~/.minikube/cache` from the add-on → `minikube start` with offline flags → `minikube image load` each tar → create `pinger-secrets` from generated values (never the placeholder `secrets.yaml` values) → `kubectl apply` in the script's proven order (namespace → configmap → postgres → rollout wait → backend/prometheus/grafana/volstat → rollout restart backend+volstat → rollout status) → NodePort 30080 healthz. First-admin via `kubectl exec` of `pinger create-admin` in the backend pod.
- **Recovery:** `pinger-setup k8s repair` = re-apply + rollout restart + status. Degraded-mode note: the backend pod no longer crash-loops while the postgres StatefulSet is down — it runs degraded and self-recovers — so the deploy flow's rollout waits and the NodePort health check must use `/healthz` (503 while degraded), not pod Running state, as the success signal. Documented caveats: PV durability is tied to the minikube profile (the nightly pg_dump CronJob's 10Gi backups PVC is the recovery source — surface `kubectl cp` restore steps in README-OFFLINE); NetworkPolicies don't enforce on minikube's default CNI; `imagePullPolicy: Never` + `minikube image load` keeps everything registry-free.

## Part I — Build pipeline (connected machine)

New `scripts/build-bundle.ps1` (keep `build.ps1` until parity, then retire):

1. Backend matrix: `CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags "-s -w -X main.version=<ver>"` for windows/amd64 + linux/amd64.
2. Installer matrix: same for `installer/`.
3. Frontend: `npm ci && npm run build` **once**, with `VITE_GRAFANA_BASE_URL=/grafana` (single dist serves both profiles per C4). Node/npm needed only on the build machine, never on targets.
4. Third-party fetch into `third_party/cache/`, driven by a checked-in `third_party/manifest.json` pinning versions + SHA256 for every artifact (EDB zip, zonky txz, prom/grafana archives, WinSW, minikube/kubectl, image tars). Hashes verified every build; the cache makes rebuilds themselves offline-capable.
5. Assemble per-OS trees (Part B layout), templates shipped raw (rendered only at install time), write `SHA256SUMS` over payload + final archives.
6. Gate: run `pinger-setup install --yes --defaults` into a temp dir, verify, uninstall — smoke test of the actual artifact, CI-able.

**Size estimates (compressed):** app+dist ~25 MB, Postgres ~55 MB (Win EDB) / ~35 MB (zonky), Prometheus ~95 MB, Grafana ~170 MB, installer ~15 MB → **base bundle ≈ 350–400 MB per OS**; k8s add-on ≈ 2.5–3 GB.

## Part J — Security

- Per-install generated secrets (jwt, DB password with scram-sha-256, Grafana admin + service key); 0600 / owner-only NTFS ACLs; secrets dir excluded from `diagnose` output (config redacted).
- Loopback-only binding by default everywhere (also avoids Windows Firewall prompts — matching `config.example.yaml`'s existing stance). Wizard offers LAN exposure for the backend only (`server.addr=:8080`) with an explicit firewall-rule warning (rule creation needs admin; printed as instructions in user-mode). Postgres/Prometheus/Grafana never leave loopback — Grafana is reachable only through the backend's authenticated `/grafana` reverse proxy (existing design).
- Air-gap transfer integrity: `SHA256SUMS` + documented verification commands; code-signing hook point in the build script for orgs that require signed exes (unsigned-AV risk documented).

## Part K — Diagnostics & troubleshooting (offline)

`pinger-setup diagnose` → single zip in `<data>/`: `install.json`, redacted `config.yaml`, tails of all service logs + `setup.log`, `status` output (incl. full/degraded mode), `/api/status/summary` + `/healthz` JSON responses, `targets_cache.json` presence/age (not contents — it lists monitored IPs; note it in the manifest only), port/listen scan, disk free, OS version, `pg_controldata` output. Designed for sneakernet to support. README-OFFLINE gets a troubleshooting matrix (port conflict, Postgres won't start, blank UI = frontend dir, Grafana 501 in minimal = by design, **UI loads but everything says "unavailable"/503 = degraded mode ⇒ check Postgres, backend is fine and will self-recover**, RHEL ping_group_range).

## Part L — Phased roadmap & acceptance criteria

- **Phase 0 — app changes C1–C4 + `deploy/templates/` extraction.** Accept: `pinger create-admin` bootstraps a loginable admin on a fresh DB; backend serves dist + root statics exe-relative; Ubuntu non-root binary does real ICMP (DGRAM); one dist shows no dead Grafana links in minimal mode.
- **Phase 1 — build pipeline.** Accept: `build-bundle.ps1` produces both OS archives with verified `SHA256SUMS` from a clean checkout; zonky-Postgres spike passes initdb + full app run on RHEL 9 minimal (top risk — fallback: CI source build of relocatable Postgres).
- **Phase 2 — installer core (native mode).** Accept: fresh install → reboot → app reachable **in full mode** (`/healthz` 200, `degraded: false` — not merely serving pages) without rerunning installer, on: Win11 non-admin, Server 2019+ admin (WinSW services), Ubuntu 22.04 non-root, RHEL 9. Existing-data adoption passes the validation gauntlet; corrupted/foreign dirs are refused with actionable messages.
- **Phase 3 — lifecycle.** Accept: v1→v2 upgrade preserves data; forced verify-failure auto-reverts (pre-migration) or `rollback --to-backup` restores (post-migration); `diagnose` zip complete with secrets redacted; uninstall removes install dir + autostart, keeps data unless `--purge-data`.
- **Phase 4 — k8s add-on.** Accept: air-gapped machine with Docker preinstalled reaches `/healthz` on NodePort 30080 with zero registry access; `k8s repair` recovers from a deleted pod/deployment.

**Top risks:** zonky Postgres locale/extension gaps on RHEL (Phase-1 spike + CI-build fallback); Grafana subpath/auth-proxy drift vs the compose-proven values (template from working compose config; verify step exercises the embed bootstrap); schtasks blocked by GPO (Run-key fallback + admin service path); AV vs unsigned binaries (zip not SFX, signing hook).

## Verification (end-to-end, per phase)

- Phase 0: `go build -mod=vendor ./cmd/pinger/`; run `create-admin` against the dev DB then log in via the UI; `GOOS=linux` build in WSL/VM for the DGRAM path; minimal-profile UI walkthrough for C4.
- Phases 1–3: the pipeline's own install-smoke gate, plus manual matrix runs (Win11 user, Server admin, Ubuntu user, RHEL) exercising: install → reboot → launch → upgrade → rollback → uninstall, and `validate-data` against a copied real dev `pgdata`. Add a degraded-mode drill on at least one platform: `pg_ctl stop` while running → `pinger-setup status` shows the backend as running-but-DEGRADED within ~10s → start Postgres → back to full mode within ~10s, no backend restart (both directions, per the boot-degraded vs drop-mid-run distinction).
- Phase 4: connected machine builds add-on; air-gapped VM (Docker preinstalled, no DNS/registry) runs `k8s deploy`; confirm no image pulls attempted (`kubectl get events`).
