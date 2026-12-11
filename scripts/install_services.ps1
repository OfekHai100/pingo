# Pingo Pinger - Windows Service Installation
# Requires: NSSM (Non-Sucking Service Manager) in PATH or tools/ directory
# Run as Administrator

param(
    [string]$InstallDir = "C:\pinger",
    [string]$NssmPath = "",
    # mem-reduction-plan.md Step 2: bounds TSDB size/churn headroom under
    # growth. Live retention.time (15d) already binds first at today's scale
    # (oldest sample ~14.8d) — this is not a retention extension.
    [string]$PrometheusRetentionSize = "5GB",
    [int]$LogRetentionDays = 30,
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"
$LogCleanupTaskName = "PingoLogCleanup"

# Find NSSM
if ($NssmPath -eq "") {
    $NssmPath = Get-Command nssm -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source
    if (-not $NssmPath) {
        $NssmPath = Join-Path $PSScriptRoot "..\tools\nssm.exe"
    }
}

if (-not (Test-Path $NssmPath)) {
    Write-Error "NSSM not found. Download from https://nssm.cc/ and place in tools/ or add to PATH."
    exit 1
}

$services = @(
    @{
        Name = "pinger-backend"
        DisplayName = "Pingo Pinger Backend"
        Exe = Join-Path $InstallDir "backend\pinger.exe"
        WorkDir = Join-Path $InstallDir "backend"
        Description = "Pingo Pinger monitoring backend"
    },
    @{
        Name = "pinger-prometheus"
        DisplayName = "Pingo Prometheus"
        Exe = Join-Path $InstallDir "prometheus\prometheus.exe"
        Args = "--config.file=$(Join-Path $InstallDir 'prometheus\prometheus.yml') --storage.tsdb.retention.time=15d --storage.tsdb.retention.size=$PrometheusRetentionSize --storage.tsdb.path=$(Join-Path $InstallDir 'prometheus\data')"
        WorkDir = Join-Path $InstallDir "prometheus"
        Description = "Prometheus time-series database for Pingo"
    },
    @{
        Name = "pinger-grafana"
        DisplayName = "Pingo Grafana"
        Exe = Join-Path $InstallDir "grafana\bin\grafana-server.exe"
        Args = "--homepath $(Join-Path $InstallDir 'grafana')"
        WorkDir = Join-Path $InstallDir "grafana"
        Description = "Grafana dashboards for Pingo"
    }
)

if ($Uninstall) {
    Write-Host "=== Uninstalling Pingo Services ===" -ForegroundColor Cyan
    foreach ($svc in $services) {
        Write-Host "Stopping and removing $($svc.Name)..." -ForegroundColor Yellow
        & $NssmPath stop $svc.Name 2>$null
        & $NssmPath remove $svc.Name confirm 2>$null
        Write-Host "  -> Removed" -ForegroundColor Green
    }
    Unregister-ScheduledTask -TaskName $LogCleanupTaskName -Confirm:$false -ErrorAction SilentlyContinue
    Write-Host "`nAll services removed." -ForegroundColor Cyan
    exit 0
}

Write-Host "=== Installing Pingo Services ===" -ForegroundColor Cyan
Write-Host "Install directory: $InstallDir`n"

# Create log directory
$LogDir = Join-Path $InstallDir "logs"
New-Item -ItemType Directory -Path $LogDir -Force | Out-Null

foreach ($svc in $services) {
    if (-not (Test-Path $svc.Exe)) {
        Write-Host "  WARNING: $($svc.Exe) not found, skipping $($svc.Name)" -ForegroundColor Red
        continue
    }

    Write-Host "Installing $($svc.Name)..." -ForegroundColor Yellow

    # Install service
    & $NssmPath install $svc.Name $svc.Exe
    if ($svc.Args) {
        & $NssmPath set $svc.Name AppParameters $svc.Args
    }

    # Configure
    & $NssmPath set $svc.Name DisplayName $svc.DisplayName
    & $NssmPath set $svc.Name Description $svc.Description
    & $NssmPath set $svc.Name AppDirectory $svc.WorkDir
    & $NssmPath set $svc.Name Start SERVICE_AUTO_START

    # Logging
    & $NssmPath set $svc.Name AppStdout (Join-Path $LogDir "$($svc.Name).log")
    & $NssmPath set $svc.Name AppStderr (Join-Path $LogDir "$($svc.Name).err.log")
    & $NssmPath set $svc.Name AppStdoutCreationDisposition 4
    & $NssmPath set $svc.Name AppStderrCreationDisposition 4
    & $NssmPath set $svc.Name AppRotateFiles 1
    & $NssmPath set $svc.Name AppRotateBytes 10485760

    # Restart on failure
    & $NssmPath set $svc.Name AppExit Default Restart
    & $NssmPath set $svc.Name AppRestartDelay 5000

    Write-Host "  -> Installed" -ForegroundColor Green
}

Write-Host "`n=== Starting Services ===" -ForegroundColor Cyan
foreach ($svc in $services) {
    if (Test-Path $svc.Exe) {
        Write-Host "Starting $($svc.Name)..." -ForegroundColor Yellow
        & $NssmPath start $svc.Name
        Write-Host "  -> Started" -ForegroundColor Green
    }
}

Write-Host "`n=== Configuring Log Retention ===" -ForegroundColor Cyan
$CleanupScript = Join-Path $PSScriptRoot "cleanup-logs.ps1"
$taskAction = New-ScheduledTaskAction -Execute "powershell.exe" -Argument `
    "-NoProfile -ExecutionPolicy Bypass -File `"$CleanupScript`" -LogDirs `"$LogDir`" -MaxAgeDays $LogRetentionDays"
$taskTrigger = New-ScheduledTaskTrigger -Daily -At 3:30am
$taskSettings = New-ScheduledTaskSettingsSet -StartWhenAvailable -DontStopOnIdleEnd
$taskPrincipal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
Register-ScheduledTask -TaskName $LogCleanupTaskName -Action $taskAction -Trigger $taskTrigger `
    -Settings $taskSettings -Principal $taskPrincipal -Force | Out-Null
Write-Host "  -> Scheduled daily task '$LogCleanupTaskName' purges logs older than $LogRetentionDays day(s) from $LogDir" -ForegroundColor Green

Write-Host "`nInstallation complete!" -ForegroundColor Cyan
Write-Host "Backend:    http://127.0.0.1:8080"
Write-Host "Prometheus: http://127.0.0.1:9090"
Write-Host "Grafana:    http://127.0.0.1:3000"
Write-Host "Logs:       $LogDir"
