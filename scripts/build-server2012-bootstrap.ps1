# Pingo Server 2012/2012 R2 Bootstrap Bundle Build Script
#
# Assembles pingo-server2012-bootstrap-<ver>-windows-amd64.zip/.tar:
# everything needed to take a bare Windows Server 2012 or 2012 R2 box (no
# Hyper-V role, no VM) to a running Pingo-on-minikube deployment that
# survives reboots with zero interactive login -- a real Ubuntu Hyper-V VM
# with real Docker Engine, seeded via cloud-init, since that OS generation
# predates WSL entirely (see scripts/build-server-bootstrap.ps1's own
# comment for the WSL2 case) and Docker Desktop refuses to install on any
# Server SKU at all.
#
# Parallel to build-server-bootstrap.ps1, not a replacement -- that one
# targets Server 2022+ via WSL2; this one targets Server 2012/2012 R2 (and
# anything newer too, incidentally) via Hyper-V. Reuses the SAME Docker
# Engine .deb packages already pinned for the WSL2 bundle (same Ubuntu
# 22.04/jammy target either way) and the same Linux k8s add-on tar.
#
# Prerequisites: scripts/fetch-third-party.ps1 has been run (Ubuntu cloud
# image + Docker Engine .deb packages cached), scripts/build-k8s-addon.ps1
# has produced pingo-k8s-addon-<ver>-linux-amd64.tar in dist/ already, and
# Docker is running on THIS (build) machine -- used to convert the Ubuntu
# cloud image from qcow2 to VHD via a throwaway container (qemu-img isn't a
# native Windows tool). The target Server 2012/2012 R2 box itself never
# needs Docker Desktop or WSL2 for anything.

param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$OutputDir = "dist",
    [int]$DiskGB = 20
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$CacheDir = Join-Path $RootDir "third_party\cache"
$BuildDir = Join-Path $RootDir "build\server2012-bootstrap"
$DistDir = Join-Path $RootDir $OutputDir

$manifest = Get-Content -Raw -Path (Join-Path $RootDir "third_party\manifest.json") | ConvertFrom-Json
$srv2012 = $manifest.windowsServer2012
$dockerEngine = $manifest.windowsServer.dockerEngine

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

Write-Host "=== Pingo Server 2012/2012 R2 Bootstrap Bundle Build ($Version) ===" -ForegroundColor Cyan

if (Test-Path $BuildDir) { Remove-Item -Recurse -Force $BuildDir }
New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
New-Item -ItemType Directory -Path $DistDir -Force | Out-Null

# --- Step 1: verify cloud image + Docker Engine .deb artifacts ------------------
Write-Host "`n[1/7] Verifying Ubuntu cloud image + Docker Engine packages..." -ForegroundColor Yellow
$cloudImagePath = Get-CachedPath $srv2012.hyperVCloudImage
$debPaths = @()
foreach ($prop in $dockerEngine.PSObject.Properties) {
    if ($prop.Name -eq "_comment" -or $prop.Name -eq "version") { continue }
    $debPaths += Get-CachedPath $prop.Value
}
Write-Host "  -> verified against manifest.json ($($debPaths.Count) .deb packages)" -ForegroundColor Green

# --- Step 2: find the Linux k8s add-on -------------------------------------------
Write-Host "`n[2/7] Locating Linux k8s add-on..." -ForegroundColor Yellow
$addonTar = Join-Path $DistDir "pingo-k8s-addon-$Version-linux-amd64.tar"
if (-not (Test-Path $addonTar)) {
    throw "Missing $addonTar -- run scripts/build-k8s-addon.ps1 -Version $Version first"
}
Write-Host "  -> found $addonTar" -ForegroundColor Green

# --- Step 3: build pinger-setup (Linux) fresh ------------------------------------
Write-Host "`n[3/7] Building pinger-setup (linux/amd64)..." -ForegroundColor Yellow
$ldflags = "-s -w -X main.version=$Version"
Push-Location (Join-Path $RootDir "installer")
try {
    $env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    go build -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "pinger-setup") .
    if ($LASTEXITCODE -ne 0) { throw "go build pinger-setup (linux) failed" }
} finally {
    Pop-Location
    Remove-Item Env:\GOOS, Env:\GOARCH, Env:\CGO_ENABLED -ErrorAction SilentlyContinue
}
Write-Host "  -> built" -ForegroundColor Green

# --- Step 4: convert the cloud image qcow2 -> VHD, resized -----------------------
# qemu-img isn't a native Windows tool, so this runs inside a throwaway
# Ubuntu container (needs Docker on this build machine). Resize happens on
# the qcow2 BEFORE conversion, not on the VHD after: confirmed by direct
# testing that this order produces a VHD whose partition table and
# cloud-init config survive intact, and avoids any question of whether
# resizing an already-VHD-formatted file handles the format's CHS-geometry
# footer correctly.
Write-Host "`n[4/7] Converting Ubuntu cloud image (qcow2 -> VHD, resized to ${DiskGB}GB)..." -ForegroundColor Yellow
$vhdOutDir = Join-Path $BuildDir "vhd-build"
New-Item -ItemType Directory -Path $vhdOutDir -Force | Out-Null
Copy-Item $cloudImagePath (Join-Path $vhdOutDir "base.qcow2")

docker run --rm -v "${vhdOutDir}:/out" ubuntu:22.04 bash -c "apt-get update -qq >/dev/null 2>&1 && apt-get install -y -qq qemu-utils >/dev/null 2>&1 && qemu-img resize /out/base.qcow2 ${DiskGB}G && qemu-img convert -f qcow2 -O vpc -o subformat=dynamic /out/base.qcow2 /out/ubuntu-22.04-hyperv.vhd"
if ($LASTEXITCODE -ne 0) { throw "qcow2 -> VHD conversion failed" }
$vhdOut = Join-Path $vhdOutDir "ubuntu-22.04-hyperv.vhd"
if (-not (Test-Path $vhdOut)) { throw "Expected VHD not produced: $vhdOut" }
Write-Host "  -> converted ($('{0:N0}' -f ((Get-Item $vhdOut).Length / 1MB)) MB on disk)" -ForegroundColor Green

# --- Step 5: build the cloud-init seed disc ---------------------------------------
Write-Host "`n[5/7] Building the cloud-init seed disc..." -ForegroundColor Yellow
$seedStaging = Join-Path $BuildDir "seed-staging"
New-Item -ItemType Directory -Path (Join-Path $seedStaging "docker-engine-debs") -Force | Out-Null
foreach ($p in $debPaths) { Copy-Item $p (Join-Path $seedStaging "docker-engine-debs") }
Copy-Item (Join-Path $BuildDir "pinger-setup") $seedStaging
# Fixed, ISO9660-safe name -- NOT the original versioned filename. Confirmed
# by reproduction that buildtools/mkcidata's ISO9660 writer sanitizes
# filenames for strict format compliance (dots -> underscores, names
# truncated), so deploy/cloud-init/user-data.yaml's `tar xf` step references
# this exact fixed name rather than trying to reconstruct whatever mangling
# the original would have produced.
Copy-Item $addonTar (Join-Path $seedStaging "k8s-addon.tar")

$mkcidataDir = Join-Path $RootDir "buildtools\mkcidata"
$seedIso = Join-Path $BuildDir "seed.iso"
Push-Location $mkcidataDir
try {
    go build -o mkcidata.exe .
    if ($LASTEXITCODE -ne 0) { throw "go build mkcidata failed" }
    & (Join-Path $mkcidataDir "mkcidata.exe") `
        -userdata (Join-Path $RootDir "deploy\cloud-init\user-data.yaml") `
        -metadata (Join-Path $RootDir "deploy\cloud-init\meta-data.yaml") `
        -extra $seedStaging -out $seedIso
    if ($LASTEXITCODE -ne 0) { throw "mkcidata failed" }
} finally {
    Remove-Item (Join-Path $mkcidataDir "mkcidata.exe") -ErrorAction SilentlyContinue
    Pop-Location
}
Write-Host "  -> seed.iso built" -ForegroundColor Green

# --- Step 6: assemble the bundle tree ---------------------------------------------
Write-Host "`n[6/7] Assembling bundle tree..." -ForegroundColor Yellow
$payload = Join-Path $BuildDir "payload"
New-Item -ItemType Directory -Path $payload -Force | Out-Null
Move-Item $vhdOut (Join-Path $payload "ubuntu-22.04-hyperv.vhd")
Move-Item $seedIso (Join-Path $payload "seed.iso")

Copy-Item (Join-Path $RootDir "scripts\bootstrap-server2012.ps1") (Join-Path $BuildDir "bootstrap-server2012.ps1")
Copy-Item (Join-Path $RootDir "docs\windows-server2012-deployment.md") (Join-Path $BuildDir "README-SERVER2012-BOOTSTRAP.md")
# The VHD and seed.iso were moved (not copied) into payload/ above, but
# vhd-build/, seed-staging/, and the top-level pinger-setup binary built in
# Step 3 (copied into seed-staging, but never removed from $BuildDir's own
# root) all remain as leftovers -- remove them explicitly rather than
# relying on the archive step to only pick up the intended files. Confirmed
# by reproduction this is a real, not theoretical, gap: without this, the
# stray top-level pinger-setup ends up ONLY in the .zip (dirzip walks
# $BuildDir recursively) and NOT in the .tar (built from an explicit file
# list) -- the two archives silently ending up with different contents.
Remove-Item -Recurse -Force (Join-Path $BuildDir "vhd-build"), (Join-Path $BuildDir "seed-staging"), (Join-Path $BuildDir "pinger-setup") -ErrorAction SilentlyContinue
Write-Host "  -> assembled" -ForegroundColor Green

# --- Step 7: archives + checksums --------------------------------------------------
Write-Host "`n[7/7] Creating archives..." -ForegroundColor Yellow
# .tar via Windows' own bsdtar (tar.exe): same reasoning as
# build-server-bootstrap.ps1 -- PowerShell's Compress-Archive fails outright
# on large payloads like this one ("Stream was too long", a real .NET
# ZipArchive limitation).
#
# .zip via buildtools/dirzip (Go's archive/zip), NOT bsdtar's own zip
# writer: confirmed by reproduction (using the Shell.Application COM
# NameSpace API Explorer itself uses internally) that a bsdtar-written zip
# of the pingo-server-bootstrap payload was byte-valid but showed as
# completely empty in Explorer's own double-click view. dirzip is a
# from-scratch, independent implementation with no equivalent
# incompatibility -- same fix, reused as-is.
$tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
$outTar = Join-Path $DistDir "pingo-server2012-bootstrap-$Version-windows-amd64.tar"
$outZip = Join-Path $DistDir "pingo-server2012-bootstrap-$Version-windows-amd64.zip"
if (Test-Path $outTar) { Remove-Item $outTar -Force }
if (Test-Path $outZip) { Remove-Item $outZip -Force }
Push-Location $BuildDir
try {
    & $tarExe cf $outTar payload bootstrap-server2012.ps1 README-SERVER2012-BOOTSTRAP.md
    if ($LASTEXITCODE -ne 0) { throw "tar failed for server2012-bootstrap .tar archive" }
} finally {
    Pop-Location
}

$dirzipDir = Join-Path $RootDir "buildtools\dirzip"
Push-Location $dirzipDir
try {
    go build -o dirzip.exe .
    if ($LASTEXITCODE -ne 0) { throw "go build dirzip failed" }
    & (Join-Path $dirzipDir "dirzip.exe") -src $BuildDir -out $outZip
    if ($LASTEXITCODE -ne 0) { throw "dirzip failed for server2012-bootstrap .zip archive" }
} finally {
    Remove-Item (Join-Path $dirzipDir "dirzip.exe") -ErrorAction SilentlyContinue
    Pop-Location
}

$sumsPath = Join-Path $DistDir "SHA256SUMS-server2012-bootstrap.txt"
$sumLines = @()
foreach ($f in @($outTar, $outZip)) {
    $hash = (Get-FileHash -Path $f -Algorithm SHA256).Hash.ToLower()
    $sumLines += "$hash  $(Split-Path -Leaf $f)"
}
# Plain LF, not Set-Content's default CRLF -- `sha256sum -c` on Linux/git-bash
# treats a trailing CR as part of the filename and fails every line, the
# same real gotcha build-server-bootstrap.ps1 hit and fixed the same way.
[System.IO.File]::WriteAllText($sumsPath, ($sumLines -join "`n") + "`n")

Write-Host "`nDone." -ForegroundColor Cyan
foreach ($f in @($outTar, $outZip)) {
    $size = "{0:N1} MB" -f ((Get-Item $f).Length / 1MB)
    Write-Host "  $(Split-Path -Leaf $f) ($size)"
}
Write-Host "  $(Split-Path -Leaf $sumsPath):"
$sumLines | ForEach-Object { Write-Host "    $_" }
