# Build the Go backend binary (dev use).
# Run from anywhere; output is backend/pinger.exe.

$ErrorActionPreference = "Stop"
$BackendDir = Join-Path (Split-Path -Parent $PSScriptRoot) "backend"

Write-Host "Building backend..." -ForegroundColor Yellow
Push-Location $BackendDir
try {
    go build -mod=vendor -o pinger.exe ./cmd/pinger/
    if ($LASTEXITCODE -ne 0) { throw "go build failed (exit $LASTEXITCODE)" }
    Write-Host "OK  ->  $BackendDir\pinger.exe" -ForegroundColor Green
} finally {
    Pop-Location
}
