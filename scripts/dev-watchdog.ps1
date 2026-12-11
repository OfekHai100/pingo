param(
    [string]$WorkspaceRoot = (Split-Path -Parent $PSScriptRoot),
    [int]$CheckIntervalSeconds = 20,
    [int]$FailureThreshold = 2,
    [int]$RecoveryCooldownSeconds = 300,
    [switch]$RunOnce,
    [switch]$NoRecovery,
    [switch]$AllowDockerDesktopRestart
)

$ErrorActionPreference = "Stop"
$WorkspaceRoot = [IO.Path]::GetFullPath($WorkspaceRoot).TrimEnd('\')
$DeployDir = Join-Path $WorkspaceRoot "deploy"
$BackendDir = Join-Path $WorkspaceRoot "backend"
$FrontendDir = Join-Path $WorkspaceRoot "frontend"
$RunDir = Join-Path $WorkspaceRoot ".run"
$ComposeFile = Join-Path $DeployDir "docker-compose.dev.yml"
$BackendExe = Join-Path $BackendDir "pinger.exe"
$ProcessHelpers = Join-Path $PSScriptRoot "dev-process.ps1"

. $ProcessHelpers
New-Item -ItemType Directory -Path $RunDir -Force | Out-Null

$LogFile = Join-Path $RunDir "watchdog.log"
$DockerStdout = Join-Path $RunDir "watchdog-docker.out.log"
$DockerStderr = Join-Path $RunDir "watchdog-docker.err.log"
$CleanupScript = Join-Path $PSScriptRoot "cleanup-logs.ps1"
$LogRetentionDays = 30
$WatchdogLogMaxBytes = 10MB

function Write-WatchdogLog {
    param(
        [Parameter(Mandatory = $true)][string]$Message,
        [ValidateSet("INFO", "WARN", "ERROR")][string]$Level = "INFO"
    )

    # watchdog.log is appended to forever; rotate it the same way NSSM rotates
    # service logs so cleanup-logs.ps1 can actually bound its size over time.
    if ((Test-Path -LiteralPath $LogFile) -and (Get-Item -LiteralPath $LogFile).Length -ge $WatchdogLogMaxBytes) {
        $rotated = "$LogFile-$([DateTime]::Now.ToString('yyyyMMddHHmmss'))"
        Rename-Item -LiteralPath $LogFile -NewName (Split-Path -Leaf $rotated) -ErrorAction SilentlyContinue
    }

    $line = "{0} [{1}] {2}" -f [DateTime]::Now.ToString("yyyy-MM-dd HH:mm:ss"), $Level, $Message
    Add-Content -LiteralPath $LogFile -Value $line -Encoding UTF8
    Write-Host $line
}

function Invoke-DockerCommand {
    param(
        [Parameter(Mandatory = $true)][string[]]$Arguments,
        [int]$TimeoutSeconds = 45
    )

    Remove-Item -LiteralPath $DockerStdout, $DockerStderr -Force -ErrorAction SilentlyContinue

    function ConvertTo-NativeArgument {
        param([AllowEmptyString()][string]$Value)

        if ($Value -ne "" -and $Value -notmatch '[\s"]') {
            return $Value
        }

        $builder = [Text.StringBuilder]::new()
        [void]$builder.Append('"')
        $backslashes = 0
        foreach ($character in $Value.ToCharArray()) {
            if ($character -eq '\') {
                $backslashes++
                continue
            }

            if ($character -eq '"') {
                [void]$builder.Append(('\' * (($backslashes * 2) + 1)))
                [void]$builder.Append('"')
            } else {
                if ($backslashes -gt 0) {
                    [void]$builder.Append(('\' * $backslashes))
                }
                [void]$builder.Append($character)
            }
            $backslashes = 0
        }
        if ($backslashes -gt 0) {
            [void]$builder.Append(('\' * ($backslashes * 2)))
        }
        [void]$builder.Append('"')
        return $builder.ToString()
    }

    try {
        $dockerPath = (Get-Command "docker.exe" -ErrorAction Stop).Source
        $startInfo = [Diagnostics.ProcessStartInfo]::new()
        $startInfo.FileName = $dockerPath
        $startInfo.Arguments = (($Arguments | ForEach-Object { ConvertTo-NativeArgument $_ }) -join " ")
        $startInfo.UseShellExecute = $false
        $startInfo.CreateNoWindow = $true
        $startInfo.RedirectStandardOutput = $true
        $startInfo.RedirectStandardError = $true

        $process = [Diagnostics.Process]::new()
        $process.StartInfo = $startInfo
        if (-not $process.Start()) {
            return $false
        }
        $stdoutTask = $process.StandardOutput.ReadToEndAsync()
        $stderrTask = $process.StandardError.ReadToEndAsync()
    } catch {
        return $false
    }

    if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
        try {
            $process.Kill()
        } catch {}
        [IO.File]::WriteAllText($DockerStdout, $stdoutTask.Result)
        [IO.File]::WriteAllText($DockerStderr, "Docker command timed out after $TimeoutSeconds seconds.")
        return $false
    }

    [IO.File]::WriteAllText($DockerStdout, $stdoutTask.Result)
    [IO.File]::WriteAllText($DockerStderr, $stderrTask.Result)
    $succeeded = $process.ExitCode -eq 0
    $process.Dispose()
    return $succeeded
}

function Test-DockerReady {
    return Invoke-DockerCommand -Arguments @("info") -TimeoutSeconds 10
}

function Wait-Endpoint {
    param(
        [Parameter(Mandatory = $true)][string]$Url,
        [int]$TimeoutSeconds = 45
    )

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    while ([DateTime]::UtcNow -lt $deadline) {
        try {
            $response = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 3
            if ($response.StatusCode -eq 200) {
                return $true
            }
        } catch {}
        Start-Sleep -Seconds 2
    }
    return $false
}

function Get-SampleTargetID {
    param([Parameter(Mandatory = $true)][string]$Metrics)

    $match = [regex]::Match($Metrics, 'pinger_target_status\{[^}]*target_id="(\d+)"')
    if ($match.Success) {
        return $match.Groups[1].Value
    }
    return ""
}

function Test-PingoDataPath {
    try {
        $backend = Invoke-RestMethod "http://127.0.0.1:8080/healthz" -TimeoutSec 5
        if (-not $backend.ok) {
            return [pscustomobject]@{ Healthy = $false; Reason = "backend health check is not OK" }
        }
    } catch {
        return [pscustomobject]@{ Healthy = $false; Reason = "backend is unavailable" }
    }

    try {
        $metricsResponse = Invoke-WebRequest "http://127.0.0.1:8080/metrics" -UseBasicParsing -TimeoutSec 5
        $targetID = Get-SampleTargetID -Metrics $metricsResponse.Content
        if (-not $targetID) {
            return [pscustomobject]@{ Healthy = $false; Reason = "backend metrics contain no target status series" }
        }
    } catch {
        return [pscustomobject]@{ Healthy = $false; Reason = "backend metrics endpoint is unavailable" }
    }

    try {
        $targets = Invoke-RestMethod "http://127.0.0.1:9090/api/v1/targets?state=active" -TimeoutSec 5
        $backendTarget = @($targets.data.activeTargets) |
            Where-Object { $_.scrapeUrl -match ':8080/metrics$' } |
            Select-Object -First 1
        if (-not $backendTarget -or $backendTarget.health -ne "up") {
            $detail = if ($backendTarget) { $backendTarget.lastError } else { "target missing" }
            return [pscustomobject]@{ Healthy = $false; Reason = "Prometheus backend scrape is down: $detail" }
        }

        $query = Invoke-RestMethod "http://127.0.0.1:9090/api/v1/query?query=up" -TimeoutSec 5
        if ($query.status -ne "success" -or @($query.data.result).Count -eq 0) {
            return [pscustomobject]@{ Healthy = $false; Reason = "Prometheus stored-series query returned no data" }
        }
    } catch {
        return [pscustomobject]@{ Healthy = $false; Reason = "Prometheus query path timed out" }
    }

    try {
        $grafana = Invoke-RestMethod "http://127.0.0.1:3001/grafana/api/health" -TimeoutSec 5
        if ($grafana.database -ne "ok") {
            return [pscustomobject]@{ Healthy = $false; Reason = "Grafana health check is not OK" }
        }

        $nowMs = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
        $payload = @{
            from = [string]($nowMs - 300000)
            to = [string]$nowMs
            queries = @(
                @{
                    refId = "A"
                    datasource = @{ type = "prometheus"; uid = "prometheus" }
                    expr = "pinger_target_status{target_id=`"$targetID`"}"
                    format = "time_series"
                    instant = $true
                    range = $false
                }
            )
        } | ConvertTo-Json -Depth 8

        $grafanaQuery = Invoke-RestMethod `
            "http://127.0.0.1:3001/grafana/api/ds/query" `
            -Method Post `
            -ContentType "application/json" `
            -Body $payload `
            -TimeoutSec 10
        $frames = @($grafanaQuery.results.A.frames)
        if ($frames.Count -eq 0 -or @($frames[0].data.values).Count -eq 0) {
            return [pscustomobject]@{ Healthy = $false; Reason = "Grafana datasource returned no target data" }
        }
    } catch {
        return [pscustomobject]@{ Healthy = $false; Reason = "Grafana datasource query failed or timed out" }
    }

    return [pscustomobject]@{ Healthy = $true; Reason = "all data-path checks passed" }
}

function Start-PingoBackend {
    try {
        $health = Invoke-RestMethod "http://127.0.0.1:8080/healthz" -TimeoutSec 3
        if ($health.ok) {
            return $true
        }
    } catch {}

    Stop-PingoManagedProcess -Name "backend" -WorkspaceRoot $WorkspaceRoot | Out-Null
    if (-not (Test-Path -LiteralPath $BackendExe)) {
        Write-WatchdogLog "Backend executable is missing: $BackendExe" "ERROR"
        return $false
    }

    $process = Start-Process `
        -FilePath $BackendExe `
        -WorkingDirectory $BackendDir `
        -RedirectStandardOutput (Join-Path $BackendDir "backend.log") `
        -RedirectStandardError (Join-Path $BackendDir "backend-err.log") `
        -WindowStyle Hidden `
        -PassThru
    Write-PingoProcessFile -Name "backend" -ProcessId $process.Id -WorkspaceRoot $WorkspaceRoot
    return Wait-Endpoint -Url "http://127.0.0.1:8080/healthz" -TimeoutSeconds 45
}

function Start-PingoFrontend {
    try {
        $response = Invoke-WebRequest "http://127.0.0.1:5173/" -UseBasicParsing -TimeoutSec 3
        if ($response.StatusCode -eq 200) {
            return $true
        }
    } catch {}

    Stop-PingoManagedProcess -Name "frontend" -WorkspaceRoot $WorkspaceRoot | Out-Null
    $process = Start-Process `
        -FilePath "cmd.exe" `
        -ArgumentList "/c cd /d `"$FrontendDir`" && npm run dev -- --host" `
        -WorkingDirectory $FrontendDir `
        -RedirectStandardOutput (Join-Path $FrontendDir "vite.log") `
        -RedirectStandardError (Join-Path $FrontendDir "frontend-err.log") `
        -WindowStyle Hidden `
        -PassThru
    Write-PingoProcessFile -Name "frontend" -ProcessId $process.Id -WorkspaceRoot $WorkspaceRoot
    return Wait-Endpoint -Url "http://127.0.0.1:5173/" -TimeoutSeconds 30
}

function Ensure-PingoStack {
    if (-not (Test-DockerReady)) {
        return $false
    }

    $composeArgs = @("compose", "-f", $ComposeFile, "up", "-d")
    if (-not (Invoke-DockerCommand -Arguments $composeArgs -TimeoutSeconds 90)) {
        return $false
    }

    $postgresReady = $false
    for ($i = 0; $i -lt 30; $i++) {
        if (Invoke-DockerCommand -Arguments @("exec", "deploy-postgres-1", "pg_isready", "-U", "pinger", "-d", "pinger") -TimeoutSeconds 5) {
            $postgresReady = $true
            break
        }
        Start-Sleep -Seconds 1
    }
    if (-not $postgresReady) {
        return $false
    }

    if (-not (Start-PingoBackend)) {
        return $false
    }
    [void](Start-PingoFrontend)
    return $true
}

function Restart-MonitoringContainers {
    if (-not (Test-DockerReady)) {
        return $false
    }

    $restartArgs = @("compose", "-f", $ComposeFile, "restart", "prometheus", "grafana")
    if (-not (Invoke-DockerCommand -Arguments $restartArgs -TimeoutSeconds 60)) {
        return $false
    }
    Start-Sleep -Seconds 12
    return $true
}

function Restart-DockerDesktop {
    if (-not $AllowDockerDesktopRestart) {
        return $false
    }

    Write-WatchdogLog "Escalating to Docker Desktop restart; this affects other local containers." "WARN"
    $dockerCli = "C:\Program Files\Docker\Docker\DockerCli.exe"
    $dockerDesktop = "C:\Program Files\Docker\Docker\Docker Desktop.exe"
    if (-not (Test-Path -LiteralPath $dockerDesktop)) {
        return $false
    }

    if (Test-Path -LiteralPath $dockerCli) {
        $shutdown = Start-Process -FilePath $dockerCli -ArgumentList "-Shutdown" -WindowStyle Hidden -PassThru
        if (-not $shutdown.WaitForExit(20000)) {
            Stop-Process -Id $shutdown.Id -Force -ErrorAction SilentlyContinue
        }
    }

    Get-Process -ErrorAction SilentlyContinue |
        Where-Object { $_.ProcessName -in @("Docker Desktop", "com.docker.backend", "com.docker.build", "docker", "DockerCli", "docker-sandbox") } |
        Stop-Process -Force -ErrorAction SilentlyContinue
    & wsl.exe --terminate docker-desktop *> $null
    Start-Sleep -Seconds 5
    Start-Process -FilePath $dockerDesktop | Out-Null

    for ($i = 0; $i -lt 60; $i++) {
        if (Test-DockerReady) {
            return $true
        }
        Start-Sleep -Seconds 2
    }
    return $false
}

function Invoke-PingoRecovery {
    param([Parameter(Mandatory = $true)][string]$FailureReason)

    Write-WatchdogLog "Starting bounded recovery." "WARN"

    # Host-process failures should not wait for a monitoring-container restart.
    if ($FailureReason -match '^(backend|backend metrics)') {
        if (Ensure-PingoStack) {
            Start-Sleep -Seconds 5
            $check = Test-PingoDataPath
            if ($check.Healthy) {
                Write-WatchdogLog "Recovered by restoring the Pingo stack and host processes."
                return $true
            }
        }
    }

    if (Restart-MonitoringContainers) {
        $check = Test-PingoDataPath
        if ($check.Healthy) {
            Write-WatchdogLog "Recovered by restarting Prometheus and Grafana."
            return $true
        }
    }

    if (Ensure-PingoStack) {
        Start-Sleep -Seconds 8
        $check = Test-PingoDataPath
        if ($check.Healthy) {
            Write-WatchdogLog "Recovered by restoring the Pingo stack and host processes."
            return $true
        }
    }

    if (Restart-DockerDesktop) {
        if (Ensure-PingoStack) {
            Start-Sleep -Seconds 10
            $check = Test-PingoDataPath
            if ($check.Healthy) {
                Write-WatchdogLog "Recovered after Docker Desktop restart."
                return $true
            }
        }
    }

    Write-WatchdogLog "Automatic recovery did not restore the data path. See $LogFile." "ERROR"
    return $false
}

if ($CheckIntervalSeconds -lt 5) {
    throw "CheckIntervalSeconds must be at least 5"
}
if ($FailureThreshold -lt 1) {
    throw "FailureThreshold must be at least 1"
}

Write-WatchdogLog "Watchdog started (interval=${CheckIntervalSeconds}s, threshold=$FailureThreshold, Docker Desktop restart=$($AllowDockerDesktopRestart.IsPresent))."

$consecutiveFailures = 0
$lastRecoveryAt = [DateTime]::MinValue
$lastLogCleanupAt = [DateTime]::MinValue

while ($true) {
    if (([DateTime]::UtcNow - $lastLogCleanupAt).TotalHours -ge 24) {
        $lastLogCleanupAt = [DateTime]::UtcNow
        if (Test-Path -LiteralPath $CleanupScript) {
            & $CleanupScript -LogDirs $RunDir, $BackendDir, $FrontendDir -MaxAgeDays $LogRetentionDays
        }
    }

    $result = Test-PingoDataPath
    if ($result.Healthy) {
        if ($consecutiveFailures -gt 0) {
            Write-WatchdogLog "Data path healthy again."
        }
        $consecutiveFailures = 0
    } else {
        $consecutiveFailures++
        Write-WatchdogLog "Health failure $consecutiveFailures/${FailureThreshold}: $($result.Reason)" "WARN"

        $cooldownElapsed = ([DateTime]::UtcNow - $lastRecoveryAt).TotalSeconds -ge $RecoveryCooldownSeconds
        if (-not $NoRecovery -and $consecutiveFailures -ge $FailureThreshold -and $cooldownElapsed) {
            $lastRecoveryAt = [DateTime]::UtcNow
            $recovered = Invoke-PingoRecovery -FailureReason $result.Reason
            if ($recovered) {
                $result = Test-PingoDataPath
            }
            $consecutiveFailures = 0
        }
    }

    if ($RunOnce) {
        if ($result.Healthy) {
            exit 0
        }
        exit 1
    }
    Start-Sleep -Seconds $CheckIntervalSeconds
}
