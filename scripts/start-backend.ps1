$RootDir = Split-Path -Parent $PSScriptRoot
$backendDir = Join-Path $RootDir "backend"
$pingerExe = Join-Path $backendDir "pinger.exe"
$backendLog = Join-Path $backendDir "backend.log"
$processHelpers = Join-Path $PSScriptRoot "dev-process.ps1"

if (-not (Test-Path -LiteralPath $pingerExe)) {
    throw "Backend executable not found: $pingerExe"
}
. $processHelpers

# Start backend in background
$proc = Start-Process -FilePath $pingerExe `
    -WorkingDirectory $backendDir `
    -RedirectStandardOutput $backendLog `
    -RedirectStandardError (Join-Path $backendDir "backend-err.log") `
    -WindowStyle Hidden -PassThru

Write-PingoProcessFile -Name "backend" -ProcessId $proc.Id -WorkspaceRoot $RootDir

Write-Host "Started pinger.exe (PID: $($proc.Id))"

Start-Sleep -Seconds 4

try {
    $h = Invoke-RestMethod "http://localhost:8080/healthz" -TimeoutSec 5
    if ($h.ok) {
        Write-Host "Backend is healthy!" -ForegroundColor Green
    }
} catch {
    Write-Host "Backend not responding yet - checking logs..." -ForegroundColor Yellow
    if (Test-Path $backendLog) {
        Get-Content $backendLog -Tail 10
    }
    if (Test-Path (Join-Path $backendDir "backend-err.log")) {
        Get-Content (Join-Path $backendDir "backend-err.log") -Tail 10
    }
}
