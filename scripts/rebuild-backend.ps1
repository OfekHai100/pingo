# Rebuild the pinger backend and restart it.
# Run from anywhere after making Go code changes.

$ErrorActionPreference = "Stop"
$Root        = Split-Path -Parent $PSScriptRoot
$BackendDir  = Join-Path $Root "backend"
$Binary      = Join-Path $BackendDir "pinger.exe"

# 1. Stop any running instance
Write-Host "Stopping pinger..." -ForegroundColor Yellow
Stop-Process -Name pinger -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 400

# 2. Build
Write-Host "Building backend..." -ForegroundColor Yellow
Push-Location $BackendDir
try {
    go build -mod=vendor -o pinger.exe ./cmd/pinger/
    if ($LASTEXITCODE -ne 0) { throw "go build failed (exit $LASTEXITCODE)" }
    Write-Host "OK  ->  $Binary" -ForegroundColor Green
} finally {
    Pop-Location
}

# 3. Start
Write-Host "Starting pinger..." -ForegroundColor Yellow
try {
    Start-Process -FilePath $Binary -WorkingDirectory $BackendDir -NoNewWindow
} catch [System.ArgumentException] {
    if ($_.Exception.Message -notmatch "PATH.*Path|Path.*PATH") { throw }

    Write-Host "Start-Process hit duplicate PATH environment entries; retrying with sanitized environment..." -ForegroundColor Yellow
    $psi = [System.Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = $Binary
    $psi.WorkingDirectory = $BackendDir
    $psi.UseShellExecute = $false

    $envMap = $psi.Environment
    if ($null -eq $envMap) {
        $envMap = $psi.EnvironmentVariables
    }
    $envMap.Clear()
    $seen = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($item in [System.Environment]::GetEnvironmentVariables().GetEnumerator()) {
        $name = [string]$item.Key
        if (-not $seen.Add($name)) { continue }
        if ($name -ieq "PATH") {
            $envMap["Path"] = [string]$item.Value
        } else {
            $envMap[$name] = [string]$item.Value
        }
    }

    [void][System.Diagnostics.Process]::Start($psi)
}
Start-Sleep -Seconds 4

# 4. Health check
Write-Host "Health check..." -ForegroundColor Yellow
try {
    $h = Invoke-RestMethod http://localhost:8080/healthz -TimeoutSec 5
    Write-Host "Healthy: ok=$($h.ok)" -ForegroundColor Green
} catch {
    Write-Host "Not healthy: $_" -ForegroundColor Red
    exit 1
}
