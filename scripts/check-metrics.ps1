$metrics = (Invoke-WebRequest "http://localhost:8080/metrics" -UseBasicParsing -TimeoutSec 5).Content

$pingerLines = ($metrics -split "`n") | Where-Object { $_ -match "^pinger_" -and $_ -notmatch "^#" }
Write-Host "Pinger metric data points: $($pingerLines.Count)" -ForegroundColor Cyan

# Status metrics
$statusLines = $pingerLines | Where-Object { $_ -match "pinger_status" } | Select-Object -First 10
Write-Host "`nSample pinger_status metrics:" -ForegroundColor Yellow
$statusLines | ForEach-Object { Write-Host "  $_" }

# RTT
$rttLines = $pingerLines | Where-Object { $_ -match "pinger_rtt_ms_count" } | Select-Object -First 5
Write-Host "`nSample pinger_rtt_ms_count:" -ForegroundColor Yellow
$rttLines | ForEach-Object { Write-Host "  $_" }

# Loss
$lossLines = $pingerLines | Where-Object { $_ -match "pinger_packet_loss" } | Select-Object -First 5
Write-Host "`nSample pinger_packet_loss_pct:" -ForegroundColor Yellow
$lossLines | ForEach-Object { Write-Host "  $_" }

# Check how many unique targets are being monitored
$targetIds = $pingerLines | ForEach-Object {
    if ($_ -match 'target_id="(\d+)"') { $Matches[1] }
} | Sort-Object -Unique
Write-Host "`nUnique targets being pinged: $($targetIds.Count)" -ForegroundColor Green
