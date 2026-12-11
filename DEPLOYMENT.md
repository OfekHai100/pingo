# Pingo Pinger — Deployment Guide

This guide covers two deployment methods: **Docker (local dev)** and **Minikube (Kubernetes)**.

---

## Prerequisites

| Tool | Version | Purpose |
|------|---------|---------|
| Docker Desktop | 4.x+ | Containers & Minikube driver |
| Go | 1.24+ | Backend build (local only) |
| Node.js | 20+ | Frontend build / dev server |
| Minikube | 1.38+ | Local Kubernetes cluster |

Minikube binary location on this machine: `C:\Users\OfekH\Desktop\minikube.exe`

---

## Option A: Docker (Local Development)

### 1. Start the database

```bash
cd deploy
docker compose -f docker-compose.dev.yml up -d postgres
```

Wait for readiness:

```bash
docker exec pinger-postgres pg_isready -U pinger -d pinger
```

### 2. Seed the admin user (first time only)

The database starts empty. Create the `admin` user:

```sql
-- Connect into the container
docker exec -it pinger-postgres psql -U pinger -d pinger

-- Run inside psql (password = "admin", hashed with Argon2id):
INSERT INTO users (username, password_hash, role) VALUES (
  'admin',
  '$argon2id$v=19$m=65536,t=1,p=4$<generate-a-hash>',
  'admin'
);
```

To generate the hash, build and run the seed helper:

```bash
cd backend
go run -mod=vendor ./cmd/seed/main.go admin
# prints the hash — paste it into the INSERT above
```

Or use the `/api/auth/register` endpoint (creates a `user` role, then promote via SQL):

```bash
curl -X POST http://localhost:8080/api/auth/register \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"admin"}'

# Then promote to admin:
docker exec pinger-postgres psql -U pinger -d pinger \
  -c "UPDATE users SET role='admin' WHERE username='admin';"
```

### 3. Start Prometheus & Grafana

```bash
cd deploy
docker compose -f docker-compose.dev.yml up -d prometheus grafana
```

### 4. Build & start the backend

```powershell
cd backend
go build -mod=vendor -o pinger.exe ./cmd/pinger/
```

Then start it:

```powershell
# Option A: Use the provided script
powershell -File scripts/start-backend.ps1

# Option B: Run directly
cd backend
./pinger.exe
```

The backend listens on **http://localhost:8080**. Verify:

```bash
curl http://localhost:8080/healthz
# → {"ok":true}
```

### 5. Start the frontend dev server

```bash
cd frontend
npm install   # first time only
npm run dev -- --host
```

The frontend runs on **http://localhost:5173** and proxies `/api` and `/ws` to the backend on port 8080 (configured in `vite.config.js`).

### 6. Verify the full stack

| Service | URL | Check |
|---------|-----|-------|
| Frontend | http://localhost:5173 | Browser — login page |
| Backend | http://localhost:8080/healthz | `{"ok":true}` |
| Prometheus | http://localhost:9090 | Targets page — pinger UP |
| Grafana | http://localhost:3001 | Dashboard: "Device Metrics" |

Login with **admin / admin**.

### Service ports summary

| Service | Container name | Port |
|---------|---------------|------|
| PostgreSQL | pinger-postgres | 5432 |
| Prometheus | deploy-prometheus-1 | 9090 |
| Grafana | deploy-grafana-1 | 3001 (maps to container 3000) |
| Backend | local process | 8080 |
| Frontend | local process | 5173 |

### Stopping everything

```bash
# Frontend: Ctrl+C in the terminal
# Backend: Ctrl+C or kill the pinger.exe process
# Containers:
cd deploy
docker compose -f docker-compose.dev.yml down
```

---

## Option B: Minikube (Kubernetes)

### 1. Start Minikube

```bash
minikube start --driver=docker
```

### 2. Build the Docker image into Minikube

The image must be built inside Minikube's Docker daemon (the backend manifest uses `imagePullPolicy: Never`):

```bash
cd <project-root>
minikube image build -t pingo/pinger:latest .
```

This runs the multi-stage Dockerfile which:
1. Builds the Vue frontend (`npm run build`)
2. Builds the Go backend (`go build -mod=vendor`)
3. Packages both into an Alpine runtime image

### 3. Apply all Kubernetes manifests

```bash
minikube kubectl -- apply \
  -f k8s/namespace.yaml \
  -f k8s/secrets.yaml \
  -f k8s/configmap.yaml \
  -f k8s/postgres.yaml \
  -f k8s/backend.yaml \
  -f k8s/prometheus.yaml \
  -f k8s/grafana.yaml \
  -f k8s/pdb.yaml \
  -f k8s/networkpolicy.yaml
```

NetworkPolicies require a CNI that enforces them, such as Calico or Cilium.

### 4. Wait for rollout

```bash
minikube kubectl -- -n pingo rollout status statefulset/postgres --timeout=90s
minikube kubectl -- -n pingo rollout status deployment/pinger-backend --timeout=120s
minikube kubectl -- -n pingo rollout status deployment/prometheus --timeout=60s
minikube kubectl -- -n pingo rollout status deployment/grafana --timeout=60s
```

PostgreSQL backups are also created by `k8s/postgres.yaml`:

```bash
minikube kubectl -- -n pingo get pvc postgres-backups
minikube kubectl -- -n pingo get cronjob postgres-nightly-backup
```

### 5. Access the services

With the Docker driver, NodePort IPs aren't directly reachable from Windows. Use `minikube service` to create tunnels:

```bash
# Backend (NodePort 30080)
minikube service -n pingo pinger-backend --url
# → prints something like http://127.0.0.1:52341

# Grafana is private ClusterIP. Reach it through the backend proxy after login.
echo "http://$(minikube ip):30080/grafana"
# → prints something like http://127.0.0.1:52355
```

Keep these running — they tunnel traffic to the cluster.

### 6. Seed the admin user (first time)

```bash
# Get the postgres pod name
minikube kubectl -- -n pingo get pods -l app=postgres

# Exec into it
minikube kubectl -- -n pingo exec -it postgres-0 -- \
  psql -U pinger -d pinger -c \
  "INSERT INTO users (username, password_hash, role) VALUES ('admin', '<argon2id-hash>', 'admin');"
```

### 7. Run the frontend locally (optional)

The Minikube backend image serves the built frontend at `/` on port 8080. But for development you can also run the Vite dev server locally, pointing its proxy to the tunneled backend URL:

```bash
cd frontend
VITE_API_URL=http://127.0.0.1:<tunnel-port> npm run dev -- --host
```

### Kubernetes architecture

```
pingo namespace
├── postgres (StatefulSet, 1 replica, 5Gi PVC)
│   └── ClusterIP service → :5432
├── pinger-backend (Deployment, 1 replica)
│   └── NodePort service → :8080 (→ 30080)
├── prometheus (Deployment, 1 replica, 10Gi PVC)
│   └── ClusterIP service → :9090
└── grafana (Deployment, 1 replica)
    └── ClusterIP service → :3000, reached via backend /grafana proxy
```

### Optional: Ingress

To use a single hostname instead of NodePorts:

```bash
minikube addons enable ingress
minikube kubectl -- apply -f k8s/ingress.yaml
```

Then add to your hosts file:

```
<minikube-ip>  pingo.local
```

Access everything at `http://pingo.local`.

### PostgreSQL backups and restore

The Kubernetes deployment creates a separate `postgres-backups` PVC and a `postgres-nightly-backup` CronJob.

| Resource | Purpose |
|----------|---------|
| `postgres-backups` PVC | Separate persistent volume for database dumps |
| `postgres-nightly-backup` CronJob | Runs every night at `03:15 UTC` |

The CronJob writes custom-format dumps to:

```text
/backups/pinger/pinger-YYYYMMDDTHHMMSSZ.dump
```

It also writes a matching `.sha256` file and deletes dump files older than `30` days from the backup PVC.

Run a backup immediately:

```bash
minikube kubectl -- -n pingo create job \
  --from=cronjob/postgres-nightly-backup \
  postgres-backup-manual-$(date +%Y%m%d%H%M%S)
```

Create a temporary pod for browsing/restoring backups:

```bash
minikube kubectl -- -n pingo apply -f - <<'EOF'
apiVersion: v1
kind: Pod
metadata:
  name: postgres-backup-browser
  namespace: pingo
spec:
  restartPolicy: Never
  containers:
    - name: browser
      image: postgres:16
      command: ["sleep", "3600"]
      env:
        - name: POSTGRES_HOST
          value: "postgres.pingo.svc.cluster.local"
        - name: POSTGRES_USER
          value: "pinger"
        - name: POSTGRES_DB
          value: "pinger"
        - name: PGPASSWORD
          valueFrom:
            secretKeyRef:
              name: pinger-secrets
              key: POSTGRES_PASSWORD
      volumeMounts:
        - name: postgres-backups
          mountPath: /backups
  volumes:
    - name: postgres-backups
      persistentVolumeClaim:
        claimName: postgres-backups
EOF
```

List and verify available backups:

```bash
minikube kubectl -- -n pingo exec postgres-backup-browser -- \
  sh -c "ls -lh /backups/pinger && sha256sum -c /backups/pinger/*.sha256"
```

Restore a backup:

```bash
# 1. Stop application writes.
minikube kubectl -- -n pingo scale deployment/pinger-backend --replicas=0

# 2. Restore. Replace BACKUP_FILE with one of the dump paths under /backups/pinger.
minikube kubectl -- -n pingo exec postgres-backup-browser -- \
  sh -ec 'BACKUP_FILE=/backups/pinger/pinger-YYYYMMDDTHHMMSSZ.dump; \
  pg_restore --host="$POSTGRES_HOST" --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" \
  --clean --if-exists --no-owner --no-privileges "$BACKUP_FILE"'

# 3. Restart the backend.
minikube kubectl -- -n pingo scale deployment/pinger-backend --replicas=1

# 4. Remove the temporary browser pod.
minikube kubectl -- -n pingo delete pod postgres-backup-browser
```

For disaster recovery outside the cluster, mirror the backup PVC contents to an S3-compatible object store from a separate sync job. Keep the PVC backup for fast local restores, but do not rely on it as the only off-cluster copy.

### Stopping / cleaning up

```bash
# Delete all resources
minikube kubectl -- delete namespace pingo

# Stop minikube
minikube stop
```

---

## Configuration Reference

### Backend (config.yaml)

| Key | Default | Description |
|-----|---------|-------------|
| `server.addr` | `:8080` | Listen address |
| `server.jwt_secret` | — | JWT signing key (set in secrets for k8s) |
| `db.dsn` | `postgres://pinger:pinger@localhost:5432/pinger` | PostgreSQL connection string |
| `ping.interval_seconds` | `10` | Ping cycle interval |
| `ping.timeout_ms` | `1200` | ICMP timeout |
| `ping.burst` | `3` | Packets per ping |
| `ping.workers` | `256` | Concurrent ping workers |
| `ping.window_size` | `10` (prod) / `3` (dev) | Sliding window for hysteresis |
| `prometheus.enable` | `true` | Expose /metrics |
| `rollup.run_at` | `02:10` | Nightly rollup time |

### Environment overrides

| Variable | Overrides |
|----------|-----------|
| `PINGER_DB_DSN` | `db.dsn` |
| `PINGER_JWT_SECRET` | `server.jwt_secret` |
| `PINGER_ALERTS_CALLBACK_URL` | `alerts.callback_url` |
| `CONFIG_PATH` | Path to config.yaml file |
| `GIN_MODE` | Set to `release` for production |

### Frontend (.env)

| Variable | Value | Description |
|----------|-------|-------------|
| `VITE_GRAFANA_DEVICE_DASHBOARD_UID` | `device-metrics` | Grafana dashboard UID for device detail iframes |

---

## Troubleshooting

**Backend panics with "failed to connect to postgres"**
- Ensure PostgreSQL is running: `docker exec pinger-postgres pg_isready -U pinger -d pinger`
- Check that the `pinger` role exists: `docker exec pinger-postgres psql -U postgres -c "\du"`

**Grafana panels not showing in device details**
- Verify `frontend/.env` has `VITE_GRAFANA_DEVICE_DASHBOARD_UID=device-metrics`
- Restart the Vite dev server after changing `.env` (Vite reads it at startup)
- Confirm Grafana has anonymous access: `GF_AUTH_ANONYMOUS_ENABLED=true`
- Run `.\scripts\health-check.ps1`; it verifies the Prometheus scrape, stored
  series query, and a real Grafana datasource query, and exits non-zero on
  failure.
- When started through `.\start-dev.ps1`, `.run\watchdog.log` records automatic
  detection and recovery. Use `-AllowDockerDesktopRecovery` only on a machine
  where restarting Docker Desktop will not disrupt unrelated containers.

**Docker Desktop disk usage keeps growing**
- Run `.\scripts\docker-storage-maintenance.ps1` to prune dangling images and
  build cache older than seven days. Anonymous volumes are preserved unless
  `-PruneAnonymousVolumes` is explicitly supplied.
- After deleting large Docker data, run
  `.\scripts\compact-docker-vhdx.ps1`. It requires administrator approval,
  briefly stops Docker Desktop, compacts its offline WSL VHDX, and restarts it.
- Pingo retains raw `ping_history` samples for 30 days. Complete expired
  weekly partitions are removed at startup and every six hours; hourly and
  daily rollups remain available for longer-range analysis.

### Fleet-size-adaptive probe intervals

Adaptive intervals are enabled by default. Disable them (falling back to the
fixed `interval_*` fields above) with:

```yaml
ping:
  adaptive:
    enabled: false
```

The scheduler derives effective UP, FLICKERING, and randomized DOWN intervals
from the live target count, worker count, timeout, burst sizes, and the
configured worker-budget fraction. Target-count changes must cross a 10% band
or a fleet-size tier, and updates are limited to once every two minutes.
Existing scheduled probes are not moved; each target adopts a new interval
after its next probe.

The following metrics expose every decision:

- `pinger_effective_interval_*_seconds`
- `pinger_estimated_busy_workers`
- `pinger_adaptive_headroom_ratio`
- `pinger_adaptive_at_ceiling{param="up|flickering|down"}`

If a ceiling metric becomes `1`, the fleet exceeds the configured
single-instance capacity. Increase `ping.workers`, reduce `timeout_ms`, or
shard targets across scheduler instances. Per-IP and per-subnet limiters can
only reduce actual concurrency, so the estimate is intentionally conservative.

**Page keeps refreshing after login**
- Likely a stale/expired JWT token in localStorage. Open browser DevTools → Application → Local Storage → delete the `token` entry, then reload.

**Minikube NodePort not reachable**
- With the Docker driver, use `minikube service -n pingo <service> --url` to create a tunnel.
- Alternatively, use `minikube tunnel` for LoadBalancer-type access.

**"role pinger does not exist" in PostgreSQL**
- The container was created without the `POSTGRES_USER=pinger` env. Fix:
  ```bash
  docker exec pinger-postgres psql -U postgres -c \
    "CREATE USER pinger WITH PASSWORD 'pinger' SUPERUSER; ALTER DATABASE pinger OWNER TO pinger;"
  ```
