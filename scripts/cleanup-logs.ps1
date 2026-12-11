# Pingo Pinger - Log Retention
# Deletes log files older than MaxAgeDays from the given directories
# (top-level only - callers may point this at source trees like backend/
# or frontend/, and recursing would walk node_modules/vendor for nothing).
# Matches both live log files (*.log) and rotated ones (NSSM appends a
# "-YYYYMMDDHHMMSS" suffix, e.g. pinger-backend.log-20260729031500). A file
# that is still being actively written never goes stale by mtime, so this
# only ever removes files a writer has already rotated away from.

param(
    [Parameter(Mandatory = $true)][string[]]$LogDirs,
    [int]$MaxAgeDays = 30
)

$ErrorActionPreference = "Stop"

if ($MaxAgeDays -lt 1) {
    throw "MaxAgeDays must be at least 1"
}

$cutoff = (Get-Date).AddDays(-$MaxAgeDays)
$patterns = @("*.log", "*.log-*")
$deletedCount = 0
$deletedBytes = 0

foreach ($dir in $LogDirs) {
    if (-not (Test-Path -LiteralPath $dir)) {
        continue
    }

    $files = Get-ChildItem -LiteralPath $dir -File -ErrorAction SilentlyContinue |
        Where-Object {
            $name = $_.Name
            $_.LastWriteTime -lt $cutoff -and ($patterns | Where-Object { $name -like $_ })
        }

    foreach ($file in $files) {
        $deletedBytes += $file.Length
        Remove-Item -LiteralPath $file.FullName -Force -ErrorAction SilentlyContinue
        $deletedCount++
    }
}

$freedMB = [math]::Round($deletedBytes / 1MB, 2)
Write-Host "Log cleanup: removed $deletedCount file(s) older than $MaxAgeDays day(s), freeing $freedMB MB."
