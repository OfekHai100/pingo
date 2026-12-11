# deploy/templates — canonical config templates (offline installer)

Single source of truth for every rendered runtime config in the **native-mode
offline install** (see `docs/offline-installer-plan.md`, Part D). The
`pinger-setup` installer renders these with Go `text/template` at install
time; nothing here is read by the app directly.

Until the Phase-1 drift checks land, the older copies of this configuration
(`deploy/docker-compose.dev.yml` + `deploy/prometheus.yml` +
`deploy/grafana-provisioning/`, the here-strings in `scripts/build.ps1`, and
`k8s/configmap.yaml`) remain authoritative for their own deployment targets —
keep them in sync by hand, as before. New divergence should be fixed HERE
first.

## Template data contract

One flat struct is passed to every template. Paths are absolute; on Windows
they may use either slash direction (Go's template output is consumed by the
respective program, all of which accept forward slashes).

| Field | Meaning / default |
|---|---|
| `AppHost` | Backend bind host, default `127.0.0.1` (loopback avoids firewall prompts) |
| `AppPort` | Backend port, default `8080` |
| `JWTSecret` | Generated per install, 48 random bytes base64 |
| `DBPort` | PostgreSQL port, default `5432` |
| `DBPassword` | Generated per install (never the dev `pinger` default) |
| `PostgresMemLimitMB` | Host-derived (5% RAM clamped [768,2048] rounded to 256 — same formula as `scripts/postgres-mem-limit.ps1`) |
| `VolumeCapacityGB` | Host-derived (`installer/internal/voltune`: ~50% of free disk on `DataDir` at install time). `0` on non-Windows (no live-check backend, see `HostFreeSpacePath`) — omits both compaction-gate fields from config.yaml, disabling nightly partition compaction |
| `HostFreeSpacePath` | `DataDir`, when `VolumeCapacityGB > 0` (Windows only) — re-measured live via `GetDiskFreeSpaceEx` before each nightly compaction |
| `PrometheusEnabled` | Full profile: true; minimal: false |
| `PrometheusPort` | Default `9090` |
| `GrafanaEnabled` | Full profile: true; minimal: false |
| `GrafanaPort` | Default `3001` (matches compose/smoke_test, NOT install_services.ps1's 3000 banner) |
| `GrafanaAdminPassword` | Generated per install |
| `GrafanaServiceKey` | Generated per install; also becomes `prometheus.grafana_key` |
| `DataDir` | The data root (pgdata, prometheus, grafana, report-artifacts, logs, run, secrets) |
| `CurrentDir` | The active versioned install dir (`<install-root>/current`) |
| `PgBinDir` | `{{CurrentDir}}/pgsql/bin` |
| `GrafanaDashboardsDir` | Directory holding the provisioned dashboard JSONs |
| `ResourceGovernorEnabled` | Installer default: true (host-adaptive footprint on unknown customer hardware) |
| `ServiceUser` | Admin-mode services only: account to run as (Linux system units) |

## Files

- `config.yaml.tmpl` — backend config (from `backend/config.example.yaml`)
- `prometheus.yml.tmpl` — includes the remote_read bridge (the `scripts/build.ps1` here-string omits it — known drift this file fixes)
- `grafana.ini.tmpl` — native-mode equivalent of the compose `GF_*` env vars
- `grafana-datasources.yml.tmpl` — backend query bridge (default) + Prometheus-Direct; loopback URLs instead of compose's `host.docker.internal`
- `grafana-dashboards.yml.tmpl` — dashboard provider; JSONs are copied verbatim from `deploy/grafana-provisioning/dashboards/*.json` at bundle-build time
- `systemd/pingo-*.service.tmpl` — Linux units; rendered into either `/etc/systemd/system` (admin) or `~/.config/systemd/user` (user mode — `User=` lines are emitted only in admin mode)
- `winsw/pingo-*.xml.tmpl` — Windows admin-mode services (WinSW)

The recording rules file `deploy/prometheus-rules/pingo-recording.yml` is
copied verbatim (not templated) into `rules/` next to the rendered
prometheus.yml.
