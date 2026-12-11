# Pingo Pinger - Smoke Test
# Verifies that all services are running and responding.

param(
    [string]$BackendUrl = "http://127.0.0.1:8080",
    [string]$PrometheusUrl = "http://127.0.0.1:9090",
    [string]$GrafanaUrl = "http://127.0.0.1:3001"
)

$ErrorActionPreference = "Continue"
$passed = 0
$failed = 0

function Test-Endpoint {
    param([string]$Name, [string]$Url, [string]$ExpectedContent)

    try {
        $response = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 5
        if ($response.StatusCode -eq 200) {
            if ($ExpectedContent -and $response.Content -notlike "*$ExpectedContent*") {
                Write-Host "  WARN $Name - 200 but missing expected content" -ForegroundColor Yellow
                $script:passed++
            } else {
                Write-Host "  PASS $Name" -ForegroundColor Green
                $script:passed++
            }
        } else {
            Write-Host "  FAIL $Name - Status: $($response.StatusCode)" -ForegroundColor Red
            $script:failed++
        }
    } catch {
        Write-Host "  FAIL $Name - $($_.Exception.Message)" -ForegroundColor Red
        $script:failed++
    }
}

Write-Host "=== Pingo Pinger Smoke Test ===`n" -ForegroundColor Cyan

Write-Host "Backend:" -ForegroundColor Yellow
Test-Endpoint "Health Check" "$BackendUrl/healthz" "ok"
Test-Endpoint "Prometheus Metrics" "$BackendUrl/metrics" "pinger_"

Write-Host "`nPrometheus:" -ForegroundColor Yellow
Test-Endpoint "Prometheus UI" "$PrometheusUrl/-/ready" "ready"

Write-Host "`nGrafana:" -ForegroundColor Yellow
Test-Endpoint "Grafana Health" "$GrafanaUrl/api/health" "ok"

Write-Host "`n=== Results ===" -ForegroundColor Cyan
Write-Host "Passed: $passed" -ForegroundColor Green
Write-Host "Failed: $failed" -ForegroundColor $(if ($failed -gt 0) { "Red" } else { "Green" })

if ($failed -gt 0) {
    exit 1
}
