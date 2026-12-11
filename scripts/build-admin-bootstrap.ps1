# Pingo Admin Bootstrap Bundle Build Script
#
# Assembles pingo-admin-bootstrap-<ver>-windows-amd64.zip: everything needed
# to take a completely bare Windows Enterprise VM (no Docker, no WSL2, no
# Hyper-V features, nothing) to a running Pingo-on-minikube deployment, with
# admin rights used exactly once (scripts/bootstrap-admin-vm.ps1) and every
# subsequent operation running as a regular standard user.
#
# Fills the one prerequisite docs/offline-installer-plan.md deliberately left
# unbundled (Part C: "Docker itself is not bundled... admin-only project").
# Ships separately from both the base offline bundle (build-bundle.ps1) and
# the plain k8s add-on (build-k8s-addon.ps1) since it's Windows-only, larger
# again (~2.2 GB: k8s add-on's ~1.2 GB + Docker Desktop's ~0.6 GB + kernel
# update), and only needed for the from-scratch-VM scenario.
#
# Prerequisites: scripts/fetch-third-party.ps1 has been run (Docker Desktop
# installer + WSL2 kernel update cached), and scripts/build-k8s-addon.ps1 has
# produced pingo-k8s-addon-<ver>-windows-amd64.zip in dist/ already.

param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$OutputDir = "dist"
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$CacheDir = Join-Path $RootDir "third_party\cache"
$BuildDir = Join-Path $RootDir "build\admin-bootstrap"
$DistDir = Join-Path $RootDir $OutputDir

$manifest = Get-Content -Raw -Path (Join-Path $RootDir "third_party\manifest.json") | ConvertFrom-Json
$docker = $manifest.docker

function Get-CachedPath($artifact) {
    $fileName = [System.Uri]::UnescapeDataString([System.Uri]::new($artifact.url).Segments[-1])
    $path = Join-Path $CacheDir $fileName
    if (-not (Test-Path $path)) {
        throw "Expected cached artifact not found: $path (run scripts/fetch-third-party.ps1 first)"
    }
    $actual = (Get-FileHash -Path $path -Algorithm SHA256).Hash.ToLower()
    if ($actual -ne $artifact.sha256.ToLower()) {
        throw "$fileName checksum mismatch (expected $($artifact.sha256), got $actual)"
    }
    return $path
}

Write-Host "=== Pingo Admin Bootstrap Bundle Build ($Version) ===" -ForegroundColor Cyan

if (Test-Path $BuildDir) { Remove-Item -Recurse -Force $BuildDir }
New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
New-Item -ItemType Directory -Path $DistDir -Force | Out-Null

# --- Step 1: verify Docker/WSL2 artifacts --------------------------------------
Write-Host "`n[1/5] Verifying Docker Desktop + WSL2 kernel update..." -ForegroundColor Yellow
$dockerInstallerPath = Get-CachedPath $docker.desktopWindows
$wslMsiPath = Get-CachedPath $docker.wslKernelUpdate
Write-Host "  -> verified against manifest.json" -ForegroundColor Green

# --- Step 2: find the k8s add-on -----------------------------------------------
Write-Host "`n[2/5] Locating k8s add-on..." -ForegroundColor Yellow
$addonZip = Join-Path $DistDir "pingo-k8s-addon-$Version-windows-amd64.zip"
if (-not (Test-Path $addonZip)) {
    throw "Missing $addonZip -- run scripts/build-k8s-addon.ps1 -Version $Version first"
}
Write-Host "  -> found $addonZip" -ForegroundColor Green

# --- Step 3: build pinger-setup.exe fresh --------------------------------------
Write-Host "`n[3/5] Building pinger-setup.exe..." -ForegroundColor Yellow
$ldflags = "-s -w -X main.version=$Version"
Push-Location (Join-Path $RootDir "installer")
try {
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "pinger-setup.exe") .
    if ($LASTEXITCODE -ne 0) { throw "go build pinger-setup.exe failed" }
} finally {
    Pop-Location
    Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
}
Write-Host "  -> built" -ForegroundColor Green

# --- Step 4: assemble the tree --------------------------------------------------
Write-Host "`n[4/5] Assembling bundle tree..." -ForegroundColor Yellow
$payload = Join-Path $BuildDir "payload"
New-Item -ItemType Directory -Path $payload -Force | Out-Null

Copy-Item $dockerInstallerPath (Join-Path $payload "Docker Desktop Installer.exe")
Copy-Item $wslMsiPath (Join-Path $payload "wsl_update_x64.msi")
Copy-Item (Join-Path $BuildDir "pinger-setup.exe") (Join-Path $payload "pinger-setup.exe")
Copy-Item (Join-Path $RootDir "scripts\wait-and-deploy.ps1") (Join-Path $payload "wait-and-deploy.ps1")

Expand-Archive -Path $addonZip -DestinationPath (Join-Path $payload "k8s-addon") -Force

Copy-Item (Join-Path $RootDir "scripts\bootstrap-admin-vm.ps1") (Join-Path $BuildDir "bootstrap-admin-vm.ps1")
Copy-Item (Join-Path $RootDir "docs\offline-installer-admin-bootstrap.md") (Join-Path $BuildDir "README-ADMIN-BOOTSTRAP.md")
Write-Host "  -> assembled" -ForegroundColor Green

# --- Step 5: archive + checksums -------------------------------------------------
Write-Host "`n[5/5] Creating archive..." -ForegroundColor Yellow
$outZip = Join-Path $DistDir "pingo-admin-bootstrap-$Version-windows-amd64.zip"
if (Test-Path $outZip) { Remove-Item $outZip -Force }
# NoCompression, not the Compress-Archive default (Optimal): the payload is
# ~2.2 GB and almost entirely already-compressed binaries (Docker installer,
# the k8s add-on's own zip contents) -- DEFLATE-ing it again buys negligible
# size and burns a CPU core for real time. Confirmed by reproduction: this
# pegged the dev machine hard enough to draw a direct complaint mid-build.
Compress-Archive -Path (Join-Path $BuildDir "*") -DestinationPath $outZip -CompressionLevel NoCompression -Force

$hash = (Get-FileHash -Path $outZip -Algorithm SHA256).Hash.ToLower()
$sumsPath = Join-Path $DistDir "SHA256SUMS-admin-bootstrap.txt"
"$hash  $(Split-Path -Leaf $outZip)" | Set-Content -Path $sumsPath

Write-Host "`nDone." -ForegroundColor Cyan
$size = "{0:N1} MB" -f ((Get-Item $outZip).Length / 1MB)
Write-Host "  $(Split-Path -Leaf $outZip) ($size)"
Write-Host "  $(Split-Path -Leaf $sumsPath): $hash"
