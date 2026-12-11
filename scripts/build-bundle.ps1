# Pingo Offline Installer - Bundle Build Pipeline
#
# docs/offline-installer-plan.md Part I. Produces two self-contained archives
# (Windows zip, Linux tar.gz) containing pinger-setup + a payload/ tree with
# the app, PostgreSQL, Prometheus, Grafana, and canonical config templates.
#
# This does NOT replace scripts/build.ps1 (the existing air-gap app-only
# bundle) - per the plan, that script stays until this pipeline reaches
# parity. It also does not run the Phase-2 "pinger-setup install --yes
# --defaults" smoke gate: pinger-setup is still a Phase-0/1 placeholder
# (installer/main.go), so that gate is a TODO until Phase 2 lands.

param(
    [string]$Version = "dev",
    [string]$OutputDir = "dist",
    [switch]$SkipFetch,       # skip scripts/fetch-third-party.ps1 (assume cache is already warm/verified)
    [switch]$SkipFrontend     # skip npm run build (assume frontend/dist is already current)
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$BackendDir = Join-Path $RootDir "backend"
$InstallerDir = Join-Path $RootDir "installer"
$FrontendDir = Join-Path $RootDir "frontend"
$CacheDir = Join-Path $RootDir "third_party\cache"
$BuildDir = Join-Path $RootDir "build"
$DistDir = Join-Path $RootDir $OutputDir

function Get-CacheFileName([string]$Url) {
    return [System.Uri]::new($Url).Segments[-1]
}

function Get-CachedPath([string]$Url) {
    $path = Join-Path $CacheDir (Get-CacheFileName $Url)
    if (-not (Test-Path $path)) {
        throw "Expected cached artifact not found: $path (run scripts/fetch-third-party.ps1 first, or drop -SkipFetch)"
    }
    return $path
}

Write-Host "=== Pingo Offline Installer Bundle Build ($Version) ===" -ForegroundColor Cyan

# --- Step 0: third-party cache ------------------------------------------------
if (-not $SkipFetch) {
    Write-Host "`n[0/7] Fetching third-party artifacts..." -ForegroundColor Yellow
    & (Join-Path $PSScriptRoot "fetch-third-party.ps1")
    if ($LASTEXITCODE -ne 0) { throw "fetch-third-party.ps1 failed" }
} else {
    Write-Host "`n[0/7] Skipping third-party fetch (-SkipFetch)" -ForegroundColor Gray
}

$manifest = Get-Content -Raw -Path (Join-Path $RootDir "third_party\manifest.json") | ConvertFrom-Json

# Clear contents rather than removing the directories themselves: if a shell
# elsewhere (e.g. a VS Code integrated terminal) has build/ or dist/ as its
# current working directory, Windows locks the directory entry itself even
# though nothing has a file open, and Remove-Item on the directory fails.
function Clear-DirContents([string]$Dir) {
    New-Item -ItemType Directory -Path $Dir -Force | Out-Null
    Get-ChildItem -Force -LiteralPath $Dir | Remove-Item -Recurse -Force
}
Clear-DirContents $BuildDir
Clear-DirContents $DistDir

# --- Step 1: backend build matrix ---------------------------------------------
Write-Host "`n[1/7] Building backend (windows/amd64, linux/amd64)..." -ForegroundColor Yellow
Push-Location $BackendDir
try {
    $env:CGO_ENABLED = "0"
    $ldflags = "-s -w -X main.version=$Version"

    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -mod=vendor -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "backend\windows-amd64\pinger.exe") ./cmd/pinger/
    if ($LASTEXITCODE -ne 0) { throw "backend build failed (windows/amd64)" }

    $env:GOOS = "linux"; $env:GOARCH = "amd64"
    go build -mod=vendor -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "backend\linux-amd64\pinger") ./cmd/pinger/
    if ($LASTEXITCODE -ne 0) { throw "backend build failed (linux/amd64)" }
} finally {
    Remove-Item Env:\GOOS, Env:\GOARCH, Env:\CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
Write-Host "  -> backend built for both OSes" -ForegroundColor Green

# --- Step 2: installer build matrix --------------------------------------------
Write-Host "`n[2/7] Building installer (windows/amd64, linux/amd64)..." -ForegroundColor Yellow
Push-Location $InstallerDir
try {
    $ldflags = "-s -w -X main.version=$Version"

    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "installer\windows-amd64\pinger-setup.exe") .
    if ($LASTEXITCODE -ne 0) { throw "installer build failed (windows/amd64)" }

    $env:GOOS = "linux"; $env:GOARCH = "amd64"
    go build -trimpath -ldflags $ldflags -o (Join-Path $BuildDir "installer\linux-amd64\pinger-setup") .
    if ($LASTEXITCODE -ne 0) { throw "installer build failed (linux/amd64)" }
} finally {
    Remove-Item Env:\GOOS, Env:\GOARCH -ErrorAction SilentlyContinue
    Pop-Location
}
Write-Host "  -> installer built for both OSes" -ForegroundColor Green

# --- Step 2b: installer GUI (Windows only) ------------------------------------
# Separate Go module (installer-gui/), deliberately: its GUI-toolkit dependency
# must never affect pinger-setup.exe's own build or dependency graph. No Linux
# build -- this exists purely as a double-click front end for people who don't
# want to open a terminal at all; Linux users installing an offline server
# bundle are assumed comfortable with a shell.
Write-Host "`n[2b/7] Building installer GUI (windows/amd64)..." -ForegroundColor Yellow
Push-Location (Join-Path $RootDir "installer-gui")
try {
    go build -trimpath -ldflags "-s -w -H=windowsgui" -o (Join-Path $BuildDir "installer\windows-amd64\Pingo Setup.exe") .
    if ($LASTEXITCODE -ne 0) { throw "installer GUI build failed (windows/amd64)" }
} finally {
    Pop-Location
}
Write-Host "  -> installer GUI built" -ForegroundColor Green

# --- Step 3: frontend (built once, serves both profiles per C4) --------------
if (-not $SkipFrontend) {
    Write-Host "`n[3/7] Building frontend (VITE_GRAFANA_BASE_URL=/grafana)..." -ForegroundColor Yellow
    Push-Location $FrontendDir
    try {
        $env:VITE_GRAFANA_BASE_URL = "/grafana"
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
    } finally {
        Remove-Item Env:\VITE_GRAFANA_BASE_URL -ErrorAction SilentlyContinue
        Pop-Location
    }
} else {
    Write-Host "`n[3/7] Skipping frontend build (-SkipFrontend)" -ForegroundColor Gray
}
if (-not (Test-Path (Join-Path $FrontendDir "dist"))) {
    throw "frontend/dist not found - build it first or drop -SkipFrontend"
}

# --- Step 4: assemble the Linux Postgres bundle via buildtools/pgbundle ------
Write-Host "`n[4/7] Assembling pgsql-linux-amd64.tar.gz (zonky + PGDG client tools)..." -ForegroundColor Yellow
$PgBundleDir = Join-Path $RootDir "buildtools\pgbundle"
Push-Location $PgBundleDir
try {
    go build -o pgbundle.exe .
    if ($LASTEXITCODE -ne 0) { throw "pgbundle build failed" }

    $pg = $manifest.postgres.linux
    $extraLibArgs = @()
    foreach ($lib in $pg.clientTools.extraLibs.PSObject.Properties) {
        if ($lib.Name -eq "_comment" -or -not $lib.Value.url) { continue }
        $rpmPath = Get-CachedPath $lib.Value.url
        $extraLibArgs += "-extra-lib"
        $extraLibArgs += "$rpmPath=$($lib.Value.cpioPrefix)"
    }

    $pgOut = Join-Path $BuildDir "pgsql-linux-amd64.tar.gz"
    & .\pgbundle.exe `
        -zonky-jar (Get-CachedPath $pg.zonky.url) `
        -zonky-inner $pg.zonky.innerEntry `
        -rpm-server (Get-CachedPath $pg.clientTools.server.url) `
        -rpm-libs (Get-CachedPath $pg.clientTools.libs.url) `
        -tool-prefix $pg.clientTools.server.cpioPrefix `
        -lib-prefix $pg.clientTools.libs.cpioPrefix `
        -tools "psql,pg_dump,pg_restore,pg_isready,pg_controldata" `
        -extra-tool-rpm "$(Get-CachedPath $pg.clientTools.serverTools.url)=$($pg.clientTools.serverTools.cpioPrefix)" `
        @extraLibArgs `
        -out $pgOut
    if ($LASTEXITCODE -ne 0) { throw "pgbundle failed" }
} finally {
    Pop-Location
}
Write-Host "  -> $pgOut" -ForegroundColor Green

# --- Step 5: assemble per-OS payload trees ------------------------------------
Write-Host "`n[5/7] Assembling payload trees..." -ForegroundColor Yellow

function New-PayloadTree([string]$Os) {
    $bundleRoot = Join-Path $BuildDir "bundle-$Os"
    $payload = Join-Path $bundleRoot "payload"
    New-Item -ItemType Directory -Path (Join-Path $payload "app\bin") -Force | Out-Null
    return @{ Root = $bundleRoot; Payload = $payload }
}

# Windows
$win = New-PayloadTree "windows-amd64"
Copy-Item (Join-Path $BuildDir "backend\windows-amd64\pinger.exe") (Join-Path $win.Payload "app\bin\pinger.exe")
Copy-Item -Recurse (Join-Path $FrontendDir "dist") (Join-Path $win.Payload "app\frontend-dist")
Copy-Item (Get-CachedPath $manifest.postgres.windows.url) (Join-Path $win.Payload "pgsql-windows-amd64.zip")
Copy-Item (Get-CachedPath $manifest.prometheus.windows.url) (Join-Path $win.Payload "prometheus-windows-amd64.zip")
Copy-Item (Get-CachedPath $manifest.grafana.windows.url) (Join-Path $win.Payload "grafana-windows-amd64.zip")
Copy-Item (Get-CachedPath $manifest.winsw.url) (Join-Path $win.Payload "winsw.exe")
Copy-Item -Recurse (Join-Path $RootDir "deploy\templates") (Join-Path $win.Payload "templates")
# Only the dashboard JSONs -- deploy/grafana-provisioning/dashboards/dashboard.yml
# is the compose-specific provisioning provider config; the installer renders
# its own native-mode equivalent from grafana-dashboards.yml.tmpl and would
# have it overwritten if that file were copied in here too.
New-Item -ItemType Directory -Path (Join-Path $win.Payload "templates\dashboards") -Force | Out-Null
Copy-Item (Join-Path $RootDir "deploy\grafana-provisioning\dashboards\*.json") (Join-Path $win.Payload "templates\dashboards")
New-Item -ItemType Directory -Path (Join-Path $win.Payload "templates\prometheus-rules") -Force | Out-Null
Copy-Item (Join-Path $RootDir "deploy\prometheus-rules\pingo-recording.yml") (Join-Path $win.Payload "templates\prometheus-rules\pingo-recording.yml")
Copy-Item (Join-Path $BuildDir "installer\windows-amd64\pinger-setup.exe") (Join-Path $win.Root "pinger-setup.exe")
Copy-Item (Join-Path $BuildDir "installer\windows-amd64\Pingo Setup.exe") (Join-Path $win.Root "Pingo Setup.exe")
Copy-Item (Join-Path $RootDir "installer-gui\Pingo Setup.exe.manifest") (Join-Path $win.Root "Pingo Setup.exe.manifest")

# Linux
$lin = New-PayloadTree "linux-amd64"
Copy-Item (Join-Path $BuildDir "backend\linux-amd64\pinger") (Join-Path $lin.Payload "app\bin\pinger")
Copy-Item -Recurse (Join-Path $FrontendDir "dist") (Join-Path $lin.Payload "app\frontend-dist")
Copy-Item (Join-Path $BuildDir "pgsql-linux-amd64.tar.gz") (Join-Path $lin.Payload "pgsql-linux-amd64.tar.gz")
Copy-Item (Get-CachedPath $manifest.prometheus.linux.url) (Join-Path $lin.Payload "prometheus-linux-amd64.tar.gz")
Copy-Item (Get-CachedPath $manifest.grafana.linux.url) (Join-Path $lin.Payload "grafana-linux-amd64.tar.gz")
Copy-Item -Recurse (Join-Path $RootDir "deploy\templates") (Join-Path $lin.Payload "templates")
New-Item -ItemType Directory -Path (Join-Path $lin.Payload "templates\dashboards") -Force | Out-Null
Copy-Item (Join-Path $RootDir "deploy\grafana-provisioning\dashboards\*.json") (Join-Path $lin.Payload "templates\dashboards")
New-Item -ItemType Directory -Path (Join-Path $lin.Payload "templates\prometheus-rules") -Force | Out-Null
Copy-Item (Join-Path $RootDir "deploy\prometheus-rules\pingo-recording.yml") (Join-Path $lin.Payload "templates\prometheus-rules\pingo-recording.yml")
Copy-Item (Join-Path $BuildDir "installer\linux-amd64\pinger-setup") (Join-Path $lin.Root "pinger-setup")

foreach ($b in @($win, $lin)) {
    Copy-Item (Join-Path $RootDir "README-OFFLINE.txt") (Join-Path $b.Root "README-OFFLINE.txt")
    Copy-Item (Join-Path $RootDir "README-OFFLINE-he.docx") (Join-Path $b.Root "README-OFFLINE-he.docx")

    $licensesDir = Join-Path $b.Root "LICENSES"
    New-Item -ItemType Directory -Path $licensesDir -Force | Out-Null
    Set-Content -Path (Join-Path $licensesDir "NOTICE.md") -Value "Third-party license aggregation is not yet implemented (tracked for Phase 1 completion). See third_party/manifest.json for the exact pinned artifacts and their upstream project pages."
}
Write-Host "  -> payload trees assembled under $BuildDir" -ForegroundColor Green

# --- Step 6: checksums + final archives ---------------------------------------
Write-Host "`n[6/7] Writing SHA256SUMS and creating archives..." -ForegroundColor Yellow

function Write-Sha256Sums([string]$BundleRoot) {
    # sha256sum -c on Linux treats a trailing CR as part of the filename and
    # fails every line, so this must be plain LF regardless of host OS -
    # Set-Content's default CRLF (Windows PowerShell 5.1) breaks the Linux
    # bundle's own SHA256SUMS.
    $sumsPath = Join-Path $BundleRoot "SHA256SUMS"
    $lines = @()
    Get-ChildItem -Recurse -File $BundleRoot | Where-Object { $_.Name -ne "SHA256SUMS" } | ForEach-Object {
        $rel = $_.FullName.Substring($BundleRoot.Length + 1) -replace '\\', '/'
        $hash = (Get-FileHash -Path $_.FullName -Algorithm SHA256).Hash.ToLower()
        $lines += "$hash  $rel"
    }
    [System.IO.File]::WriteAllText($sumsPath, ($lines -join "`n") + "`n")
}

function New-StreamingZip([string]$SourceDir, [string]$DestinationPath) {
    # Compress-Archive retains too much metadata in managed memory for the
    # offline payload. ZipArchive writes each entry directly to disk and uses
    # the ZIP format Windows Explorer and .NET consume natively.
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $destination = [System.IO.File]::Open($DestinationPath, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
    try {
        $archive = New-Object System.IO.Compression.ZipArchive($destination, [System.IO.Compression.ZipArchiveMode]::Create, $false)
        try {
            Get-ChildItem -LiteralPath $SourceDir -Recurse -Force -File | ForEach-Object {
                $relativePath = $_.FullName.Substring($SourceDir.Length + 1).Replace('\', '/')
                $entry = $archive.CreateEntry($relativePath, [System.IO.Compression.CompressionLevel]::Optimal)
                $input = [System.IO.File]::OpenRead($_.FullName)
                $output = $entry.Open()
                try {
                    $input.CopyTo($output)
                } finally {
                    $output.Dispose()
                    $input.Dispose()
                }
            }
        } finally {
            $archive.Dispose()
        }
    } finally {
        $destination.Dispose()
    }
}

Write-Sha256Sums $win.Root
Write-Sha256Sums $lin.Root

$winArchive = Join-Path $DistDir "pingo-offline-$Version-windows-amd64.zip"
New-StreamingZip $win.Root $winArchive

$linArchive = Join-Path $DistDir "pingo-offline-$Version-linux-amd64.tar.gz"
# Invoke the Windows-native bsdtar explicitly (not whatever "tar" resolves to on
# PATH) - if a Git-for-Windows / MSYS tar is found first, it misparses the
# "C:\..." destination path as a "host:path" remote-tar target and fails with
# "Cannot connect to C: resolve failed".
$tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
Push-Location $lin.Root
try {
    & $tarExe czf $linArchive .
    if ($LASTEXITCODE -ne 0) { throw "tar failed for linux archive" }
} finally {
    Pop-Location
}

$topSums = @()
foreach ($f in @($winArchive, $linArchive)) {
    $hash = (Get-FileHash -Path $f -Algorithm SHA256).Hash.ToLower()
    $topSums += "$hash  $(Split-Path -Leaf $f)"
}
Set-Content -Path (Join-Path $DistDir "SHA256SUMS.txt") -Value $topSums

Write-Host "  -> $winArchive" -ForegroundColor Green
Write-Host "  -> $linArchive" -ForegroundColor Green

# --- Step 7: summary ------------------------------------------------------------
Write-Host "`n[7/7] Build complete!" -ForegroundColor Cyan
Get-ChildItem $DistDir | ForEach-Object {
    $size = "{0:N1} MB" -f ($_.Length / 1MB)
    Write-Host "  $($_.Name) ($size)"
}
Write-Host "`nNOTE: the Phase-1 install-smoke gate (pinger-setup install --yes --defaults" -ForegroundColor Yellow
Write-Host "into a temp dir, verify, uninstall) is not run here - run the installer smoke test separately" -ForegroundColor Yellow
Write-Host "installer logic that does not exist yet." -ForegroundColor Yellow
