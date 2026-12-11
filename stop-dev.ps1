# Pingo Pinger - Stop dev services started by this workspace.
# Usage: .\stop-dev.ps1

param(
    [switch]$SkipDocker,
    [string]$RunDirectory
)

$RootDir = $PSScriptRoot
$DeployDir = Join-Path $RootDir "deploy"
$ProcessHelpers = Join-Path $RootDir "scripts\dev-process.ps1"
. $ProcessHelpers

Write-Host "Stopping Pingo Pinger..." -ForegroundColor Yellow

Stop-PingoManagedProcess -Name "watchdog" -WorkspaceRoot $RootDir -RunDirectory $RunDirectory | Out-Null
Stop-PingoManagedProcess -Name "backend" -WorkspaceRoot $RootDir -RunDirectory $RunDirectory | Out-Null
Stop-PingoManagedProcess -Name "frontend" -WorkspaceRoot $RootDir -RunDirectory $RunDirectory | Out-Null

if (-not $SkipDocker) {
    Write-Host "  Stopping Docker containers..." -ForegroundColor Gray
    Push-Location $DeployDir
    try {
        docker compose -f docker-compose.dev.yml down
        if ($LASTEXITCODE -eq 0) {
            Write-Host "  Docker containers stopped" -ForegroundColor Green
        } else {
            Write-Host "  Docker containers may not have been running" -ForegroundColor Gray
        }
    } finally {
        Pop-Location
    }
}

Write-Host "`nWorkspace dev services stopped." -ForegroundColor Cyan
