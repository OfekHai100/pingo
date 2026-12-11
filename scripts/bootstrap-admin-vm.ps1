# Pingo Admin Bootstrap -- one-time, admin-only setup for a bare Windows VM
# with NOTHING preinstalled (no Docker, no WSL, no Hyper-V features).
#
# Fills the gap docs/offline-installer-plan.md deliberately left open ("Docker
# itself is not bundled... k8s mode is prereq-gated on an existing Docker/
# Hyper-V capability" -- Part C/H): this script bundles and installs that
# prerequisite itself, so the whole thing works on a genuinely empty machine.
#
# Run ONCE, elevated, by an administrator. Everything after this script
# finishes runs as -TargetUser, a regular standard (non-admin) account:
# Docker Desktop, minikube (docker driver), kubectl, and pinger-setup k8s
# deploy/repair all work without admin rights once -TargetUser is a member of
# the local docker-users group, which this script sets up.
#
# Resumable across the reboot that enabling WSL2/VirtualMachinePlatform
# requires: on first run it enables the features, registers itself as a
# SYSTEM startup task, and reboots; on resume it continues from the WSL2
# kernel update onward. Safe to re-run manually too -- every step checks
# current state before acting.
#
# Usage (elevated PowerShell):
#   .\bootstrap-admin-vm.ps1 -PayloadDir .\payload -TargetUser jdoe -Yes
#
# payload\ must contain (see scripts\build-admin-bootstrap.ps1):
#   Docker Desktop Installer.exe   wsl_update_x64.msi   pinger-setup.exe
#   k8s-addon\  (minikube.exe kubectl.exe minikube-cache\ images\ manifests\)

param(
    [string]$PayloadDir,
    [string]$TargetUser,
    [switch]$Yes,
    [switch]$Resume,               # internal: set by the reboot-resume scheduled task, not by a human
    [string]$Namespace = "pingo",
    [string]$Driver = "docker",
    [int]$Memory = 4096,
    [int]$Cpus = 2
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

$StateDir = "C:\ProgramData\PingoAdminBootstrap"
$StateFile = Join-Path $StateDir "state.json"
$LogFile = Join-Path $StateDir "bootstrap.log"
$ResumeTaskName = "PingoAdminBootstrapResume"

New-Item -ItemType Directory -Path $StateDir -Force | Out-Null

function Write-Log([string]$Message) {
    $line = "[{0}] {1}" -f (Get-Date -Format "yyyy-MM-dd HH:mm:ss"), $Message
    Add-Content -Path $LogFile -Value $line
    Write-Host $line
}

function Test-IsAdmin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $p = New-Object Security.Principal.WindowsPrincipal($id)
    return $p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

# --- OS support guard -----------------------------------------------------------
# Fail fast with a clear message instead of the opaque "Feature name
# VirtualMachinePlatform is unknown" DISM error a few steps in. WSL2 (and
# therefore any current Docker Desktop release) needs Windows 10 build 19041
# (version 2004) or later, or Windows 11 -- confirmed by reproduction against
# a Windows 10 Enterprise 2016 LTSB VM (build 14393), which doesn't have the
# feature at all and can't be upgraded to it in place (LTSB/LTSC can't take
# feature updates the normal way; the fix is a VM built from a current ISO).
$osInfo = Get-CimInstance Win32_OperatingSystem
if ($osInfo.ProductType -ne 1) {
    Write-Log "UNSUPPORTED: this is a Windows Server SKU (ProductType=$($osInfo.ProductType), $($osInfo.Caption)). This bootstrap targets Windows 10/11 client (Enterprise/Pro) -- Windows Server needs a different Docker/Hyper-V path, not implemented here."
    throw "Unsupported OS: $($osInfo.Caption) is a server SKU."
}
if ([int]$osInfo.BuildNumber -lt 19041) {
    Write-Log "UNSUPPORTED: $($osInfo.Caption) build $($osInfo.BuildNumber) predates WSL2 (needs build 19041 / Windows 10 version 2004, or newer -- any Windows 11 build qualifies)."
    throw "Unsupported OS build: $($osInfo.Caption) build $($osInfo.BuildNumber) cannot run WSL2 or current Docker Desktop. Recreate this VM from a current Windows 10/11 Enterprise ISO and re-run."
}

# --- Resume support -----------------------------------------------------------
# On a fresh run, the params above come from the command line. On resume
# (fired by the SYSTEM startup task after the features-enable reboot), the
# task has no way to pass the original -PayloadDir/-TargetUser/etc, so it
# calls this script with just -Resume and everything else is recovered from
# the state file written on the first pass.
if ($Resume) {
    if (-not (Test-Path $StateFile)) {
        throw "Resumed with -Resume but no state file at $StateFile -- nothing to continue."
    }
    $state = Get-Content -Raw -Path $StateFile | ConvertFrom-Json
    $PayloadDir = $state.payloadDir
    $TargetUser = $state.targetUser
    $Namespace = $state.namespace
    $Driver = $state.driver
    $Memory = $state.memory
    $Cpus = $state.cpus
    $Yes = $true
    Write-Log "=== Resumed after reboot (state loaded from $StateFile) ==="
} else {
    if (-not $PayloadDir -or -not $TargetUser) {
        throw "Usage: bootstrap-admin-vm.ps1 -PayloadDir <path> -TargetUser <username> -Yes"
    }
    if (-not $Yes) {
        Write-Host ""
        Write-Host "This will, on THIS machine:" -ForegroundColor Yellow
        Write-Host "  1. Enable Windows features: Microsoft-Windows-Subsystem-Linux, VirtualMachinePlatform"
        Write-Host "  2. Reboot automatically if those features were not already enabled"
        Write-Host "  3. Install the WSL2 kernel update package"
        Write-Host "  4. Install Docker Desktop (WSL2 backend), silently"
        Write-Host "  5. Add local user '$TargetUser' to the docker-users group"
        Write-Host "  6. Register a one-time logon task for '$TargetUser' that deploys Pingo via minikube"
        Write-Host ""
        Write-Host "Re-run with -Yes to proceed." -ForegroundColor Yellow
        exit 1
    }
    Write-Log "=== Bootstrap started (fresh run) ==="
}

if (-not (Test-IsAdmin)) {
    if ($Resume) {
        throw "Resumed task is not running elevated -- check the scheduled task's principal (should be SYSTEM/highest)."
    }
    Write-Log "Not elevated -- relaunching with UAC prompt..."
    $argList = @(
        "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "`"$PSCommandPath`"",
        "-PayloadDir", "`"$PayloadDir`"", "-TargetUser", "`"$TargetUser`"", "-Yes",
        "-Namespace", $Namespace, "-Driver", $Driver, "-Memory", $Memory, "-Cpus", $Cpus
    )
    Start-Process powershell.exe -Verb RunAs -ArgumentList $argList -Wait
    exit $LASTEXITCODE
}

# Resolve payload paths now that PayloadDir is final (from either source).
$PayloadDir = (Resolve-Path $PayloadDir).Path
$DockerInstaller = Join-Path $PayloadDir "Docker Desktop Installer.exe"
$WslMsi = Join-Path $PayloadDir "wsl_update_x64.msi"
$PingerSetupExe = Join-Path $PayloadDir "pinger-setup.exe"
$AddonDir = Join-Path $PayloadDir "k8s-addon"
$WaitDeployScript = Join-Path $PayloadDir "wait-and-deploy.ps1"

foreach ($p in @($DockerInstaller, $WslMsi, $PingerSetupExe, $AddonDir, $WaitDeployScript)) {
    if (-not (Test-Path $p)) { throw "Missing expected payload item: $p (payload dir incomplete or wrong -PayloadDir)" }
}

# Persist params so a SYSTEM-context resume can recover them.
@{
    payloadDir = $PayloadDir
    targetUser = $TargetUser
    namespace  = $Namespace
    driver     = $Driver
    memory     = $Memory
    cpus       = $Cpus
} | ConvertTo-Json | Set-Content -Path $StateFile

# Fail fast and clearly if the target account doesn't exist -- this script
# does not create local accounts (password/policy choices belong to the
# admin, not to an unattended bootstrap script).
try {
    Get-LocalUser -Name $TargetUser -ErrorAction Stop | Out-Null
} catch {
    throw "Local user '$TargetUser' does not exist. Create the standard user account first, then re-run."
}

# --- Step 1: Windows features (WSL2 + VirtualMachinePlatform) -----------------
Write-Log "[1/6] Checking Windows features..."
$wslFeature = Get-WindowsOptionalFeature -Online -FeatureName Microsoft-Windows-Subsystem-Linux
$vmpFeature = Get-WindowsOptionalFeature -Online -FeatureName VirtualMachinePlatform
$featuresReady = ($wslFeature.State -eq "Enabled") -and ($vmpFeature.State -eq "Enabled")

if (-not $featuresReady) {
    if ($Resume) {
        throw "Resumed after the features-enable reboot, but the features still aren't Enabled (WSL=$($wslFeature.State), VMP=$($vmpFeature.State)). Enabling failed or a second reboot is needed -- check manually."
    }
    Write-Log "  Enabling Microsoft-Windows-Subsystem-Linux + VirtualMachinePlatform (requires reboot)..."
    Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Windows-Subsystem-Linux, VirtualMachinePlatform -All -NoRestart | Out-Null

    Write-Log "  Registering resume task ($ResumeTaskName) to continue after reboot..."
    $action = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$PSCommandPath`" -Resume"
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
    Register-ScheduledTask -TaskName $ResumeTaskName -Action $action -Trigger $trigger -Principal $principal -Force | Out-Null

    Write-Log "  Rebooting in 30 seconds to apply the feature change (run 'shutdown /a' to cancel)..."
    & shutdown.exe /r /t 30 /c "Pingo admin bootstrap: rebooting to enable WSL2 features. Setup resumes automatically on restart."
    exit 0
}
Write-Log "  -> WSL2 + VirtualMachinePlatform already enabled"

# --- Step 2: WSL2 kernel update ------------------------------------------------
Write-Log "[2/6] Installing WSL2 kernel update..."
$msiArgs = "/i `"$WslMsi`" /quiet /norestart"
$p = Start-Process msiexec.exe -ArgumentList $msiArgs -Wait -PassThru
if ($p.ExitCode -notin 0, 3010, 1638) {
    throw "WSL2 kernel update install failed (msiexec exit $($p.ExitCode))"
}
& wsl.exe --set-default-version 2 2>&1 | ForEach-Object { Write-Log "  wsl: $_" }
Write-Log "  -> kernel update installed, WSL default version set to 2"

# --- Step 3: Docker Desktop -----------------------------------------------------
Write-Log "[3/6] Installing Docker Desktop..."
$dockerExePath = "C:\Program Files\Docker\Docker\Docker Desktop.exe"
if (Test-Path $dockerExePath) {
    Write-Log "  -> already installed, skipping"
} else {
    $installArgs = "install --quiet --accept-license --backend=wsl-2 --always-run-service"
    $p = Start-Process -FilePath $DockerInstaller -ArgumentList $installArgs -Wait -PassThru
    if ($p.ExitCode -eq 3010) {
        Write-Log "  Docker Desktop install requires a reboot -- rebooting in 30 seconds (setup resumes automatically)..."
        & shutdown.exe /r /t 30 /c "Pingo admin bootstrap: rebooting after Docker Desktop install. Setup resumes automatically on restart."
        exit 0
    } elseif ($p.ExitCode -ne 0) {
        throw "Docker Desktop install failed (exit $($p.ExitCode))"
    }
    Write-Log "  -> Docker Desktop installed"
}

# Belt-and-suspenders: --quiet installs normally register machine-wide
# autostart themselves, but verify and supplement if it's missing, since
# without it TargetUser would have to manually launch Docker Desktop once.
$runKey = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Run"
if (-not (Get-ItemProperty -Path $runKey -Name "Docker Desktop" -ErrorAction SilentlyContinue)) {
    Set-ItemProperty -Path $runKey -Name "Docker Desktop" -Value "`"$dockerExePath`""
    Write-Log "  -> added machine-wide autostart entry for Docker Desktop"
}

# --- Step 4: docker-users group membership -------------------------------------
Write-Log "[4/6] Adding '$TargetUser' to docker-users (lets them run Docker/minikube without admin)..."
$alreadyMember = $false
try {
    $alreadyMember = (Get-LocalGroupMember -Group "docker-users" -ErrorAction Stop | Where-Object { $_.Name -like "*\$TargetUser" -or $_.Name -eq $TargetUser }) -ne $null
} catch { $alreadyMember = $false }
if ($alreadyMember) {
    Write-Log "  -> already a member"
} else {
    Add-LocalGroupMember -Group "docker-users" -Member $TargetUser
    Write-Log "  -> added"
}

# --- Step 5: register TargetUser's one-time auto-deploy trigger ----------------
Write-Log "[5/6] Registering auto-deploy for '$TargetUser' at next logon..."
$deployArgs = "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$WaitDeployScript`" -AddonDir `"$AddonDir`" -PingerSetup `"$PingerSetupExe`" -Namespace $Namespace -Driver $Driver -Memory $Memory -Cpus $Cpus"
$taskName = "PingoK8sDeploy"
$schtasksOut = & schtasks.exe /create /tn $taskName /sc onlogon /ru $TargetUser /rl limited /np /f /tr "powershell.exe $deployArgs" 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Log "  schtasks registration failed ($schtasksOut) -- falling back to a Startup-folder shortcut"
    $startupDir = "C:\Users\$TargetUser\AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Startup"
    if (Test-Path "C:\Users\$TargetUser") {
        New-Item -ItemType Directory -Path $startupDir -Force | Out-Null
        $cmdPath = Join-Path $startupDir "PingoK8sDeploy.cmd"
        $deployArgsWithSelf = $deployArgs + " -StartupShortcut `"$cmdPath`""
        Set-Content -Path $cmdPath -Value "@echo off`r`npowershell.exe $deployArgsWithSelf"
        Write-Log "  -> wrote Startup-folder fallback: $cmdPath"
    } else {
        Write-Log "  -> '$TargetUser' has never logged in (no profile yet), can't place a Startup-folder fallback either."
        Write-Log "     After '$TargetUser' logs in once, run this as them: powershell.exe $deployArgs"
    }
} else {
    Write-Log "  -> scheduled task '$taskName' registered (fires on '$TargetUser' logon, self-removes on success)"
}

# --- Step 6: cleanup -------------------------------------------------------------
Write-Log "[6/6] Cleaning up resume task..."
Unregister-ScheduledTask -TaskName $ResumeTaskName -Confirm:$false -ErrorAction SilentlyContinue
Write-Log "  -> done"

Write-Log ""
Write-Log "=== Admin bootstrap complete ==="
Write-Log "Docker Desktop + WSL2 installed. '$TargetUser' can now use Docker/minikube/pinger-setup with no admin rights."
Write-Log "Log in as '$TargetUser' -- Pingo will deploy automatically (watch $env:LOCALAPPDATA\Pingo\k8s-auto-deploy.log under that account, or the message box it shows on completion)."
Write-Host ""
Write-Host "Admin bootstrap complete. Log in as '$TargetUser' to finish (auto-deploy runs at their next logon)." -ForegroundColor Green
