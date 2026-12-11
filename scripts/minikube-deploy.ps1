<#
.SYNOPSIS
    Deploy Pingo Pinger to Minikube.
.DESCRIPTION
    Builds the Docker image inside Minikube, generates secrets,
    and applies all Kubernetes manifests in dependency order.
.NOTES
    Prerequisites: minikube, kubectl installed and on PATH.
    Run from the project root: .\scripts\minikube-deploy.ps1
#>

param(
    [string]$Driver = "docker",
    [int]$Memory = 4096,
    [int]$Cpus = 2
)

$ErrorActionPreference = "Stop"
$ProjectRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$K8sDir = Join-Path $ProjectRoot "k8s"

function Write-Step($n, $msg) {
    Write-Host "`n[$n] $msg" -ForegroundColor Cyan
}

# ============================================================
# Step 1: Ensure Minikube is running
# ============================================================
Write-Step 1 "Checking Minikube status..."

$minikubeRunning = $false
try {
    $status = & minikube status --format='{{.Host}}' 2>&1
    if ($status -match "Running") {
        $minikubeRunning = $true
        Write-Host "  Minikube is already running." -ForegroundColor Green
    }
} catch {}

if (-not $minikubeRunning) {
    Write-Host "  Starting Minikube (driver=$Driver, memory=${Memory}MB, cpus=$Cpus)..." -ForegroundColor Yellow
    & minikube start --driver=$Driver --memory=$Memory --cpus=$Cpus
    if ($LASTEXITCODE -ne 0) { throw "Failed to start Minikube" }
    Write-Host "  Minikube started." -ForegroundColor Green
}

# ============================================================
# Step 2: Build Docker image inside Minikube
# ============================================================
Write-Step 2 "Building Docker image (pingo/pinger:latest)..."

Push-Location $ProjectRoot
try {
    & minikube image build -t pingo/pinger:latest -f Dockerfile .
    if ($LASTEXITCODE -ne 0) { throw "Docker image build failed" }
    Write-Host "  Image built successfully." -ForegroundColor Green
} finally {
    Pop-Location
}

# ============================================================
# Step 3: Generate secrets (only if they don't already exist)
# ============================================================
Write-Step 3 "Checking Kubernetes secrets..."

# mem-reduction-plan.md Step 4 deployment-overlap fix #3: this script used to
# regenerate JWT/Grafana secrets on every invocation. Restarting only the
# backend (fix #1 below) then leaves the still-running Grafana pod holding a
# stale service key (breaking Grafana<->backend auth), and rotating the JWT
# secret invalidates every session. Only generate when the secret is missing;
# deliberate rotation must restart every consumer of the secret in the same
# operation (not automated here).
& kubectl get secret pinger-secrets -n pingo 2>&1 | Out-Null
$secretsExist = ($LASTEXITCODE -eq 0)

if ($secretsExist) {
    Write-Host "  pinger-secrets already exists — leaving it in place." -ForegroundColor Green
} else {
    Write-Host "  Generating Kubernetes secrets..." -ForegroundColor Yellow

    # Generate a random 32-character JWT secret
    $chars = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789'
    $jwtSecret = -join (1..32 | ForEach-Object { $chars[(Get-Random -Maximum $chars.Length)] })
    $grafanaServiceKey = -join (1..32 | ForEach-Object { $chars[(Get-Random -Maximum $chars.Length)] })
    $jwtSecretB64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($jwtSecret))
    $grafanaServiceKeyB64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($grafanaServiceKey))
    $pgPasswordB64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes("pinger"))

    Write-Host "  JWT secret generated (32 chars)." -ForegroundColor Green
    Write-Host "  Grafana service key generated (32 chars)." -ForegroundColor Green

    # Read secrets template and replace placeholders
    $secretsYaml = Get-Content (Join-Path $K8sDir "secrets.yaml") -Raw
    $secretsYaml = $secretsYaml -replace 'POSTGRES_PASSWORD: .*', "POSTGRES_PASSWORD: $pgPasswordB64"
    $secretsYaml = $secretsYaml -replace 'PINGER_JWT_SECRET: .*', "PINGER_JWT_SECRET: $jwtSecretB64"
    $secretsYaml = $secretsYaml -replace 'GRAFANA_SERVICE_KEY: .*', "GRAFANA_SERVICE_KEY: $grafanaServiceKeyB64"

    $tempSecrets = Join-Path $env:TEMP "pinger-secrets.yaml"
    $secretsYaml | Out-File -FilePath $tempSecrets -Encoding UTF8 -NoNewline

    & kubectl apply -f $tempSecrets
    if ($LASTEXITCODE -ne 0) { throw "kubectl apply -f $tempSecrets failed" }

    Remove-Item $tempSecrets -Force -ErrorAction SilentlyContinue
}

# ============================================================
# Step 4: Apply namespace and configmaps
# ============================================================
Write-Step 4 "Applying namespace and configmaps..."

# mem-reduction-plan.md Step 4 deployment-overlap fix #4: none of these
# apply calls checked $LASTEXITCODE — a silent failure here (e.g. a
# malformed manifest) would leave the cluster in a state the rest of the
# script wrongly assumes succeeded.
& kubectl apply -f (Join-Path $K8sDir "namespace.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply namespace.yaml failed" }
& kubectl apply -f (Join-Path $K8sDir "configmap.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply configmap.yaml failed" }

Write-Host "  Base resources applied." -ForegroundColor Green

# ============================================================
# Step 5: Deploy PostgreSQL and wait for it
# ============================================================
Write-Step 5 "Deploying PostgreSQL..."

& kubectl apply -f (Join-Path $K8sDir "postgres.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply postgres.yaml failed" }

# mem-reduction-plan.md Step 4 deployment-overlap fix #4 (PVC half): a PVC
# capacity change can fail silently (e.g. a StorageClass without
# allowVolumeExpansion) while this script's exit-code check above only knows
# the *apply* succeeded, not that the requested size actually took effect.
# Verify observed reality before trusting it. (Comparing this against the
# backend's db.volume_capacity_gb disk-space-gate config is Step 1's
# addition, once that config field exists — this just surfaces the number.)
$pvcCapacity = (& kubectl get pvc postgres-data -n pingo -o jsonpath='{.status.capacity.storage}' 2>&1)
if ($LASTEXITCODE -eq 0 -and $pvcCapacity) {
    Write-Host "  postgres-data PVC observed capacity: $pvcCapacity" -ForegroundColor Green
} else {
    Write-Host "  Could not read postgres-data PVC capacity yet (may still be provisioning)." -ForegroundColor Yellow
}

# mem-reduction-plan.md Step 4 deployment-overlap fix #2: `kubectl wait
# --for=condition=ready pod -l app=postgres` matches an old, already-ready
# pod on a re-run and returns immediately (a false-positive). `rollout
# status` on the StatefulSet tracks the new generation instead.
Write-Host "  Waiting for PostgreSQL rollout (timeout: 120s)..." -ForegroundColor Yellow
& kubectl rollout status statefulset/postgres -n pingo --timeout=120s
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL failed to become ready" }
Write-Host "  PostgreSQL is ready." -ForegroundColor Green

# ============================================================
# Step 6: Deploy backend, Prometheus, and Grafana
# ============================================================
Write-Step 6 "Deploying backend, Prometheus, and Grafana..."

& kubectl apply -f (Join-Path $K8sDir "backend.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply backend.yaml failed" }
& kubectl apply -f (Join-Path $K8sDir "prometheus.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply prometheus.yaml failed" }
& kubectl apply -f (Join-Path $K8sDir "grafana.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply grafana.yaml failed" }
# mem-reduction-plan.md Step 1: volstat reuses pingo/pinger:latest (the
# `volstat` subcommand) — same stale-image trap as the backend below.
& kubectl apply -f (Join-Path $K8sDir "volstat.yaml")
if ($LASTEXITCODE -ne 0) { throw "kubectl apply volstat.yaml failed" }

# mem-reduction-plan.md Step 4 deployment-overlap fix #1: rebuilding the same
# pingo/pinger:latest tag and re-applying an unchanged pod template does
# NOT restart the existing pod — `strategy: Recreate` (now set on
# backend.yaml and volstat.yaml) only governs *how* a rollout replaces pods,
# not *whether* one happens at all. Force it explicitly for every Deployment
# running this image.
Write-Host "  Restarting backend and volstat to pick up the freshly built image..." -ForegroundColor Yellow
& kubectl rollout restart deployment/pinger-backend -n pingo
if ($LASTEXITCODE -ne 0) { throw "kubectl rollout restart deployment/pinger-backend failed" }
& kubectl rollout restart deployment/volstat -n pingo
if ($LASTEXITCODE -ne 0) { throw "kubectl rollout restart deployment/volstat failed" }

Write-Host "  Waiting for rollouts (timeout: 120s)..." -ForegroundColor Yellow

# Fix #2 continued: `rollout status` tracks the new ReplicaSet generation
# instead of matching whichever pod (old or new) currently satisfies the
# label selector.
& kubectl rollout status deployment/pinger-backend -n pingo --timeout=120s
if ($LASTEXITCODE -ne 0) { throw "Backend failed to become ready" }
Write-Host "  Backend is ready." -ForegroundColor Green

& kubectl rollout status deployment/prometheus -n pingo --timeout=60s
if ($LASTEXITCODE -ne 0) { throw "Prometheus failed to become ready" }
Write-Host "  Prometheus is ready." -ForegroundColor Green

& kubectl rollout status deployment/grafana -n pingo --timeout=60s
if ($LASTEXITCODE -ne 0) { throw "Grafana failed to become ready" }
Write-Host "  Grafana is ready." -ForegroundColor Green

& kubectl rollout status deployment/volstat -n pingo --timeout=60s
if ($LASTEXITCODE -ne 0) { throw "volstat failed to become ready" }
Write-Host "  volstat is ready." -ForegroundColor Green

# ============================================================
# Step 7: Print access URLs and run health check
# ============================================================
Write-Step 7 "Deployment complete!"

$minikubeIP = (& minikube ip).Trim()

Write-Host ""
Write-Host "  ========================================" -ForegroundColor Cyan
Write-Host "  Pingo Pinger — Minikube Deployment" -ForegroundColor Cyan
Write-Host "  ========================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "  Backend:    http://${minikubeIP}:30080" -ForegroundColor White
Write-Host "  Grafana:    http://${minikubeIP}:30080/grafana  (via backend proxy)" -ForegroundColor White
Write-Host "  Health:     http://${minikubeIP}:30080/healthz" -ForegroundColor White
Write-Host "  Metrics:    http://${minikubeIP}:30080/metrics" -ForegroundColor White
Write-Host ""

# Health check
try {
    $health = Invoke-RestMethod "http://${minikubeIP}:30080/healthz" -TimeoutSec 10
    if ($health.ok -eq $true) {
        Write-Host "  Health check: PASSED" -ForegroundColor Green
    } else {
        Write-Host "  Health check: UNEXPECTED RESPONSE" -ForegroundColor Yellow
    }
} catch {
    Write-Host "  Health check: FAILED ($($_.Exception.Message))" -ForegroundColor Red
    Write-Host "  The backend may still be initializing. Try again in a few seconds." -ForegroundColor Yellow
}

Write-Host ""
Write-Host "  Pod status:" -ForegroundColor Cyan
& kubectl get pods -n pingo -o wide

Write-Host ""
Write-Host "  To tear down: kubectl delete namespace pingo" -ForegroundColor Yellow
Write-Host "  To view logs: kubectl logs -n pingo deployment/pinger-backend" -ForegroundColor Yellow
