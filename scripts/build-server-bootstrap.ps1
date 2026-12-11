# Pingo Server Bootstrap Bundle Build Script
#
# Assembles pingo-server-bootstrap-<ver>-windows-amd64.tar: everything
# needed to take a completely bare Windows SERVER (no Docker, no WSL2, no
# Hyper-V features) to a running Pingo-on-minikube deployment that survives
# reboots with zero interactive login -- real Docker Engine inside a WSL2
# distro under systemd, not Docker Desktop (see scripts/bootstrap-server.ps1
# for why Docker Desktop doesn't work for this).
#
# Parallel to build-admin-bootstrap.ps1, not a replacement -- that one
# targets client-SKU VMs via Docker Desktop; this one targets Server SKUs.
# Ships the LINUX build of pinger-setup and the LINUX k8s add-on tar (both
# run *inside* the WSL2 distro this bundle sets up), not the Windows ones.
#
# Prerequisites: scripts/fetch-third-party.ps1 has been run (WSL rootfs +
# Docker Engine .deb packages cached), and scripts/build-k8s-addon.ps1 has
# produced pingo-k8s-addon-<ver>-linux-amd64.tar in dist/ already.

param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$OutputDir = "dist"
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$CacheDir = Join-Path $RootDir "third_party\cache"
$BuildDir = Join-Path $RootDir "build\server-bootstrap"
$DistDir = Join-Path $RootDir $OutputDir

$manifest = Get-Content -Raw -Path (Join-Path $RootDir "third_party\manifest.json") | ConvertFrom-Json
$srv = $manifest.windowsServer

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

Write-Host "=== Pingo Server Bootstrap Bundle Build ($Version) ===" -ForegroundColor Cyan

if (Test-Path $BuildDir) { Remove-Item -Recurse -Force $BuildDir }
New-Item -ItemType Directory -Path $BuildDir -Force | Out-Null
New-Item -ItemType Directory -Path $DistDir -Force | Out-Null

# --- Step 1: verify WSL rootfs + Docker Engine .deb artifacts -------------------
Write-Host "`n[1/6] Verifying WSL2 rootfs + Docker Engine packages..." -ForegroundColor Yellow
$rootfsPath = Get-CachedPath $srv.wslRootfs
$debPaths = @()
foreach ($prop in $srv.dockerEngine.PSObject.Properties) {
    if ($prop.Name -eq "_comment" -or $prop.Name -eq "version") { continue }
    $debPaths += Get-CachedPath $prop.Value
}
Write-Host "  -> verified against manifest.json ($($debPaths.Count) .deb packages)" -ForegroundColor Green

# --- Step 2: find the Linux k8s add-on -------------------------------------------
Write-Host "`n[2/6] Locating Linux k8s add-on..." -ForegroundColor Yellow
$addonTar = Join-Path $DistDir "pingo-k8s-addon-$Version-linux-amd64.tar"
if (-not (Test-Path $addonTar)) {
    throw "Missing $addonTar -- run scripts/build-k8s-addon.ps1 -Version $Version first"
}
Write-Host "  -> found $addonTar" -ForegroundColor Green

# --- Step 3: build pinger-setup (Linux) fresh ------------------------------------
Write-Host "`n[3/6] Building pinger-setup (linux/amd64)..." -ForegroundColor Yellow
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

# --- Step 4: assemble the tree ----------------------------------------------------
Write-Host "`n[4/6] Assembling bundle tree..." -ForegroundColor Yellow
$payload = Join-Path $BuildDir "payload"
New-Item -ItemType Directory -Path (Join-Path $payload "wsl-rootfs") -Force | Out-Null
New-Item -ItemType Directory -Path (Join-Path $payload "docker-engine-debs") -Force | Out-Null

Copy-Item $rootfsPath (Join-Path $payload "wsl-rootfs")
foreach ($p in $debPaths) { Copy-Item $p (Join-Path $payload "docker-engine-debs") }
# Copied as-is, NOT extracted on the Windows side (unlike the client-SKU
# admin-bootstrap bundle's Windows k8s add-on): bootstrap-server.ps1
# extracts this natively inside the WSL2 distro via `tar`, which is what
# preserves the exec bit on minikube/kubectl -- NTFS Copy-Item has no
# concept of a Unix executable bit (the same reproduction-confirmed lesson
# scripts/build-k8s-addon.ps1's own make-linux-tar.py exists for).
Copy-Item $addonTar $payload
Copy-Item (Join-Path $BuildDir "pinger-setup") $payload

Copy-Item (Join-Path $RootDir "scripts\bootstrap-server.ps1") (Join-Path $BuildDir "bootstrap-server.ps1")
Copy-Item (Join-Path $RootDir "docs\windows-server-deployment.md") (Join-Path $BuildDir "README-SERVER-BOOTSTRAP.md")
Write-Host "  -> assembled" -ForegroundColor Green

# --- Step 5: archives + checksums ---------------------------------------------------
Write-Host "`n[5/6] Creating archives..." -ForegroundColor Yellow
# .tar via Windows' own bsdtar (tar.exe), not PowerShell's Compress-Archive:
# confirmed by reproduction that Compress-Archive fails outright with
# "Stream was too long" on this payload -- a real, documented limitation of
# the .NET ZipArchive implementation Windows PowerShell 5.1's
# Compress-Archive is built on, triggered by the k8s add-on tar's single
# ~2.4 GB entry (well over its threshold). Same fix already used for the
# Linux offline bundle in scripts/build-bundle.ps1. Invoke System32's
# tar.exe explicitly, not whatever "tar" resolves to on PATH -- a
# Git-for-Windows/MSYS tar ahead of it in PATH misparses a "C:\..."
# destination as a "host:path" remote-tar target (the exact issue
# build-bundle.ps1's own linux-archive step already works around the same
# way).
#
# .zip via buildtools/dirzip (Go's archive/zip), NOT `tar.exe -a --options
# zip:...`: bsdtar CAN write a byte-valid zip for this payload (.NET's own
# ZipArchive and Python's zipfile both read it back correctly), but
# confirmed by reproduction -- using the exact Shell.Application COM
# NameSpace API Explorer itself uses internally, not just eyeballing it --
# that Windows Explorer's own "Compressed (zipped) Folder" double-click
# view shows it as completely empty. Go's archive/zip is a from-scratch,
# independent implementation with no equivalent incompatibility: rebuilt
# with it and re-verified the SAME way (Shell.Application sees all top-level
# entries and browses into payload/ correctly, plus a full Expand-Archive
# extraction byte-matches the source tree). Both formats are Store/no
# compression -- the payload is already almost entirely compressed data
# (the WSL rootfs .tar.xz, the .deb packages, the k8s add-on's own
# docker-saved image layers), so compressing it again buys negligible size
# for real CPU time.
$tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
$outTar = Join-Path $DistDir "pingo-server-bootstrap-$Version-windows-amd64.tar"
$outZip = Join-Path $DistDir "pingo-server-bootstrap-$Version-windows-amd64.zip"
if (Test-Path $outTar) { Remove-Item $outTar -Force }
if (Test-Path $outZip) { Remove-Item $outZip -Force }
Push-Location $BuildDir
try {
    & $tarExe cf $outTar .
    if ($LASTEXITCODE -ne 0) { throw "tar failed for server-bootstrap .tar archive" }
} finally {
    Pop-Location
}

$dirzipDir = Join-Path $RootDir "buildtools\dirzip"
Push-Location $dirzipDir
try {
    go build -o dirzip.exe .
    if ($LASTEXITCODE -ne 0) { throw "go build dirzip failed" }
    & (Join-Path $dirzipDir "dirzip.exe") -src $BuildDir -out $outZip
    if ($LASTEXITCODE -ne 0) { throw "dirzip failed for server-bootstrap .zip archive" }
} finally {
    Remove-Item (Join-Path $dirzipDir "dirzip.exe") -ErrorAction SilentlyContinue
    Pop-Location
}

$sumsPath = Join-Path $DistDir "SHA256SUMS-server-bootstrap.txt"
$sumLines = @()
foreach ($f in @($outTar, $outZip)) {
    $hash = (Get-FileHash -Path $f -Algorithm SHA256).Hash.ToLower()
    $sumLines += "$hash  $(Split-Path -Leaf $f)"
}
# Plain LF, not Set-Content's default CRLF: `sha256sum -c` on Linux/git-bash
# treats a trailing CR as part of the filename and fails every line -- same
# fix build-bundle.ps1 already applies to its own SHA256SUMS for the exact
# same reason.
[System.IO.File]::WriteAllText($sumsPath, ($sumLines -join "`n") + "`n")

Write-Host "`n[6/6] Done." -ForegroundColor Cyan
foreach ($f in @($outTar, $outZip)) {
    $size = "{0:N1} MB" -f ((Get-Item $f).Length / 1MB)
    Write-Host "  $(Split-Path -Leaf $f) ($size)"
}
Write-Host "  $(Split-Path -Leaf $sumsPath):"
$sumLines | ForEach-Object { Write-Host "    $_" }
