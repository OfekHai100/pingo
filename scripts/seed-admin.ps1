$password = "admin123"

try {
    $body = @{ username = "admin"; password = $password } | ConvertTo-Json
    $response = Invoke-RestMethod -Uri "http://localhost:8080/api/auth/register" `
        -Method POST -ContentType "application/json" -Body $body -TimeoutSec 5

    # Promote to admin
    cmd.exe /c "docker exec deploy-postgres-1 psql -U pinger -d pinger -c `"UPDATE users SET role='admin' WHERE username='admin';`" 2>nul"

    Write-Host "Admin user created and promoted (admin / $password)" -ForegroundColor Green
} catch {
    $errMsg = $_.Exception.Message
    if ($errMsg -match "409" -or $errMsg -match "Conflict" -or $errMsg -match "already") {
        Write-Host "Admin user already exists" -ForegroundColor Green
    } else {
        Write-Host "Seed warning: $errMsg" -ForegroundColor Yellow
    }
}
