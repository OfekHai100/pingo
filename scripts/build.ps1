# Pingo Pinger - Build Script
# Builds the Go backend and Vue frontend, packages into an air-gapped bundle.

param(
    [string]$OutputDir = "pinger_airgap_bundle",
    [switch]$SkipFrontend
)

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $PSScriptRoot
$BackendDir = Join-Path $RootDir "backend"
$FrontendDir = Join-Path $RootDir "frontend"

Write-Host "=== Pingo Pinger Build ===" -ForegroundColor Cyan

# Build Go backend
Write-Host "`n[1/4] Building Go backend..." -ForegroundColor Yellow
Push-Location $BackendDir
try {
    go build -mod=vendor -o pinger.exe ./cmd/pinger/
    if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
    Write-Host "  -> pinger.exe built successfully" -ForegroundColor Green
} finally {
    Pop-Location
}

# Build Vue frontend
if (-not $SkipFrontend) {
    Write-Host "`n[2/4] Building Vue frontend..." -ForegroundColor Yellow
    Push-Location $FrontendDir
    try {
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
        Write-Host "  -> frontend/dist built successfully" -ForegroundColor Green
    } finally {
        Pop-Location
    }
} else {
    Write-Host "`n[2/4] Skipping frontend build" -ForegroundColor Gray
}

# Create bundle directory
Write-Host "`n[3/4] Assembling air-gapped bundle..." -ForegroundColor Yellow
$BundleDir = Join-Path $RootDir $OutputDir
if (Test-Path $BundleDir) { Remove-Item -Recurse -Force $BundleDir }

# Backend
$BundleBackend = Join-Path $BundleDir "backend"
New-Item -ItemType Directory -Path $BundleBackend -Force | Out-Null
Copy-Item (Join-Path $BackendDir "pinger.exe") $BundleBackend
Copy-Item (Join-Path $BackendDir "config.example.yaml") (Join-Path $BundleBackend "config.yaml")

# Migrations (standalone copy for manual use). Keep the embedded migration
# directory as the single source of truth.
$BundleMigrations = Join-Path $BundleBackend "migrations"
New-Item -ItemType Directory -Path $BundleMigrations -Force | Out-Null
$MigrationSourceDir = Join-Path $BackendDir "internal\db\migrations"
$MigrationFiles = @(Get-ChildItem -LiteralPath $MigrationSourceDir -Filter "*.sql" -File | Sort-Object Name)
if ($MigrationFiles.Count -eq 0) {
    throw "No migrations found in $MigrationSourceDir"
}

foreach ($migration in $MigrationFiles) {
    Copy-Item -LiteralPath $migration.FullName -Destination $BundleMigrations
}

$SourceMigrationNames = @($MigrationFiles | ForEach-Object { $_.Name })
$BundleMigrationNames = @(
    Get-ChildItem -LiteralPath $BundleMigrations -Filter "*.sql" -File |
        Sort-Object Name |
        ForEach-Object { $_.Name }
)
$MigrationDiff = @(Compare-Object -ReferenceObject $SourceMigrationNames -DifferenceObject $BundleMigrationNames)
if ($MigrationDiff.Count -ne 0) {
    $details = $MigrationDiff | ForEach-Object { "$($_.SideIndicator) $($_.InputObject)" }
    throw "Bundle migrations differ from embedded migrations: $($details -join ', ')"
}

# Frontend dist
if (Test-Path (Join-Path $FrontendDir "dist")) {
    $BundleFrontend = Join-Path $BundleDir "frontend\dist"
    New-Item -ItemType Directory -Path (Join-Path $BundleDir "frontend") -Force | Out-Null
    Copy-Item -Recurse (Join-Path $FrontendDir "dist") (Join-Path $BundleDir "frontend\dist")
}

# Prometheus config
$BundleProm = Join-Path $BundleDir "prometheus"
New-Item -ItemType Directory -Path $BundleProm -Force | Out-Null

$PromYaml = @"
global:
  scrape_interval: 10s
  evaluation_interval: 15s

rule_files:
  - rules/pingo-recording.yml

scrape_configs:
  - job_name: 'pinger'
    static_configs:
      - targets: ['127.0.0.1:8080']
    metric_relabel_configs:
      # mem-reduction-plan.md Step 2 Phase A: pingo_target_* is pure TSDB
      # duplication of pinger_target_*; drop it from ingestion (~31% of the
      # scrape). Keep this rule identical to deploy/prometheus.yml.
      - source_labels: [__name__]
        regex: 'pingo_target_(status|quality|rtt_avg_ms|loss_pct|jitter_ms)'
        action: drop
"@
Set-Content -Path (Join-Path $BundleProm "prometheus.yml") -Value $PromYaml

# Prometheus recording rules — copy canonical file from deploy/prometheus-rules/.
# The inline pinger_rules.yml that previously contained
#   avg_over_time(pinger_rtt_ms[5m])          ← INVALID: pinger_rtt_ms is a Summary
# has been replaced with the version-controlled pingo-recording.yml which uses
#   avg_over_time(pinger_target_rtt_ms[5m])   ← valid: pinger_target_rtt_ms is a Gauge
$RulesDir = Join-Path $BundleProm "rules"
New-Item -ItemType Directory -Path $RulesDir -Force | Out-Null
$CanonicalRules = Join-Path $RootDir "deploy\prometheus-rules\pingo-recording.yml"
if (-not (Test-Path $CanonicalRules)) {
    throw "Recording rules not found at $CanonicalRules"
}
Copy-Item $CanonicalRules (Join-Path $RulesDir "pingo-recording.yml")
Write-Host "  -> Copied pingo-recording.yml into bundle" -ForegroundColor Green

# Validate recording rules with promtool (requires Docker or promtool in PATH).
# In CI this step is mandatory; in air-gap environments it can be skipped by
# setting SKIP_PROMTOOL_CHECK=1.
$SkipCheck = $env:SKIP_PROMTOOL_CHECK -eq "1"
if (-not $SkipCheck) {
    $PromtoolBin = (Get-Command promtool -ErrorAction SilentlyContinue)
    if ($PromtoolBin) {
        Write-Host "  -> Running promtool check rules..." -ForegroundColor Yellow
        & promtool check rules $CanonicalRules
        if ($LASTEXITCODE -ne 0) { throw "promtool check rules failed" }
        Write-Host "  -> Recording rules valid" -ForegroundColor Green
    } else {
        # Fall back to Docker if the Prometheus image is available.
        $DockerOk = $null -ne (Get-Command docker -ErrorAction SilentlyContinue)
        if ($DockerOk) {
            Write-Host "  -> Running promtool via Docker..." -ForegroundColor Yellow
            $rulesAbsDir = (Resolve-Path (Join-Path $RootDir "deploy\prometheus-rules")).Path
            docker run --rm -v "${rulesAbsDir}:/rules:ro" --entrypoint promtool prom/prometheus:latest check rules /rules/pingo-recording.yml
            if ($LASTEXITCODE -ne 0) { throw "promtool check rules (Docker) failed" }
            Write-Host "  -> Recording rules valid" -ForegroundColor Green
        } else {
            Write-Warning "promtool and Docker not found — skipping rule validation. Set SKIP_PROMTOOL_CHECK=1 to suppress this warning."
        }
    }
}

# Grafana provisioning
$BundleGrafana = Join-Path $BundleDir "grafana\provisioning\datasources"
New-Item -ItemType Directory -Path $BundleGrafana -Force | Out-Null

$GrafanaDatasource = @"
apiVersion: 1
datasources:
  - name: Prometheus
    type: prometheus
    access: proxy
    url: http://127.0.0.1:9090
    isDefault: true
    editable: false
"@
Set-Content -Path (Join-Path $BundleGrafana "datasource.yml") -Value $GrafanaDatasource

# Scripts directory
$BundleScripts = Join-Path $BundleDir "scripts"
New-Item -ItemType Directory -Path $BundleScripts -Force | Out-Null
Copy-Item (Join-Path $PSScriptRoot "install_services.ps1") $BundleScripts -ErrorAction SilentlyContinue

# Reports directory (empty, for runtime)
New-Item -ItemType Directory -Path (Join-Path $BundleBackend "reports") -Force | Out-Null

Write-Host "  -> Bundle assembled at $BundleDir" -ForegroundColor Green

# Summary
Write-Host "`n[4/4] Build complete!" -ForegroundColor Cyan
Write-Host "`nBundle contents:" -ForegroundColor White
Get-ChildItem -Recurse $BundleDir | Where-Object { -not $_.PSIsContainer } | ForEach-Object {
    $rel = $_.FullName.Substring($BundleDir.Length + 1)
    $size = "{0:N0} KB" -f ($_.Length / 1024)
    Write-Host "  $rel ($size)"
}
