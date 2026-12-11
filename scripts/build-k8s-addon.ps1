# Pingo k8s/minikube Add-on Build Script (docs/offline-installer-plan.md Part H/I)
#
# Produces pingo-k8s-addon-<ver>-<os>.tar: minikube + kubectl binaries, a
# pre-seeded minikube cache (kicbase image + k8s preload tarball, so the
# target machine's `minikube start` needs zero registry/network access),
# the four container images this deploy needs (docker-saved as tars), and
# the k8s/*.yaml manifests. Ships separately from the main offline bundle
# (scripts/build-bundle.ps1) since it's a large (~2.5-3 GB), admin-only,
# optional add-on -- most installs never need it.
#
# Prerequisites: Docker Desktop (or another local Docker daemon) running on
# this connected build machine.

param(
    [string]$Version = "dev",
    [string]$OutputDir = "dist"
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$CacheDir = Join-Path $RootDir "third_party\cache"
$BuildDir = Join-Path $RootDir "build\k8s-addon"
$DistDir = Join-Path $RootDir $OutputDir

$manifest = Get-Content -Raw -Path (Join-Path $RootDir "third_party\manifest.json") | ConvertFrom-Json
$k8s = $manifest.k8s

function Get-CacheFileName([string]$Url) {
    return [System.Uri]::new($Url).Segments[-1]
}
function Get-CachedPath([string]$Url) {
    $path = Join-Path $CacheDir (Get-CacheFileName $Url)
    if (-not (Test-Path $path)) {
        throw "Expected cached artifact not found: $path (run scripts/fetch-third-party.ps1 first)"
    }
    return $path
}

Write-Host "=== Pingo k8s Add-on Build ($Version) ===" -ForegroundColor Cyan

if (Test-Path $BuildDir) { Remove-Item -Recurse -Force $BuildDir }
New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
New-Item -ItemType Directory -Path $DistDir -Force | Out-Null

# --- Step 1: minikube + kubectl (both OSes) -----------------------------------
Write-Host "`n[1/6] Fetching minikube + kubectl..." -ForegroundColor Yellow
foreach ($os in @("windows", "linux")) {
    $mkPath = Get-CachedPath $k8s.minikube.$os.url
    $expected = $k8s.minikube.$os.sha256
    $actual = (Get-FileHash -Path $mkPath -Algorithm SHA256).Hash.ToLower()
    if ($actual -ne $expected) { throw "minikube ($os) checksum mismatch" }

    $kcPath = Get-CachedPath $k8s.kubectl.$os.url
    $expected = $k8s.kubectl.$os.sha256
    $actual = (Get-FileHash -Path $kcPath -Algorithm SHA256).Hash.ToLower()
    if ($actual -ne $expected) { throw "kubectl ($os) checksum mismatch" }
}
Write-Host "  -> verified" -ForegroundColor Green

# --- Step 2: harvest kicbase + k8s preload tarball into an isolated cache ----
Write-Host "`n[2/6] Harvesting minikube cache (kicbase + k8s $($k8s.kubernetesVersion) preload)..." -ForegroundColor Yellow
$harvestHome = Join-Path $CacheDir "minikube_home_harvest"
$kicPath = Join-Path $harvestHome ".minikube\cache\kic\amd64\$($k8s.kicbase.filename)"
$preloadPath = Join-Path $harvestHome ".minikube\cache\preloaded-tarball\$($k8s.preloadTarball.filename)"

if (-not (Test-Path $kicPath) -or -not (Test-Path $preloadPath)) {
    $env:MINIKUBE_HOME = $harvestHome
    & (Get-CachedPath $k8s.minikube.windows.url) start --download-only --driver=docker --kubernetes-version=$($k8s.kubernetesVersion)
    if ($LASTEXITCODE -ne 0) { throw "minikube --download-only failed" }
    Remove-Item Env:\MINIKUBE_HOME
} else {
    Write-Host "  already harvested, skipping" -ForegroundColor Gray
}

$kicHash = (Get-FileHash -Path $kicPath -Algorithm SHA256).Hash.ToLower()
if ($kicHash -ne $k8s.kicbase.sha256) { throw "kicbase checksum mismatch (got $kicHash, want $($k8s.kicbase.sha256))" }
$preloadHash = (Get-FileHash -Path $preloadPath -Algorithm SHA256).Hash.ToLower()
if ($preloadHash -ne $k8s.preloadTarball.sha256) { throw "preload tarball checksum mismatch" }
Write-Host "  -> verified against manifest.json" -ForegroundColor Green

# --- Step 3: build/pull the four container images ----------------------------
Write-Host "`n[3/6] Building/pulling container images..." -ForegroundColor Yellow
Push-Location $RootDir
try {
    docker build -t pingo/pinger:latest -f Dockerfile . | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "docker build pingo/pinger failed" }
} finally { Pop-Location }
docker pull $k8s.images.postgres.tag | Out-Null
if ($LASTEXITCODE -ne 0) { throw "docker pull postgres failed" }
docker pull $k8s.images.prometheus.tag | Out-Null
if ($LASTEXITCODE -ne 0) { throw "docker pull prometheus failed" }
docker pull $k8s.images.grafana.tag | Out-Null
if ($LASTEXITCODE -ne 0) { throw "docker pull grafana failed" }
Write-Host "  -> all four images ready" -ForegroundColor Green

# --- Step 4: assemble per-OS add-on trees -------------------------------------
Write-Host "`n[4/6] Assembling add-on trees..." -ForegroundColor Yellow

function New-AddonTree([string]$Os) {
    $root = Join-Path $BuildDir $Os
    New-Item -ItemType Directory -Path (Join-Path $root "minikube-cache\kic\amd64") -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $root "minikube-cache\preloaded-tarball") -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $root "images") -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $root "manifests") -Force | Out-Null
    return $root
}

foreach ($os in @("windows", "linux")) {
    $root = New-AddonTree $os
    $exeSuffix = if ($os -eq "windows") { ".exe" } else { "" }

    Copy-Item (Get-CachedPath $k8s.minikube.$os.url) (Join-Path $root "minikube$exeSuffix")
    Copy-Item (Get-CachedPath $k8s.kubectl.$os.url) (Join-Path $root "kubectl$exeSuffix")
    Copy-Item $kicPath (Join-Path $root "minikube-cache\kic\amd64\$($k8s.kicbase.filename)")
    Copy-Item $preloadPath (Join-Path $root "minikube-cache\preloaded-tarball\$($k8s.preloadTarball.filename)")

    Copy-Item (Join-Path $RootDir "k8s\namespace.yaml") (Join-Path $root "manifests\namespace.yaml")
    Copy-Item (Join-Path $RootDir "k8s\configmap.yaml") (Join-Path $root "manifests\configmap.yaml")
    Copy-Item (Join-Path $RootDir "k8s\postgres.yaml") (Join-Path $root "manifests\postgres.yaml")
    Copy-Item (Join-Path $RootDir "k8s\backend.yaml") (Join-Path $root "manifests\backend.yaml")
    Copy-Item (Join-Path $RootDir "k8s\prometheus.yaml") (Join-Path $root "manifests\prometheus.yaml")
    Copy-Item (Join-Path $RootDir "k8s\grafana.yaml") (Join-Path $root "manifests\grafana.yaml")
    Copy-Item (Join-Path $RootDir "k8s\volstat.yaml") (Join-Path $root "manifests\volstat.yaml")
}
Write-Host "  -> trees assembled (images saved next, shared across both OS trees)" -ForegroundColor Green

# --- Step 5: docker save the four images (once, copied into both trees) ------
Write-Host "`n[5/6] Saving container images..." -ForegroundColor Yellow
$imagesTmp = Join-Path $BuildDir "images-shared"
New-Item -ItemType Directory -Path $imagesTmp -Force | Out-Null

docker save pingo/pinger:latest -o (Join-Path $imagesTmp "pingo-pinger-latest.tar")
if ($LASTEXITCODE -ne 0) { throw "docker save pingo/pinger failed" }
docker save $k8s.images.postgres.tag -o (Join-Path $imagesTmp "postgres-16.tar")
if ($LASTEXITCODE -ne 0) { throw "docker save postgres failed" }
docker save $k8s.images.prometheus.tag -o (Join-Path $imagesTmp "prom-prometheus.tar")
if ($LASTEXITCODE -ne 0) { throw "docker save prometheus failed" }
docker save $k8s.images.grafana.tag -o (Join-Path $imagesTmp "grafana-grafana.tar")
if ($LASTEXITCODE -ne 0) { throw "docker save grafana failed" }

foreach ($os in @("windows", "linux")) {
    Copy-Item (Join-Path $imagesTmp "*.tar") (Join-Path $BuildDir "$os\images\")
}
Write-Host "  -> images saved and copied into both trees" -ForegroundColor Green

# --- Step 6: archive -----------------------------------------------------------
Write-Host "`n[6/6] Creating archives..." -ForegroundColor Yellow
# Windows gets a .zip (native double-click extraction in Explorer, and
# Compress-Archive needs no external tar binary at all -- sidesteps the
# Git-for-Windows/MSYS-tar-vs-System32-tar PATH ambiguity build-bundle.ps1 hit).
# Linux keeps .tar since that's the native format there and this bundle's own
# manifests/binaries are Linux ELF anyway.
$winArchive = Join-Path $DistDir "pingo-k8s-addon-$Version-windows-amd64.zip"
Compress-Archive -Path (Join-Path $BuildDir "windows\*") -DestinationPath $winArchive -Force

# Built via a small Python helper (scripts/make-linux-tar.py), not tar.exe:
# this tree was assembled on an NTFS filesystem with Copy-Item, which has no
# concept of a Unix executable bit, so a plain `tar cf` here writes minikube/
# kubectl as mode 644 -- an unusable Linux bundle (fork/exec ... permission
# denied on first run, confirmed by an actual end-to-end deploy). The helper
# sets 755 on those two binaries explicitly while archiving.
$linArchive = Join-Path $DistDir "pingo-k8s-addon-$Version-linux-amd64.tar"
python (Join-Path $RootDir "scripts\make-linux-tar.py") (Join-Path $BuildDir "linux") $linArchive
if ($LASTEXITCODE -ne 0) { throw "make-linux-tar.py failed for linux addon" }

Write-Host "`nDone." -ForegroundColor Cyan
Get-ChildItem $DistDir -Filter "pingo-k8s-addon-*" | ForEach-Object {
    $size = "{0:N1} MB" -f ($_.Length / 1MB)
    Write-Host "  $($_.Name) ($size)"
}
