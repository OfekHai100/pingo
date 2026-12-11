<p align="center">
  <img src="frontend/public/pingo-wordmark.png" alt="Pingo" width="320">
</p>

<h1 align="center">Pingo</h1>

<p align="center"><strong>Self-hosted network availability monitoring for connected and air-gapped environments.</strong></p>
<p align="center">Live fleet dashboards · Outage analysis · Scheduled reports · Offline installers</p>

Pingo tracks device reachability, latency, and packet loss through ICMP. Operators can see which devices are down, check whether outages overlap, and trace what happened over time from a single web console. Add targets by IP address, hostname, or URL. For URLs, Pingo probes the host via ICMP.

## What you can do

| Capability | What Pingo provides |
| --- | --- |
| **Monitor a fleet live** | WebSocket updates, shareable dashboards, virtualized device panels, and fleet and down-device views. |
| **Investigate outages** | Device timelines, network health summaries, correlated outages, and editable topology maps. |
| **Report on availability** | Run or schedule reports, review previous runs, and export XLSX workbooks. |
| **Notify operators** | In-app alerts with configurable chat and email delivery. |
| **Operate in isolated networks** | Self-contained Windows and Linux installer bundles. Full includes Prometheus and Grafana, while Minimal runs the core monitor with PostgreSQL. |
| **Work in English or Hebrew** | A localized interface with right-to-left layout support. |

## Architecture

```mermaid
flowchart LR
    Targets["Network devices"] <-->|ICMP| Scheduler["Go probe scheduler"]
    Scheduler --> API["Go API and WebSocket"]
    API <--> PG[("PostgreSQL")]
    UI["Vue operator console"] <-->|REST and WebSocket| API
    Prom["Prometheus"] -->|Scrapes metrics| API
    Graf["Grafana"] -->|Queries metrics| Prom
    UI <-->|Embedded dashboards| Graf
```

PostgreSQL stores fleet configuration, history, and report metadata. Prometheus and Grafana provide time-series metrics and dashboards. In native deployments, the backend can continue probing previously cached targets during a PostgreSQL outage and reports degraded readiness until the database recovers.

## Run locally on Windows

Install Go 1.24.3 or newer, Node.js 20 or newer with npm, and Docker Desktop with Compose. From the repository root, run:

```powershell
.\start-dev.ps1
```

Open [the local console](http://localhost:5173) and sign in with the development credentials printed by the script. The launcher starts the database, metrics stack, backend, frontend, and development watchdog. Use a trusted development network and keep the bundled development credentials out of production.

```powershell
.\stop-dev.ps1
```

## Deployment options

| Environment | Start here |
| --- | --- |
| **Native Windows or Linux** | See the [offline installer guide](README-OFFLINE.txt) and [bundle verification guide](docs/offline-installer-vm-verification.md). Build the ZIP and tarball on a connected build machine with `./scripts/build-bundle.ps1 -Version <version>`. |
| **Kubernetes / Minikube** | Follow the [deployment guide](DEPLOYMENT.md) for container builds, manifests, service access, and database backup and restore. |
| **Windows Server hosting a Linux VM** | Use the [Windows Server guide](docs/windows-server-deployment.md) or the [Server 2012 / 2012 R2 guide](docs/windows-server2012-deployment.md). |

For deployment configuration, see the [Go backend example](backend/config.example.yaml) and the [installer templates](deploy/templates/). For metric definitions and implementation notes, see the [analytics reference](docs/analytics-definitions.md).

## Source and verification

| Directory | Contents |
| --- | --- |
| [backend/](backend/) | Go API, ICMP scheduler, embedded PostgreSQL migrations, and reporting workers |
| [frontend/](frontend/) | Vue 3 operator console, Pinia state, and frontend tests |
| [installer/](installer/) and [installer-gui/](installer-gui/) | Native installer CLI and Windows setup UI |
| [deploy/](deploy/) and [k8s/](k8s/) | Compose, Kubernetes, Prometheus rules, and Grafana provisioning |
| [scripts/](scripts/) and [buildtools/](buildtools/) | Build, bundle, deployment, and maintenance tooling |

Run these commands from the repository root in PowerShell:

```powershell
go -C backend test -mod=vendor ./...
go -C installer test ./...
go -C installer-gui test ./...  # Windows
npm --prefix frontend ci
npm --prefix frontend test
npm --prefix frontend run build
```
