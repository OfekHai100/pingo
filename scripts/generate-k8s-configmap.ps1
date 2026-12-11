<#
.SYNOPSIS
    Regenerates the Grafana provisioning section of k8s/configmap.yaml from
    the canonical source files in deploy/grafana-provisioning/.

.DESCRIPTION
    Source of truth:
      deploy/grafana-provisioning/datasources/datasource.yml  → ConfigMap datasource.yml
      deploy/grafana-provisioning/dashboards/dashboard.yml    → ConfigMap dashboard.yml
      deploy/grafana-provisioning/dashboards/*.json           → ConfigMap *.json keys

    The Grafana provisioning ConfigMap (ConfigMap 3 in k8s/configmap.yaml) is
    generated from these files so that air-gap deployments get all dashboards
    embedded in a single Kubernetes manifest.

    Run this script after editing any source dashboard or datasource file.
    Use --check to detect drift without writing changes.

.PARAMETER Check
    When set, the script compares what would be generated against the current
    k8s/configmap.yaml and exits with code 1 if they differ.

.PARAMETER SourceDir
    Path to the deploy/grafana-provisioning directory.
    Defaults to <repo-root>/deploy/grafana-provisioning.

.PARAMETER ConfigMapPath
    Path to k8s/configmap.yaml.
    Defaults to <repo-root>/k8s/configmap.yaml.

.EXAMPLE
    # Regenerate in place
    ./scripts/generate-k8s-configmap.ps1

    # Check for drift (CI use)
    ./scripts/generate-k8s-configmap.ps1 --check
#>
[CmdletBinding()]
param(
    [switch]$Check,
    [string]$SourceDir,
    [string]$ConfigMapPath
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# ── Resolve paths ──────────────────────────────────────────────────────────────
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if (-not $SourceDir) { $SourceDir = Join-Path $repoRoot "deploy\grafana-provisioning" }
if (-not $ConfigMapPath) { $ConfigMapPath = Join-Path $repoRoot "k8s\configmap.yaml" }

$datasourceSrc = Join-Path $SourceDir "datasources\datasource.yml"
$dashboardYaml = Join-Path $SourceDir "dashboards\dashboard.yml"
$dashboardsDir = Join-Path $SourceDir "dashboards"

foreach ($p in @($datasourceSrc, $dashboardYaml, $dashboardsDir, $ConfigMapPath)) {
    if (-not (Test-Path $p)) {
        Write-Error "Required path not found: $p"
        exit 1
    }
}

# ── Helper: indent a multi-line string by N spaces ────────────────────────────
function Indent-Block {
    param([string]$text, [int]$spaces)
    $pad = ' ' * $spaces
    # Normalize CRLF → LF, then indent each non-empty line
    $lines = $text -replace "`r`n", "`n" -replace "`r", "`n" -split "`n"
    ($lines | ForEach-Object { if ($_ -match '^\s*$') { '' } else { "$pad$_" } }) -join "`n"
}

# ── Build the k8s datasource.yml content (two datasources: direct + proxy) ────
# For Kubernetes, the Prometheus proxy URL is the backend service, not
# host.docker.internal (which is for docker-compose dev use only).
$k8sDatasource = @'
apiVersion: 1

datasources:
  # Direct Prometheus access (admin/internal use only).
  # Used by the fleet-diagnostics dashboard (uid: prometheus-direct).
  # Not for user-facing dashboards.
  - name: Prometheus-Direct
    uid: prometheus-direct
    type: prometheus
    access: proxy
    url: http://prometheus.pingo.svc.cluster.local:9090
    isDefault: false
    editable: false

  # Permission-aware query proxy (user-facing dashboards).
  # Grafana includes X-Grafana-User (via send_user_header) and X-Grafana-Service-Key
  # so the proxy enforces per-user target visibility.
  - name: Prometheus
    uid: prometheus
    type: prometheus
    access: proxy
    url: http://pinger-backend.pingo.svc.cluster.local:8080/api/grafana/prometheus
    isDefault: true
    editable: false
    jsonData:
      httpMethod: GET
      httpHeaderName1: X-Grafana-Service-Key
      httpHeaderName2: X-Grafana-Role
    secureJsonData:
      # Set GRAFANA_SERVICE_KEY env in Grafana pod (from pinger-secrets Secret).
      httpHeaderValue1: ${GRAFANA_SERVICE_KEY}
      httpHeaderValue2: Viewer
'@

# ── Build dashboard.yml content (same as source) ──────────────────────────────
$dashboardYamlContent = Get-Content -Raw -Encoding UTF8 $dashboardYaml

# ── Collect all dashboard JSON files ──────────────────────────────────────────
# device-metrics.json is kept through Prompt 21; all others are the current set.
$dashboardFiles = Get-ChildItem -Path $dashboardsDir -Filter "*.json" | Sort-Object Name

# ── Generate the ConfigMap data: section ─────────────────────────────────────
$lines = [System.Collections.Generic.List[string]]::new()

$lines.Add("  datasource.yml: |")
foreach ($line in ($k8sDatasource -split "`n")) {
    $lines.Add("    $line")
}

$lines.Add("  dashboard.yml: |")
foreach ($line in ($dashboardYamlContent -replace "`r`n","`n" -split "`n")) {
    $lines.Add("    $line")
}

foreach ($f in $dashboardFiles) {
    $jsonContent = Get-Content -Raw -Encoding UTF8 $f.FullName
    # Validate JSON
    try {
        $null = $jsonContent | ConvertFrom-Json
    } catch {
        Write-Error "Invalid JSON in $($f.Name): $_"
        exit 1
    }
    $lines.Add("  $($f.Name): |")
    foreach ($line in ($jsonContent -replace "`r`n","`n" -split "`n")) {
        $lines.Add("    $line")
    }
}

$generatedData = $lines -join "`n"

# ── Read the current configmap.yaml ───────────────────────────────────────────
$currentContent = Get-Content -Raw -Encoding UTF8 $ConfigMapPath

# ── Find the grafana-provisioning ConfigMap data section boundaries ────────────
# The section starts after "name: grafana-provisioning" and "data:" and ends at
# the next "---" separator or end of file.
$startMarker = "  name: grafana-provisioning"
$dataMarker = "^data:"
$endMarker = "^---"

$currentLines = $currentContent -replace "`r`n", "`n" -split "`n"
$inGrafanaConfigMap = $false
$dataStart = -1
$dataEnd = -1

for ($i = 0; $i -lt $currentLines.Count; $i++) {
    if ($currentLines[$i] -match [regex]::Escape($startMarker)) {
        $inGrafanaConfigMap = $true
    }
    if ($inGrafanaConfigMap -and $currentLines[$i] -match $dataMarker) {
        $dataStart = $i
    }
    if ($dataStart -ge 0 -and $i -gt $dataStart -and $currentLines[$i] -match $endMarker) {
        $dataEnd = $i
        break
    }
}

if ($dataStart -lt 0) {
    Write-Error "Could not find 'data:' section in grafana-provisioning ConfigMap"
    exit 1
}

# ── Build the replacement section ─────────────────────────────────────────────
$newSection = "data:`n$generatedData"

# Reconstruct the file
if ($dataEnd -gt 0) {
    $before = ($currentLines[0..($dataStart - 1)] -join "`n")
    $after  = ($currentLines[$dataEnd..($currentLines.Count - 1)] -join "`n")
    $newContent = "$before`n$newSection`n$after"
} else {
    $before = ($currentLines[0..($dataStart - 1)] -join "`n")
    $newContent = "$before`n$newSection`n"
}

# ── Check mode ────────────────────────────────────────────────────────────────
if ($Check) {
    if ($newContent -ne ($currentContent -replace "`r`n", "`n")) {
        Write-Host "DRIFT DETECTED: k8s/configmap.yaml grafana-provisioning section is out of sync."
        Write-Host "Run: scripts/generate-k8s-configmap.ps1"
        exit 1
    }
    Write-Host "OK: k8s/configmap.yaml grafana-provisioning section matches sources."
    exit 0
}

# ── Write the updated file (UTF-8 without BOM) ───────────────────────────────
$utf8NoBom = New-Object System.Text.UTF8Encoding $false
[System.IO.File]::WriteAllText($ConfigMapPath, $newContent, $utf8NoBom)
Write-Host "Updated: $ConfigMapPath"
Write-Host "Embedded $($dashboardFiles.Count) dashboard(s): $($dashboardFiles.Name -join ', ')"
