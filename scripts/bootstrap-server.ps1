# Pingo Server Bootstrap -- one-time, admin-only setup for a bare Windows
# SERVER with NOTHING preinstalled (no Docker, no WSL2, no Hyper-V features).
#
# This is the "Windows Server needs a different (Hyper-V-container) path"
# gap docs/offline-installer-admin-bootstrap.md deliberately left open --
# that bundle installs Docker Desktop, which (a) refuses to install on
# Server SKUs at the installer level, and (b) even where it does run
# (client SKUs) is a per-user tray app that needs someone logged in.
# Neither is acceptable for a server.
#
# Instead this imports a real Ubuntu WSL2 distro, enables systemd inside it
# (WSL2 has supported systemd since Server 2022 / Windows 11), installs real
# Docker Engine (dockerd as a systemd service, NOT Docker Desktop) offline
# from vendored .deb packages, runs `pinger-setup k8s deploy` (the Linux
# build, same already-tested command the client-SKU bundle's
# wait-and-deploy.ps1 runs) inside that distro against that real Docker
# Engine, and registers a SYSTEM-context "At startup" scheduled task (NOT
# "At logon" -- the whole point) that boots the WSL2 distro non-interactively
# on every server reboot. systemd then brings dockerd back up on its own,
# and minikube's container (explicitly given --restart=unless-stopped by
# this script -- confirmed by live testing that minikube itself does NOT set
# any restart policy by default, so skipping this step would silently break
# the one property this whole bundle exists for) brings the cluster back
# once dockerd is up. No one ever needs to log in, ever.
#
# Run ONCE, elevated, by an administrator. Resumable across the reboot that
# enabling WSL2/VirtualMachinePlatform requires, same mechanism as
# bootstrap-admin-vm.ps1: registers itself as a SYSTEM startup task on first
# run, continues from where it left off on resume. Safe to re-run manually
# too -- every step checks current state before acting.
#
# Usage (elevated PowerShell):
#   .\bootstrap-server.ps1 -PayloadDir .\payload -Yes
#
# payload\ must contain (see scripts\build-server-bootstrap.ps1):
#   wsl-rootfs\ubuntu-22.04-server-cloudimg-amd64-root.tar.xz
#   docker-engine-debs\  (docker-ce*.deb containerd.io*.deb docker-buildx-plugin*.deb
#                         docker-compose-plugin*.deb docker-ce-rootless-extras*.deb pigz*.deb)
#   pinger-setup                (Linux binary)
#   pingo-k8s-addon-linux-amd64.tar

param(
    [string]$PayloadDir,
    [switch]$Yes,
    [switch]$Resume,               # internal: set by the reboot-resume scheduled task, not by a human
    [string]$DistroName = "PingoServer",
    [string]$Namespace = "pingo",
    [string]$Driver = "docker",
    [int]$Memory = 4096,
    [int]$Cpus = 2
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

$StateDir = "C:\ProgramData\PingoServerBootstrap"
$StateFile = Join-Path $StateDir "state.json"
$LogFile = Join-Path $StateDir "bootstrap.log"
$ResumeTaskName = "PingoServerBootstrapResume"
$BootTaskName = "PingoServerAutostart"
$DistroInstallDir = "C:\WSL\$DistroName"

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

# Converts a Windows path (C:\foo\bar) to how WSL2 sees it under its
# automatic drive mount (/mnt/c/foo/bar) -- used to hand payload files to
# `wsl -d ... --` commands without copying them into the distro first.
function ConvertTo-WslPath([string]$WinPath) {
    $resolved = (Resolve-Path $WinPath).Path
    $drive = $resolved.Substring(0, 1).ToLower()
    $rest = $resolved.Substring(2) -replace '\\', '/'
    return "/mnt/$drive$rest"
}

function Invoke-Wsl {
    param([string[]]$Args)
    & wsl.exe -d $DistroName -- @Args
    if ($LASTEXITCODE -ne 0) { throw "wsl -d $DistroName -- $($Args -join ' ') failed (exit $LASTEXITCODE)" }
}

# --- OS support guard -----------------------------------------------------------
# The mirror image of bootstrap-admin-vm.ps1's guard: that script refuses
# Server SKUs, this one requires one. Windows Server 2022 (build 20348) is
# where Microsoft's WSL2 support actually lands -- Server 2019 predates it.
$osInfo = Get-CimInstance Win32_OperatingSystem
if ($osInfo.ProductType -eq 1) {
    Write-Log "WRONG SCRIPT: this is a Windows client SKU ($($osInfo.Caption)). Use scripts\bootstrap-admin-vm.ps1 (Docker Desktop) instead -- this script is for Windows Server only."
    throw "Wrong script for this OS: $($osInfo.Caption) is a client SKU, not Server."
}
if ([int]$osInfo.BuildNumber -lt 20348) {
    Write-Log "UNSUPPORTED: $($osInfo.Caption) build $($osInfo.BuildNumber) predates Windows Server 2022 (build 20348), where Microsoft's WSL2 support starts."
    throw "Unsupported OS build: $($osInfo.Caption) build $($osInfo.BuildNumber) cannot reliably run WSL2. Windows Server 2022 or later is required."
}

# --- Resume support -----------------------------------------------------------
if ($Resume) {
    if (-not (Test-Path $StateFile)) {
        throw "Resumed with -Resume but no state file at $StateFile -- nothing to continue."
    }
    $state = Get-Content -Raw -Path $StateFile | ConvertFrom-Json
    $PayloadDir = $state.payloadDir
    $DistroName = $state.distroName
    $Namespace = $state.namespace
    $Driver = $state.driver
    $Memory = $state.memory
    $Cpus = $state.cpus
    $Yes = $true
    Write-Log "=== Resumed after reboot (state loaded from $StateFile) ==="
} else {
    if (-not $PayloadDir) {
        throw "Usage: bootstrap-server.ps1 -PayloadDir <path> -Yes"
    }
    if (-not $Yes) {
        Write-Host ""
        Write-Host "This will, on THIS server:" -ForegroundColor Yellow
        Write-Host "  1. Enable Windows features: Microsoft-Windows-Subsystem-Linux, VirtualMachinePlatform"
        Write-Host "  2. Reboot automatically if those features were not already enabled"
        Write-Host "  3. Import a real Ubuntu 22.04 WSL2 distro ('$DistroName') from the offline payload"
        Write-Host "  4. Enable systemd inside it and install real Docker Engine (not Docker Desktop) offline"
        Write-Host "  5. Deploy Pingo via minikube inside that distro"
        Write-Host "  6. Register a SYSTEM 'At startup' task so it all comes back with NO login required, ever"
        Write-Host ""
        Write-Host "Re-run with -Yes to proceed." -ForegroundColor Yellow
        exit 1
    }
    Write-Log "=== Server bootstrap started (fresh run) ==="
}

if (-not (Test-IsAdmin)) {
    if ($Resume) {
        throw "Resumed task is not running elevated -- check the scheduled task's principal (should be SYSTEM/highest)."
    }
    Write-Log "Not elevated -- relaunching with UAC prompt..."
    $argList = @(
        "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "`"$PSCommandPath`"",
        "-PayloadDir", "`"$PayloadDir`"", "-Yes",
        "-DistroName", $DistroName, "-Namespace", $Namespace, "-Driver", $Driver, "-Memory", $Memory, "-Cpus", $Cpus
    )
    Start-Process powershell.exe -Verb RunAs -ArgumentList $argList -Wait
    exit $LASTEXITCODE
}

# Resolve payload paths now that PayloadDir is final (from either source).
$PayloadDir = (Resolve-Path $PayloadDir).Path
$RootfsTar = Get-ChildItem (Join-Path $PayloadDir "wsl-rootfs") -Filter "*.tar.xz" | Select-Object -First 1
$DebDir = Join-Path $PayloadDir "docker-engine-debs"
$PingerSetupLinux = Join-Path $PayloadDir "pinger-setup"
$K8sAddonTar = Get-ChildItem $PayloadDir -Filter "pingo-k8s-addon-*-linux-amd64.tar" | Select-Object -First 1

foreach ($p in @($RootfsTar.FullName, $DebDir, $PingerSetupLinux, $K8sAddonTar.FullName)) {
    # $RootfsTar/$K8sAddonTar come from Get-ChildItem (FileInfo objects) --
    # .FullName above is required, not cosmetic: Test-Path on a bare FileInfo
    # object stringifies via .ToString(), which for FileInfo returns just
    # the file's Name, not its full path, so it silently resolves against
    # the current working directory instead and reports a false "missing"
    # (confirmed by reproduction).
    if (-not $p -or -not (Test-Path $p)) { throw "Missing expected payload item (payload dir incomplete or wrong -PayloadDir): $p" }
}

# Persist params so a SYSTEM-context resume can recover them.
@{
    payloadDir = $PayloadDir
    distroName = $DistroName
    namespace  = $Namespace
    driver     = $Driver
    memory     = $Memory
    cpus       = $Cpus
} | ConvertTo-Json | Set-Content -Path $StateFile

# --- Step 1: Windows features (WSL2 + VirtualMachinePlatform) -----------------
Write-Log "[1/7] Checking Windows features..."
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
    # See the Step 7 boot-task registration below for why -ErrorAction Stop
    # plus a readback both matter here, not just one or the other.
    Register-ScheduledTask -TaskName $ResumeTaskName -Action $action -Trigger $trigger -Principal $principal -Force -ErrorAction Stop | Out-Null
    if (-not (Get-ScheduledTask -TaskName $ResumeTaskName -ErrorAction SilentlyContinue)) {
        throw "Register-ScheduledTask for '$ResumeTaskName' did not actually create the task -- rebooting now would strand this bootstrap mid-way with nothing to resume it. Not rebooting."
    }

    Write-Log "  Rebooting in 30 seconds to apply the feature change (run 'shutdown /a' to cancel)..."
    & shutdown.exe /r /t 30 /c "Pingo server bootstrap: rebooting to enable WSL2 features. Setup resumes automatically on restart."
    exit 0
}
Write-Log "  -> WSL2 + VirtualMachinePlatform already enabled"
& wsl.exe --set-default-version 2 2>&1 | ForEach-Object { Write-Log "  wsl: $_" }

# --- Step 2: import the WSL2 distro --------------------------------------------
Write-Log "[2/7] Checking WSL2 distro '$DistroName'..."
$existing = (& wsl.exe -l -q) -replace "`0", ""
if ($existing -contains $DistroName) {
    Write-Log "  -> already imported, skipping"
} else {
    New-Item -ItemType Directory -Path $DistroInstallDir -Force | Out-Null
    Write-Log "  Importing from $($RootfsTar.FullName)..."
    & wsl.exe --import $DistroName $DistroInstallDir $RootfsTar.FullName --version 2
    if ($LASTEXITCODE -ne 0) { throw "wsl --import failed (exit $LASTEXITCODE)" }
    Write-Log "  -> imported"
}

# --- Step 3: enable systemd -----------------------------------------------------
Write-Log "[3/7] Checking systemd is enabled inside '$DistroName'..."
$pid1 = (& wsl.exe -d $DistroName -- ps -p 1 -o comm=).Trim()
if ($pid1 -eq "systemd") {
    Write-Log "  -> already running under systemd"
} else {
    Write-Log "  Writing /etc/wsl.conf (systemd=true) and restarting the distro to apply..."
    & wsl.exe -d $DistroName -- bash -c "printf '[boot]\nsystemd=true\n' > /etc/wsl.conf"
    & wsl.exe --terminate $DistroName
    Start-Sleep -Seconds 2
    $pid1 = (& wsl.exe -d $DistroName -- ps -p 1 -o comm=).Trim()
    if ($pid1 -ne "systemd") { throw "systemd did not become PID 1 after enabling it and restarting the distro (got '$pid1')." }
    Write-Log "  -> systemd is now PID 1"
}

# --- Step 4: real Docker Engine (not Docker Desktop), offline -----------------
Write-Log "[4/7] Checking Docker Engine inside '$DistroName'..."
$dockerActive = (& wsl.exe -d $DistroName -- systemctl is-active docker 2>$null).Trim()
if ($dockerActive -eq "active") {
    Write-Log "  -> already installed and running"
} else {
    $wslDebDir = ConvertTo-WslPath $DebDir
    Write-Log "  Installing offline .deb packages from $DebDir..."
    & wsl.exe -d $DistroName -- bash -c "apt-get install -y $wslDebDir/*.deb"
    if ($LASTEXITCODE -ne 0) { throw "Docker Engine .deb install failed (exit $LASTEXITCODE)" }
    $dockerActive = (& wsl.exe -d $DistroName -- systemctl is-active docker 2>$null).Trim()
    if ($dockerActive -ne "active") { throw "docker.service is not active after install (got '$dockerActive'). Check: wsl -d $DistroName -- systemctl status docker" }
    Write-Log "  -> Docker Engine installed and running (real dockerd, not Docker Desktop)"
}

# --- Step 5: deploy Pingo via minikube -------------------------------------------
Write-Log "[5/7] Deploying Pingo (pinger-setup k8s deploy) inside '$DistroName'..."
$remoteWorkDir = "/root/pingo-server"
& wsl.exe -d $DistroName -- mkdir -p "$remoteWorkDir/k8s-addon"
$wslPingerSetup = ConvertTo-WslPath $PingerSetupLinux
$wslK8sAddonTar = ConvertTo-WslPath $K8sAddonTar.FullName
& wsl.exe -d $DistroName -- bash -c "cp $wslPingerSetup $remoteWorkDir/pinger-setup && chmod +x $remoteWorkDir/pinger-setup"
if ($LASTEXITCODE -ne 0) { throw "copying pinger-setup into the distro failed" }
& wsl.exe -d $DistroName -- bash -c "tar xf $wslK8sAddonTar -C $remoteWorkDir/k8s-addon"
if ($LASTEXITCODE -ne 0) { throw "extracting the k8s add-on inside the distro failed" }

& wsl.exe -d $DistroName -- bash -c "cd $remoteWorkDir && ./pinger-setup k8s deploy --addon-dir k8s-addon --namespace $Namespace --driver $Driver --memory $Memory --cpus $Cpus --yes"
if ($LASTEXITCODE -ne 0) { throw "pinger-setup k8s deploy failed (exit $LASTEXITCODE) -- check inside the distro: wsl -d $DistroName" }
Write-Log "  -> deployed"

# --- Step 6: make it actually survive a reboot ------------------------------------
# Confirmed by live testing: minikube's docker driver does NOT set any
# restart policy on its own container. Without this, dockerd restarting
# after a reboot brings itself back (systemd handles that) but NOT the
# minikube container or anything running inside it -- silently defeating
# the entire point of this bundle. This is the single most important line
# in this script.
Write-Log "[6/7] Setting minikube's container to auto-restart with dockerd..."
& wsl.exe -d $DistroName -- docker update --restart=unless-stopped minikube
if ($LASTEXITCODE -ne 0) { throw "docker update --restart=unless-stopped minikube failed" }
Write-Log "  -> restart policy set"

# --- Step 7: boot-time autostart, zero login ------------------------------------
Write-Log "[7/7] Registering boot-time autostart (no login required)..."
$existingTask = Get-ScheduledTask -TaskName $BootTaskName -ErrorAction SilentlyContinue
if ($existingTask) {
    Write-Log "  -> already registered"
} else {
    # "true" is enough -- booting the distro at all is what matters; wsl.conf's
    # systemd=true then brings up dockerd on its own, and the container
    # restart policy from Step 6 brings the cluster back once dockerd is up.
    # "At startup", NOT "At logon": that's the entire reason this script
    # exists instead of just reusing bootstrap-admin-vm.ps1's approach.
    $action = New-ScheduledTaskAction -Execute "wsl.exe" -Argument "-d $DistroName -- true"
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
    # Register-ScheduledTask is a CIM-backed cmdlet: confirmed by
    # reproduction that its own errors (e.g. "Access is denied" when not
    # truly elevated) do NOT reliably stop the script even under
    # $ErrorActionPreference = "Stop" the way a normal cmdlet's would, and
    # execution fell through to logging success anyway. -ErrorAction Stop
    # forces the terminating behavior explicitly; the Get-ScheduledTask
    # readback afterward is the real guarantee -- it's what actually caught
    # this in testing, since the exception alone didn't.
    Register-ScheduledTask -TaskName $BootTaskName -Action $action -Trigger $trigger -Principal $principal -Description "Boots the Pingo WSL2 distro at Windows startup, no login required -- see scripts/bootstrap-server.ps1" -ErrorAction Stop | Out-Null
    if (-not (Get-ScheduledTask -TaskName $BootTaskName -ErrorAction SilentlyContinue)) {
        throw "Register-ScheduledTask for '$BootTaskName' did not actually create the task (readback found nothing) -- Pingo will NOT survive a reboot until this is fixed. Confirm this script is truly running elevated as SYSTEM-capable (a UAC-elevated admin token, not just a local admin group membership check)."
    }
    Write-Log "  -> registered ($BootTaskName, triggers at startup, SYSTEM context)"
}

Write-Log "  Cleaning up resume task (if it exists)..."
Unregister-ScheduledTask -TaskName $ResumeTaskName -Confirm:$false -ErrorAction SilentlyContinue

$ip = (& wsl.exe -d $DistroName -- bash -c "$remoteWorkDir/k8s-addon/minikube ip").Trim()
Write-Log ""
Write-Log "=== Server bootstrap complete ==="
Write-Log "Pingo is running via minikube inside the '$DistroName' WSL2 distro, on real Docker Engine (not Docker Desktop)."
Write-Log "Reachable at: http://${ip}:30080 (see docs/offline-installer-vm-verification.md for the NodePort/tunnel caveat if that's not directly reachable from outside this host)."
Write-Log "It will come back automatically after any reboot -- no login, no manual restart, ever."
Write-Host ""
Write-Host "Server bootstrap complete. Pingo is running and will survive reboots with zero login." -ForegroundColor Green
