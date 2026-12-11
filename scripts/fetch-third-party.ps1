# Pingo Offline Installer - Third-Party Artifact Fetcher
#
# Downloads every artifact pinned in third_party/manifest.json into
# third_party/cache/, verifying each against its recorded sha256. Safe to
# re-run: a cached file whose hash already matches is left alone. See
# docs/offline-installer-plan.md Part I (build pipeline) and Part C
# (third-party components) for why each artifact is here.

param(
    [switch]$Force  # re-download even if a matching cached file already exists
)

$ErrorActionPreference = "Stop"
# Invoke-WebRequest's per-chunk progress-bar rendering makes large downloads
# on Windows PowerShell 5.1 extremely slow (minutes for what should be
# seconds); disabling it restores normal throughput.
$ProgressPreference = "SilentlyContinue"
$RootDir = Split-Path -Parent $PSScriptRoot
$ManifestPath = Join-Path $RootDir "third_party\manifest.json"
$CacheDir = Join-Path $RootDir "third_party\cache"

if (-not (Test-Path $ManifestPath)) {
    throw "Manifest not found at $ManifestPath"
}
New-Item -ItemType Directory -Path $CacheDir -Force | Out-Null

$manifest = Get-Content -Raw -Path $ManifestPath | ConvertFrom-Json

# Recursively find every object in the manifest that looks like a leaf
# artifact (has both a "url" and a "sha256" property), regardless of how
# deeply it's nested under named sections (postgres.linux.clientTools.extraLibs...).
function Find-Artifacts {
    param($Node)
    $results = @()
    if ($null -eq $Node) { return $results }
    if ($Node -is [System.Management.Automation.PSCustomObject]) {
        $props = $Node.PSObject.Properties
        $hasUrl = $props.Name -contains "url"
        $hasSha = $props.Name -contains "sha256"
        if ($hasUrl -and $hasSha) {
            $results += $Node
        } else {
            foreach ($p in $props) {
                $results += Find-Artifacts $p.Value
            }
        }
    }
    return $results
}

$artifacts = @(Find-Artifacts $manifest)
if ($artifacts.Count -eq 0) {
    throw "No artifacts found in manifest (expected objects with url+sha256 fields)"
}

Write-Host "=== Fetching $($artifacts.Count) pinned third-party artifacts ===" -ForegroundColor Cyan

$failed = @()
foreach ($a in $artifacts) {
    # Unescape: a URL-encoded filename (e.g. "Docker%20Desktop%20Installer.exe")
    # must decode to the same on-disk name build scripts reference literally.
    $fileName = [System.Uri]::UnescapeDataString([System.Uri]::new($a.url).Segments[-1])
    $destPath = Join-Path $CacheDir $fileName
    $expectedSha = $a.sha256.ToLower()

    $needsDownload = $true
    if ((Test-Path $destPath) -and (-not $Force)) {
        $actual = (Get-FileHash -Path $destPath -Algorithm SHA256).Hash.ToLower()
        if ($actual -eq $expectedSha) {
            Write-Host "  [cached] $fileName" -ForegroundColor DarkGray
            $needsDownload = $false
        } else {
            Write-Host "  [stale]  $fileName (hash mismatch, re-downloading)" -ForegroundColor Yellow
        }
    }

    if ($needsDownload) {
        Write-Host "  [fetch]  $fileName <- $($a.url)" -ForegroundColor Yellow
        try {
            Invoke-WebRequest -Uri $a.url -OutFile $destPath -UserAgent "Mozilla/5.0" -UseBasicParsing
        } catch {
            Write-Host "    ERROR downloading $fileName : $_" -ForegroundColor Red
            $failed += $fileName
            continue
        }
        $actual = (Get-FileHash -Path $destPath -Algorithm SHA256).Hash.ToLower()
        if ($actual -ne $expectedSha) {
            Write-Host "    CHECKSUM MISMATCH for $fileName" -ForegroundColor Red
            Write-Host "      expected: $expectedSha" -ForegroundColor Red
            Write-Host "      actual:   $actual" -ForegroundColor Red
            Remove-Item $destPath -Force
            $failed += $fileName
            continue
        }
        Write-Host "    OK ($actual)" -ForegroundColor Green
    }
}

if ($failed.Count -gt 0) {
    throw "Failed to fetch/verify: $($failed -join ', ')"
}

Write-Host "`nAll third-party artifacts present and verified in $CacheDir" -ForegroundColor Green
