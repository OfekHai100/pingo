# Pingo Pinger - One-Command Dev Startup
# Usage: .\start-dev.ps1
#
# What this does:
#   1. Starts Postgres + Prometheus + Grafana via Docker Compose
#   2. Builds the Go backend
#   3. Creates config.yaml if missing
#   4. Waits for Postgres to be ready
#   5. Starts the backend (runs migrations, creates partitions automatically)
#   6. Seeds an admin user (admin / admin123)
#   7. Starts the Vue frontend dev server
#   8. Starts a watchdog that verifies and repairs the complete Grafana data path
#
# Prerequisites: Docker Desktop, Go 1.24+, Node.js 18+
# Stop: Ctrl+C, then run .\stop-dev.ps1

param(
    [switch]$SkipDocker,
    [switch]$SkipFrontend,
    [switch]$SkipWatchdog,
    [switch]$AllowDockerDesktopRecovery,
    [switch]$NoBuild,
    [string]$AdminPassword = "admin123"
)

$ErrorActionPreference = "Stop"
$RootDir = $PSScriptRoot
$BackendDir = Join-Path $RootDir "backend"
$FrontendDir = Join-Path $RootDir "frontend"
$DeployDir = Join-Path $RootDir "deploy"
$AdminPasswordHash = '$argon2id$v=19$m=65536,t=1,p=4$erokq0eUuKLBQ62wdpy0Ew$pjgoLpPk9X273K0ouYgyQV2EdC1ji0yB9xt6vL3W5sY'
$ProcessHelpers = Join-Path $RootDir "scripts\dev-process.ps1"
. $ProcessHelpers

Write-Host @"

  _   _      _ __        __    _       _
 | \ | | ___| |\ \      / /_ _| |_ ___| |__
 |  \| |/ _ \ __\ \ /\ / / _`` | __/ __| '_ \
 | |\  |  __/ |_ \ V  V / (_| | || (__| | | |
 |_| \_|\___|\__| \_/\_/ \__,_|\__\___|_| |_|
            P I N G E R   v 1 . 0

"@ -ForegroundColor Cyan

function Invoke-DockerCmd {
    param(
        [Parameter(Mandatory=$true)][string]$Args,
        [switch]$Quiet
    )

    if ($Quiet) {
        cmd.exe /c "docker $Args >nul 2>nul"
        return @{ ExitCode = $LASTEXITCODE; Output = @() }
    } else {
        $out = cmd.exe /c "docker $Args 2>&1"
        return @{ ExitCode = $LASTEXITCODE; Output = $out }
    }
}

# ─── Step 1: Docker infrastructure ────────────────────────────────────
if (-not $SkipDocker) {
    Write-Host "[1/8] Starting Docker infrastructure (Postgres, Prometheus, Grafana)..." -ForegroundColor Yellow

    # docker can emit harmless warnings on stderr; some PS hosts treat that as an error
    cmd.exe /c "docker info >nul 2>nul"
    if ($LASTEXITCODE -ne 0) {
        Write-Host "  ERROR: Docker is not running. Start Docker Desktop first." -ForegroundColor Red
        exit 1
    }


    Push-Location $DeployDir
    try {
        $composeFile = "docker-compose.dev.yml"
        if (-not (Test-Path $composeFile)) {
            throw "Compose file missing: $DeployDir\$composeFile"
        }

        $up = Invoke-DockerCmd "compose -f `"$composeFile`" up -d"
        $up.Output | ForEach-Object { Write-Host $_ }

        if ($up.ExitCode -ne 0) {
            throw "docker compose up failed"
        }
    } finally {
        Pop-Location
    }
    Write-Host "  -> Docker containers started" -ForegroundColor Green
} else {
    Write-Host "[1/8] Skipping Docker (--SkipDocker)" -ForegroundColor Gray
}

# ─── Step 2: Build backend ────────────────────────────────────────────
if (-not $NoBuild) {
    Write-Host "`n[2/8] Building Go backend..." -ForegroundColor Yellow
    $buildOutput = cmd.exe /c "cd /d `"$BackendDir`" && go build -mod=vendor -o pinger.exe ./cmd/pinger/ 2>&1"
    if ($LASTEXITCODE -ne 0) {
        Write-Host $buildOutput -ForegroundColor Red
        throw "Go build failed"
    }
    Write-Host "  -> pinger.exe built" -ForegroundColor Green
} else {
    Write-Host "`n[2/8] Skipping build (--NoBuild)" -ForegroundColor Gray
}

# ─── Step 3: Create config.yaml ──────────────────────────────────────
$configPath = Join-Path $BackendDir "config.yaml"
if (-not (Test-Path $configPath)) {
    Write-Host "`n[3/8] Creating config.yaml from template..." -ForegroundColor Yellow
    $configContent = Get-Content (Join-Path $BackendDir "config.example.yaml") -Raw
    $configContent = $configContent -replace 'CHANGE_ME_IN_PRODUCTION', ('dev-secret-' + [guid]::NewGuid().ToString().Substring(0,8))
    Set-Content -Path $configPath -Value $configContent
    Write-Host "  -> config.yaml created" -ForegroundColor Green
} else {
    Write-Host "`n[3/8] config.yaml already exists" -ForegroundColor Gray
}

# ─── Step 4: Wait for Postgres ────────────────────────────────────────
Write-Host "`n[4/8] Waiting for Postgres..." -ForegroundColor Yellow
$maxWait = 30
$pgReady = $false
for ($i = 0; $i -lt $maxWait; $i++) {
    try {
        $pg = Invoke-DockerCmd "exec deploy-postgres-1 pg_isready -U pinger -d pinger" -Quiet
        if ($pg.ExitCode -eq 0) {
            Write-Host "  -> Postgres is ready" -ForegroundColor Green
            $pgReady = $true
            break
        }
    } catch {}

    Start-Sleep -Seconds 1
    Write-Host "  waiting... ($($i+1)s)" -ForegroundColor Gray
}
if (-not $pgReady) {
    Write-Host "  ERROR: Postgres did not become ready within ${maxWait}s" -ForegroundColor Red
    Write-Host "  Try: docker compose -f deploy/docker-compose.dev.yml logs postgres" -ForegroundColor Gray
    exit 1
}

# ─── Step 5: Start backend (background) ──────────────────────────────
Write-Host "`n[5/8] Starting backend..." -ForegroundColor Yellow
$backendLog = Join-Path $BackendDir "backend.log"
$backendErrorLog = Join-Path $BackendDir "backend-err.log"
$pingerExe = Join-Path $BackendDir "pinger.exe"
$backendJob = Start-Process -FilePath $pingerExe `
    -WorkingDirectory $BackendDir `
    -RedirectStandardOutput $backendLog `
    -RedirectStandardError $backendErrorLog `
    -PassThru `
    -WindowStyle Hidden
Write-PingoProcessFile -Name "backend" -ProcessId $backendJob.Id -WorkspaceRoot $RootDir

Start-Sleep -Seconds 4

try {
    $health = Invoke-RestMethod -Uri "http://localhost:8080/healthz" -TimeoutSec 5
    if ($health.ok) {
        Write-Host "  -> Backend running (PID $($backendJob.Id))" -ForegroundColor Green
    }
} catch {
    Write-Host "  WARNING: Backend may not be ready yet (will retry during seeding)" -ForegroundColor Yellow
}

# ─── Step 6: Seed admin user ─────────────────────────────────────────
Write-Host "`n[6/8] Seeding admin user..." -ForegroundColor Yellow
$seeded = $false
$body = @{ username = "admin"; password = $AdminPassword } | ConvertTo-Json -Compress
$escapedHash = $AdminPasswordHash.Replace("'", "''")
for ($attempt = 0; $attempt -lt 5; $attempt++) {
    try {
        Invoke-RestMethod -Uri "http://localhost:8080/api/auth/register" `
            -Method POST -ContentType "application/json" -Body $body -TimeoutSec 5
    } catch {
        $errMsg = $_.Exception.Message
        if ($errMsg -notmatch "409" -and $errMsg -notmatch "Conflict" -and $errMsg -notmatch "already") {
            if ($attempt -lt 4) {
                Start-Sleep -Seconds 2
                continue
            }
        }
    }

    $sync = Invoke-DockerCmd "exec deploy-postgres-1 psql -U pinger -d pinger -c ""UPDATE users SET password_hash = convert_to('$escapedHash', 'UTF8'), role='admin', approved_at = COALESCE(approved_at, now()) WHERE username='admin';"""
    if ($sync.ExitCode -ne 0) {
        if ($attempt -lt 4) {
            Start-Sleep -Seconds 2
            continue
        }
        break
    }

    try {
        $login = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:8080/api/auth/login" `
            -Method POST -ContentType "application/json" -Body $body -TimeoutSec 5
        if ($login.StatusCode -eq 200) {
            Write-Host "  -> Admin credentials ready (admin / $AdminPassword)" -ForegroundColor Green
            $seeded = $true
            break
        }
    } catch {
        if ($attempt -lt 4) {
            Start-Sleep -Seconds 2
        }
    }
}
if (-not $seeded) {
    Write-Host "  WARNING: Could not prepare admin credentials automatically." -ForegroundColor Yellow
}

# ─── Step 7: Start frontend ──────────────────────────────────────────
if (-not $SkipFrontend) {
    Write-Host "`n[7/8] Starting Vue frontend dev server..." -ForegroundColor Yellow

    if (-not (Test-Path (Join-Path $FrontendDir "node_modules"))) {
        Write-Host "  Installing npm dependencies (first run)..." -ForegroundColor Gray
        Push-Location $FrontendDir
        npm install 2>&1 | Out-Null
        Pop-Location
    }

    $frontendJob = Start-Process -FilePath "cmd.exe" `
        -ArgumentList "/c cd /d `"$FrontendDir`" && npm run dev -- --host" `
        -WorkingDirectory $FrontendDir `
        -PassThru `
        -WindowStyle Hidden
    Write-PingoProcessFile -Name "frontend" -ProcessId $frontendJob.Id -WorkspaceRoot $RootDir

    Start-Sleep -Seconds 4
    Write-Host "  -> Frontend dev server running (PID $($frontendJob.Id))" -ForegroundColor Green
} else {
    Write-Host "`n[7/8] Skipping frontend (--SkipFrontend)" -ForegroundColor Gray
}

# ─── Step 8: Start health watchdog ───────────────────────────────────
function Start-PingoWatchdog {
    Stop-PingoManagedProcess -Name "watchdog" -WorkspaceRoot $RootDir | Out-Null

    $watchdogScript = Join-Path $RootDir "scripts\dev-watchdog.ps1"
    $watchdogArgs = @(
        "-NoProfile",
        "-ExecutionPolicy", "Bypass",
        "-File", "`"$watchdogScript`"",
        "-WorkspaceRoot", "`"$RootDir`""
    )
    if ($AllowDockerDesktopRecovery) {
        $watchdogArgs += "-AllowDockerDesktopRestart"
    }

    $process = Start-Process `
        -FilePath "powershell.exe" `
        -ArgumentList $watchdogArgs `
        -WorkingDirectory $RootDir `
        -WindowStyle Hidden `
        -PassThru
    Write-PingoProcessFile -Name "watchdog" -ProcessId $process.Id -WorkspaceRoot $RootDir
    return $process
}

$watchdogJob = $null
if (-not $SkipWatchdog) {
    Write-Host "`n[8/8] Starting data-path watchdog..." -ForegroundColor Yellow
    $watchdogJob = Start-PingoWatchdog
    Write-Host "  -> Watchdog running (PID $($watchdogJob.Id))" -ForegroundColor Green
    if (-not $AllowDockerDesktopRecovery) {
        Write-Host "  -> Docker Desktop restart escalation is disabled; use -AllowDockerDesktopRecovery on a dedicated Docker host." -ForegroundColor Gray
    }
} else {
    Write-Host "`n[8/8] Skipping watchdog (--SkipWatchdog)" -ForegroundColor Gray
}

# ─── Done ─────────────────────────────────────────────────────────────
Write-Host @"

=============================================
  Pingo Pinger is running!
=============================================

  Frontend:   http://localhost:5173
  Backend:    http://localhost:8080
  Prometheus: http://localhost:9090
  Grafana:    http://localhost:3001

  Login:      admin / $AdminPassword

  Press Ctrl+C to stop.
  Run .\stop-dev.ps1 to tear down everything.
=============================================

"@ -ForegroundColor Cyan

# Keep the launcher alive even if a managed service exits. The watchdog can
# restore backend/frontend processes after Docker or PostgreSQL interruptions.
$lastWatchdogRestartAt = [DateTime]::MinValue
try {
    while ($true) {
        if (-not $SkipWatchdog -and $watchdogJob.HasExited -and
            ([DateTime]::UtcNow - $lastWatchdogRestartAt).TotalSeconds -ge 10) {
            $lastWatchdogRestartAt = [DateTime]::UtcNow
            Write-Host "  -> Watchdog exited; restarting it." -ForegroundColor Yellow
            $watchdogJob = Start-PingoWatchdog
            Write-Host "  -> Watchdog running again (PID $($watchdogJob.Id))" -ForegroundColor Green
        }
        Start-Sleep -Seconds 2
    }
} catch {
    # Ctrl+C
} finally {
    Write-Host "`nShutting down..." -ForegroundColor Yellow

    Stop-PingoManagedProcess -Name "watchdog" -WorkspaceRoot $RootDir | Out-Null
    Stop-PingoManagedProcess -Name "backend" -WorkspaceRoot $RootDir | Out-Null
    Stop-PingoManagedProcess -Name "frontend" -WorkspaceRoot $RootDir | Out-Null

    Write-Host "  Docker containers still running. Run .\stop-dev.ps1 to stop them." -ForegroundColor Gray
}
