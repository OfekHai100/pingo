<#
.SYNOPSIS
    Populate Pingo Pinger with realistic demo data.
.DESCRIPTION
    Creates dashboards, panels, and devices with real routable IPs
    so the ping engine immediately starts collecting metrics.
#>

$ErrorActionPreference = "Stop"
$baseUrl = "http://localhost:8080"

# ─── Step 1: Login ──────────────────────────────────────────────────
Write-Host "`nLogging in as admin..." -ForegroundColor Yellow
$loginBody = @{ username = "admin"; password = "admin123" } | ConvertTo-Json
$loginResp = Invoke-RestMethod -Uri "$baseUrl/api/auth/login" -Method POST `
    -ContentType "application/json" -Body $loginBody -TimeoutSec 5

$token = $loginResp.token
$headers = @{ Authorization = "Bearer $token" }
Write-Host "  Logged in (token acquired)" -ForegroundColor Green

# ─── Helper: Create resources ────────────────────────────────────────
function New-Dashboard($name) {
    $body = @{ name = $name } | ConvertTo-Json
    $resp = Invoke-RestMethod -Uri "$baseUrl/api/dashboards" -Method POST `
        -ContentType "application/json" -Body $body -Headers $headers -TimeoutSec 5
    Write-Host "  Dashboard: $name (ID: $($resp.id))" -ForegroundColor Gray
    return $resp.id
}

function New-Panel($dashboardId, $name) {
    $body = @{ dashboard_id = $dashboardId; name = $name } | ConvertTo-Json
    $resp = Invoke-RestMethod -Uri "$baseUrl/api/panels" -Method POST `
        -ContentType "application/json" -Body $body -Headers $headers -TimeoutSec 5
    Write-Host "    Panel: $name (ID: $($resp.id))" -ForegroundColor Gray
    return $resp.id
}

function New-Device($panelId, $name, $ip, $type, $critical) {
    $body = @{
        panel_id    = $panelId
        name        = $name
        ip          = $ip
        type        = $type
        is_critical = $critical
    } | ConvertTo-Json
    $resp = Invoke-RestMethod -Uri "$baseUrl/api/devices" -Method POST `
        -ContentType "application/json" -Body $body -Headers $headers -TimeoutSec 5
    $tag = if ($critical) { " [CRITICAL]" } else { "" }
    Write-Host "      Device: $name ($ip)$tag" -ForegroundColor DarkGray
    return $resp.id
}

# ─── Step 2: Create Data ────────────────────────────────────────────
# NOTE: Device types must match DB CHECK constraint exactly:
#   'Router', 'Switch', 'Firewall', 'Server', 'End Device'

# ============================================================
# Dashboard 1: Main Network
# ============================================================
Write-Host "`nCreating Dashboard: Main Network..." -ForegroundColor Cyan

$d1 = New-Dashboard "Main Network"

# Panel: Core Routers
$p1 = New-Panel $d1 "Core Routers"
New-Device $p1 "Google DNS Primary"    "8.8.8.8"         "Router"   $true
New-Device $p1 "Google DNS Secondary"  "8.8.4.4"         "Router"   $true
New-Device $p1 "Cloudflare DNS"        "1.1.1.1"         "Router"   $true
New-Device $p1 "OpenDNS"              "208.67.222.222"   "Router"   $false

# Panel: Firewalls
$p2 = New-Panel $d1 "Firewalls"
New-Device $p2 "Quad9 DNS"            "9.9.9.9"         "Firewall" $true
New-Device $p2 "Cloudflare Secondary" "1.0.0.1"         "Firewall" $true

# Panel: Switches
$p3 = New-Panel $d1 "Switches"
New-Device $p3 "Level3 DNS"           "4.2.2.1"         "Switch"   $false
New-Device $p3 "Level3 DNS Alt"       "4.2.2.2"         "Switch"   $false
New-Device $p3 "Comodo DNS"           "8.26.56.26"      "Switch"   $false
New-Device $p3 "Norton DNS"           "199.85.126.10"   "Switch"   $false

# ============================================================
# Dashboard 2: Servers
# ============================================================
Write-Host "`nCreating Dashboard: Servers..." -ForegroundColor Cyan

$d2 = New-Dashboard "Servers"

# Panel: Web Servers
$p4 = New-Panel $d2 "Web Servers"
New-Device $p4 "Microsoft"            "13.107.42.14"    "Server"   $true
New-Device $p4 "Amazon AWS"           "52.94.236.248"   "Server"   $true
New-Device $p4 "GitHub"               "140.82.121.4"    "Server"   $false
New-Device $p4 "Stack Overflow"       "151.101.1.69"    "Server"   $false

# Panel: Database Servers
$p5 = New-Panel $d2 "Database Servers"
New-Device $p5 "Oracle DNS"           "216.146.35.35"   "Server"   $true
New-Device $p5 "Verisign DNS"         "64.6.64.6"       "Server"   $false

# ============================================================
# Dashboard 3: Branch Office
# ============================================================
Write-Host "`nCreating Dashboard: Branch Office..." -ForegroundColor Cyan

$d3 = New-Dashboard "Branch Office"

# Panel: Branch Routers
$p6 = New-Panel $d3 "Branch Routers"
New-Device $p6 "AdGuard DNS"          "94.140.14.14"    "Router"   $true
New-Device $p6 "AdGuard Family"       "94.140.15.15"    "Router"   $false
New-Device $p6 "CleanBrowsing"        "185.228.168.9"   "Router"   $false

# Panel: End Devices
$p7 = New-Panel $d3 "End Devices"
New-Device $p7 "Yandex DNS"           "77.88.8.8"       "End Device" $false
New-Device $p7 "Yandex DNS Alt"       "77.88.8.1"       "End Device" $false
New-Device $p7 "Freenom DNS"          "80.80.80.80"     "End Device" $false
New-Device $p7 "Alternate DNS"        "76.76.19.19"     "End Device" $false

# ============================================================
# Dashboard 4: DMZ
# ============================================================
Write-Host "`nCreating Dashboard: DMZ..." -ForegroundColor Cyan

$d4 = New-Dashboard "DMZ"

# Panel: Public-Facing
$p8 = New-Panel $d4 "Public-Facing Services"
New-Device $p8 "Akamai DNS"           "23.253.163.53"   "Server"   $true
New-Device $p8 "Hurricane Electric"   "74.82.42.42"     "Server"   $false

# Panel: VPN Gateways
$p9 = New-Panel $d4 "VPN Gateways"
New-Device $p9 "Neustar DNS"          "156.154.70.1"    "Firewall" $true
New-Device $p9 "Neustar DNS Alt"      "156.154.71.1"    "Firewall" $false

# ─── Done ────────────────────────────────────────────────────────────

Write-Host "`n========================================" -ForegroundColor Green
Write-Host "  Data seeded successfully!" -ForegroundColor Green
Write-Host "========================================" -ForegroundColor Green
Write-Host ""
Write-Host "  4 Dashboards" -ForegroundColor White
Write-Host "  9 Panels" -ForegroundColor White
Write-Host "  28 Devices" -ForegroundColor White
Write-Host ""
Write-Host "  The ping engine is now probing all devices." -ForegroundColor Yellow
Write-Host "  Metrics will appear within ~10 seconds." -ForegroundColor Yellow
Write-Host ""
