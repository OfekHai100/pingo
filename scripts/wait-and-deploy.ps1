# Pingo k8s Auto-Deploy (runs under the target STANDARD user, no admin)
#
# Launched at logon (see scripts/bootstrap-admin-vm.ps1) by either a scheduled
# task or a Startup-folder shortcut -- whichever the admin bootstrap managed
# to register. Waits for Docker Desktop to finish starting (it takes 1-3
# minutes after a fresh logon, longer on first-ever start), then runs
# `pinger-setup k8s deploy`. Idempotent and safe to re-run: cmd_k8s.go's
# ensureK8sSecrets never rotates live secrets and the rollout applies are
# themselves idempotent, so if this fires again before self-cleanup runs
# (e.g. Docker wasn't ready in time and the user logs in again) it just
# repeats the same deploy rather than corrupting anything.
#
# On success this un-registers its own logon trigger (task or shortcut) so it
# does not re-run and re-deploy on every future logon. On failure it leaves
# the trigger in place so the next logon retries automatically.

param(
    [Parameter(Mandatory = $true)][string]$AddonDir,
    [Parameter(Mandatory = $true)][string]$PingerSetup,
    [string]$Namespace = "pingo",
    [string]$Driver = "docker",
    [int]$Memory = 4096,
    [int]$Cpus = 2,
    [int]$TimeoutMinutes = 15,
    [string]$TaskName = "PingoK8sDeploy",
    [string]$StartupShortcut = ""   # path to the Startup-folder fallback file, if that mechanism was used instead of schtasks
)

$ErrorActionPreference = "Stop"
$LogDir = Join-Path $env:LOCALAPPDATA "Pingo"
New-Item -ItemType Directory -Path $LogDir -Force | Out-Null
$LogFile = Join-Path $LogDir "k8s-auto-deploy.log"

function Write-Log([string]$Message) {
    $line = "[{0}] {1}" -f (Get-Date -Format "yyyy-MM-dd HH:mm:ss"), $Message
    Add-Content -Path $LogFile -Value $line
}

function Show-Notice([string]$Title, [string]$Body) {
    try {
        Add-Type -AssemblyName System.Windows.Forms | Out-Null
        [System.Windows.Forms.MessageBox]::Show($Body, $Title) | Out-Null
    } catch {
        # Best-effort only -- a failure to show a dialog must never fail the deploy itself.
    }
}

function Remove-SelfTrigger {
    if ($StartupShortcut -and (Test-Path $StartupShortcut)) {
        Remove-Item -Path $StartupShortcut -Force -ErrorAction SilentlyContinue
        Write-Log "Removed Startup-folder trigger: $StartupShortcut"
    }
    & schtasks.exe /delete /tn $TaskName /f 2>$null | Out-Null
    Write-Log "Removed scheduled task (if it existed): $TaskName"
}

Write-Log "=== wait-and-deploy started (user: $env:USERNAME) ==="

$dockerExe = "docker"
$deadline = (Get-Date).AddMinutes($TimeoutMinutes)
$ready = $false
while ((Get-Date) -lt $deadline) {
    $out = & $dockerExe info 2>&1
    if ($LASTEXITCODE -eq 0) {
        $ready = $true
        break
    }
    Write-Log "Docker not ready yet, retrying in 10s..."
    Start-Sleep -Seconds 10
}

if (-not $ready) {
    Write-Log "TIMEOUT: Docker did not become ready within $TimeoutMinutes minutes. Will retry at next logon."
    Show-Notice "Pingo setup" "Docker Desktop did not finish starting within $TimeoutMinutes minutes. This will retry automatically next time you log in. Details: $LogFile"
    exit 1
}

Write-Log "Docker is ready. Running pinger-setup k8s deploy..."
$deployArgs = @(
    "k8s", "deploy",
    "--addon-dir", $AddonDir,
    "--driver", $Driver,
    "--memory", $Memory,
    "--cpus", $Cpus,
    "--namespace", $Namespace,
    "--yes"
)
$deployOutput = & $PingerSetup @deployArgs 2>&1
$deployOutput | ForEach-Object { Write-Log $_ }

if ($LASTEXITCODE -ne 0) {
    Write-Log "FAILED: pinger-setup k8s deploy exited $LASTEXITCODE. Will retry at next logon."
    Show-Notice "Pingo setup" "Automatic deployment failed. This will retry automatically next time you log in. Details: $LogFile"
    exit 1
}

Write-Log "SUCCESS: deploy complete."
Remove-SelfTrigger
Show-Notice "Pingo setup complete" "Pingo is deployed and running. See $LogFile for the URL and admin login (shown once, near the end of the log)."
exit 0
