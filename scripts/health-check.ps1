Write-Host ""
Write-Host "========================================" -ForegroundColor Cyan
Write-Host "  Pingo Pinger - Health Check" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan
Write-Host ""

$allOk = $true

# Backend
try {
    $h = Invoke-RestMethod "http://localhost:8080/healthz" -TimeoutSec 5
    if ($h.ok) {
        Write-Host "  [OK] Backend         http://localhost:8080" -ForegroundColor Green
    }
} catch {
    Write-Host "  [FAIL] Backend       http://localhost:8080" -ForegroundColor Red
    $allOk = $false
}

# Frontend
$code = curl.exe -s -o /dev/null -w "%{http_code}" http://localhost:5173/ 2>$null
if ($code -eq "200") {
    Write-Host "  [OK] Frontend        http://localhost:5173" -ForegroundColor Green
} else {
    Write-Host "  [FAIL] Frontend      http://localhost:5173" -ForegroundColor Red
    $allOk = $false
}

# Prometheus
try {
    $p = Invoke-WebRequest "http://localhost:9090/-/ready" -TimeoutSec 5 -UseBasicParsing
    Write-Host "  [OK] Prometheus      http://localhost:9090" -ForegroundColor Green
} catch {
    Write-Host "  [FAIL] Prometheus    http://localhost:9090" -ForegroundColor Red
    $allOk = $false
}

# Prometheus scrape path (Docker container -> Windows backend)
try {
    $targets = Invoke-RestMethod "http://localhost:9090/api/v1/targets?state=active" -TimeoutSec 5
    $backendTarget = @($targets.data.activeTargets) |
        Where-Object { $_.scrapeUrl -match ':8080/metrics$' } |
        Select-Object -First 1
    if ($backendTarget -and $backendTarget.health -eq "up") {
        Write-Host "  [OK] Metrics scrape  Docker -> backend" -ForegroundColor Green
    } else {
        $detail = if ($backendTarget) { $backendTarget.lastError } else { "target not found" }
        Write-Host "  [FAIL] Metrics scrape  $detail" -ForegroundColor Red
        $allOk = $false
    }
} catch {
    Write-Host "  [FAIL] Metrics scrape  unable to inspect Prometheus target" -ForegroundColor Red
    $allOk = $false
}

# A ready Prometheus can still have a wedged query engine. Query stored data.
try {
    $queryResult = Invoke-RestMethod "http://localhost:9090/api/v1/query?query=up" -TimeoutSec 5
    if ($queryResult.status -eq "success" -and @($queryResult.data.result).Count -gt 0) {
        Write-Host "  [OK] Query engine    stored-series query returned data" -ForegroundColor Green
    } else {
        Write-Host "  [FAIL] Query engine  query returned no data" -ForegroundColor Red
        $allOk = $false
    }
} catch {
    Write-Host "  [FAIL] Query engine  stored-series query timed out" -ForegroundColor Red
    $allOk = $false
}

# Grafana
try {
    $g = Invoke-WebRequest "http://localhost:3001/api/health" -TimeoutSec 5 -UseBasicParsing
    Write-Host "  [OK] Grafana         http://localhost:3001" -ForegroundColor Green
} catch {
    Write-Host "  [FAIL] Grafana       http://localhost:3001" -ForegroundColor Red
    $allOk = $false
}

# Metrics
try {
    $m = Invoke-WebRequest "http://localhost:8080/metrics" -TimeoutSec 5 -UseBasicParsing
    if ($m.Content -match "pinger_") {
        Write-Host "  [OK] Metrics         http://localhost:8080/metrics" -ForegroundColor Green

        # Verify the full Grafana -> datasource proxy -> Prometheus chain with
        # one real target ID from the backend metrics payload.
        $targetMatch = [regex]::Match($m.Content, 'pinger_target_status\{[^}]*target_id="(\d+)"')
        if ($targetMatch.Success) {
            $targetID = $targetMatch.Groups[1].Value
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
                "http://localhost:3001/grafana/api/ds/query" `
                -Method Post -ContentType "application/json" -Body $payload -TimeoutSec 10
            $frames = @($grafanaQuery.results.A.frames)
            if ($frames.Count -gt 0 -and @($frames[0].data.values).Count -gt 0) {
                Write-Host "  [OK] Grafana data    datasource returned target $targetID" -ForegroundColor Green
            } else {
                Write-Host "  [FAIL] Grafana data  datasource returned no data" -ForegroundColor Red
                $allOk = $false
            }
        }
    } else {
        Write-Host "  [WARN] Metrics       (no pinger_ metrics yet)" -ForegroundColor Yellow
    }
} catch {
    Write-Host "  [FAIL] Metrics/data  $($_.Exception.Message)" -ForegroundColor Red
    $allOk = $false
}

Write-Host ""

# Docker containers
Write-Host "  Docker Containers:" -ForegroundColor Cyan
docker ps --format "    {{.Names}}  {{.Status}}" 2>$null

Write-Host ""

if ($allOk) {
    Write-Host "  All services are running!" -ForegroundColor Green
    Write-Host ""
    Write-Host "  Login: admin / admin123" -ForegroundColor Yellow
} else {
    Write-Host "  Some services failed!" -ForegroundColor Red
}

Write-Host ""
Write-Host "  To stop: .\stop-dev.ps1" -ForegroundColor Gray
Write-Host "========================================" -ForegroundColor Cyan
Write-Host ""

if (-not $allOk) {
    exit 1
}
