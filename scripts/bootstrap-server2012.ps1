# Pingo Server 2012/2012 R2 Bootstrap -- one-time, admin-only setup for a
# bare Windows Server 2012 or 2012 R2 box with NOTHING preinstalled (no
# Hyper-V role, no VM).
#
# Neither scripts/bootstrap-server.ps1 (needs WSL2, which requires Server
# 2022+) nor scripts/bootstrap-admin-vm.ps1 (needs Docker Desktop, which
# refuses to install on any Server SKU) can run on 2012/2012 R2 at all --
# WSL doesn't exist yet on that OS generation, and neither does Windows
# Containers (Server 2016+) or a supported Docker-on-Windows path.
#
# What 2012/2012 R2 DOES have, since Server 2008: Hyper-V. This provisions a
# real Ubuntu Linux Generation 1 VM (the only VM generation plain Server
# 2012 supports at all -- Generation 2 wasn't introduced until 2012 R2, so
# Gen1 is also the correct choice for "any version of 2012"), seeded via
# cloud-init (deploy/cloud-init/user-data.yaml) to install real Docker
# Engine and run `pinger-setup k8s deploy` fully unattended at first boot --
# the exact same already-tested command the WSL2-based bundle runs, just
# inside a Hyper-V VM instead of a WSL2 distro. Reboot survival uses Hyper-V's
# own native "start this VM when the host boots" feature
# (-AutomaticStartAction Start) -- simpler than the WSL2 bundle's
# SYSTEM-scheduled-task workaround, since Hyper-V has had this built in
# since its very first version and WSL has no equivalent concept at all.
#
# Run ONCE, elevated, by an administrator. Resumable across the reboot that
# installing the Hyper-V role requires, same mechanism as
# bootstrap-server.ps1/bootstrap-admin-vm.ps1: registers itself as a SYSTEM
# startup task on first run, continues from where it left off on resume.
# Safe to re-run manually too -- every step checks current state first.
#
# Usage (elevated PowerShell):
#   .\bootstrap-server2012.ps1 -PayloadDir .\payload -Yes
#
# payload\ must contain (see scripts\build-server2012-bootstrap.ps1):
#   ubuntu-22.04-hyperv.vhd   (Ubuntu 22.04 cloud image, converted+resized)
#   seed.iso                 (cloud-init NoCloud disc: user-data, meta-data,
#                              and the full offline Docker Engine + k8s-addon
#                              payload, all on one disc)

param(
    [string]$PayloadDir,
    [switch]$Yes,
    [switch]$Resume,               # internal: set by the reboot-resume scheduled task, not by a human
    [string]$VMName = "PingoServer2012",
    [string]$SwitchName = "",      # empty = auto-detect/create
    [int]$Memory = 4096,
    [int]$Cpus = 2,
    [int]$DiskGB = 20
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

$StateDir = "C:\ProgramData\PingoServer2012Bootstrap"
$StateFile = Join-Path $StateDir "state.json"
$LogFile = Join-Path $StateDir "bootstrap.log"
$ResumeTaskName = "PingoServer2012BootstrapResume"
$VMStorageRoot = "C:\Hyper-V\$VMName"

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
# Server SKU only -- Hyper-V IS available on Windows 10/11 client too, but
# this bundle exists specifically for servers the other two bundles can't
# reach; a client machine should use bootstrap-admin-vm.ps1 (Docker Desktop)
# instead, which is a much lighter-weight path there. No version FLOOR is
# enforced beyond "Server SKU with an installable Hyper-V role" -- unlike
# bootstrap-server.ps1's hard 2022+ requirement (WSL2's own technical
# floor), Hyper-V Generation 1 VMs have been stable since Server 2008, so
# there's no equivalent technical reason to gate a specific build number
# here. This is written for and tested against the 2012/2012 R2 case the
# user actually has, but nothing about it assumes an upper bound either.
$osInfo = Get-CimInstance Win32_OperatingSystem
if ($osInfo.ProductType -eq 1) {
    Write-Log "WRONG SCRIPT: this is a Windows client SKU ($($osInfo.Caption)). Use scripts\bootstrap-admin-vm.ps1 (Docker Desktop) instead -- it's a much lighter-weight path there, and this script is for Windows Server only."
    throw "Wrong script for this OS: $($osInfo.Caption) is a client SKU, not Server."
}

# --- Resume support -----------------------------------------------------------
if ($Resume) {
    if (-not (Test-Path $StateFile)) {
        throw "Resumed with -Resume but no state file at $StateFile -- nothing to continue."
    }
    $state = Get-Content -Raw -Path $StateFile | ConvertFrom-Json
    $PayloadDir = $state.payloadDir
    $VMName = $state.vmName
    $SwitchName = $state.switchName
    $Memory = $state.memory
    $Cpus = $state.cpus
    $DiskGB = $state.diskGB
    $Yes = $true
    Write-Log "=== Resumed after reboot (state loaded from $StateFile) ==="
} else {
    if (-not $PayloadDir) {
        throw "Usage: bootstrap-server2012.ps1 -PayloadDir <path> -Yes"
    }
    if (-not $Yes) {
        Write-Host ""
        Write-Host "This will, on THIS server:" -ForegroundColor Yellow
        Write-Host "  1. Install the Hyper-V role (requires a reboot if not already installed)"
        Write-Host "  2. Create a virtual switch if none exists"
        Write-Host "  3. Create a Generation 1 VM ('$VMName') from the offline Ubuntu image"
        Write-Host "  4. Attach the cloud-init seed disc and start the VM -- Docker Engine +"
        Write-Host "     Pingo deploy happen automatically inside it, fully unattended"
        Write-Host "  5. Set the VM to start automatically with the host -- no login required, ever"
        Write-Host ""
        Write-Host "Re-run with -Yes to proceed." -ForegroundColor Yellow
        exit 1
    }
    Write-Log "=== Server2012 bootstrap started (fresh run) ==="
}

if (-not (Test-IsAdmin)) {
    if ($Resume) {
        throw "Resumed task is not running elevated -- check the scheduled task's principal (should be SYSTEM/highest)."
    }
    Write-Log "Not elevated -- relaunching with UAC prompt..."
    $argList = @(
        "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "`"$PSCommandPath`"",
        "-PayloadDir", "`"$PayloadDir`"", "-Yes",
        "-VMName", $VMName, "-SwitchName", "`"$SwitchName`"", "-Memory", $Memory, "-Cpus", $Cpus, "-DiskGB", $DiskGB
    )
    Start-Process powershell.exe -Verb RunAs -ArgumentList $argList -Wait
    exit $LASTEXITCODE
}

# Resolve payload paths now that PayloadDir is final (from either source).
$PayloadDir = (Resolve-Path $PayloadDir).Path
$BaseVhd = Join-Path $PayloadDir "ubuntu-22.04-hyperv.vhd"
$SeedIso = Join-Path $PayloadDir "seed.iso"
foreach ($p in @($BaseVhd, $SeedIso)) {
    if (-not (Test-Path $p)) { throw "Missing expected payload item (payload dir incomplete or wrong -PayloadDir): $p" }
}

# Persist params so a SYSTEM-context resume can recover them.
@{
    payloadDir = $PayloadDir
    vmName     = $VMName
    switchName = $SwitchName
    memory     = $Memory
    cpus       = $Cpus
    diskGB     = $DiskGB
} | ConvertTo-Json | Set-Content -Path $StateFile

# --- Step 1: Hyper-V role -------------------------------------------------------
# Server uses the ServerManager module (Get-WindowsFeature/Install-WindowsFeature),
# NOT client Windows's DISM-based Get-WindowsOptionalFeature/Enable-WindowsOptionalFeature
# that bootstrap-server.ps1/bootstrap-admin-vm.ps1 use -- a real, deliberate
# difference for the Server context this script targets, not an oversight.
Write-Log "[1/6] Checking the Hyper-V role..."
$hvFeature = Get-WindowsFeature -Name Hyper-V
if ($hvFeature.InstallState -ne "Installed") {
    if ($Resume) {
        throw "Resumed after the Hyper-V-install reboot, but the role still isn't Installed (state=$($hvFeature.InstallState)). Installation failed or a second reboot is needed -- check manually."
    }
    Write-Log "  Installing Hyper-V role + management tools (requires a reboot)..."
    $result = Install-WindowsFeature -Name Hyper-V -IncludeManagementTools

    if ($result.RestartNeeded -eq "Yes" -or -not $result.Success) {
        Write-Log "  Registering resume task ($ResumeTaskName) to continue after reboot..."
        $action = New-ScheduledTaskAction -Execute "powershell.exe" -Argument "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$PSCommandPath`" -Resume"
        $trigger = New-ScheduledTaskTrigger -AtStartup
        $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
        Register-ScheduledTask -TaskName $ResumeTaskName -Action $action -Trigger $trigger -Principal $principal -Force -ErrorAction Stop | Out-Null
        if (-not (Get-ScheduledTask -TaskName $ResumeTaskName -ErrorAction SilentlyContinue)) {
            throw "Register-ScheduledTask for '$ResumeTaskName' did not actually create the task -- rebooting now would strand this bootstrap mid-way with nothing to resume it. Not rebooting."
        }

        Write-Log "  Rebooting in 30 seconds to complete the Hyper-V role install (run 'shutdown /a' to cancel)..."
        & shutdown.exe /r /t 30 /c "Pingo server2012 bootstrap: rebooting to finish installing Hyper-V. Setup resumes automatically on restart."
        exit 0
    }
    Write-Log "  -> installed, no reboot required"
} else {
    Write-Log "  -> already installed"
}

# --- Step 2: virtual switch -------------------------------------------------------
Write-Log "[2/6] Checking for a Hyper-V virtual switch..."
if ($SwitchName) {
    if (-not (Get-VMSwitch -Name $SwitchName -ErrorAction SilentlyContinue)) {
        throw "Requested switch '$SwitchName' does not exist. Create it first, or omit -SwitchName to auto-detect/create one."
    }
    Write-Log "  -> using requested switch '$SwitchName'"
} else {
    $existing = Get-VMSwitch -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($existing) {
        $SwitchName = $existing.Name
        Write-Log "  -> using existing switch '$SwitchName'"
    } else {
        $physicalNic = Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq "Up" } | Select-Object -First 1
        $SwitchName = "PingoExternal"
        if ($physicalNic) {
            Write-Log "  Creating an External switch on '$($physicalNic.Name)'..."
            New-VMSwitch -Name $SwitchName -NetAdapterName $physicalNic.Name -AllowManagementOS $true | Out-Null
        } else {
            Write-Log "  No connected physical NIC found -- creating an Internal switch instead (VM will be reachable from this host only, not the wider network)."
            $SwitchName = "PingoInternal"
            New-VMSwitch -Name $SwitchName -SwitchType Internal | Out-Null
        }
        Write-Log "  -> created '$SwitchName'"
    }
}

# --- Step 3: create the VM ----------------------------------------------------------
Write-Log "[3/6] Checking VM '$VMName'..."
$vm = Get-VM -Name $VMName -ErrorAction SilentlyContinue
if ($vm) {
    Write-Log "  -> already exists, skipping creation"
} else {
    New-Item -ItemType Directory -Path $VMStorageRoot -Force | Out-Null
    $vmVhd = Join-Path $VMStorageRoot "$VMName.vhd"
    # Never boot directly from the payload's own copy of the VHD -- matches
    # the "don't mutate the shipped artifact" approach the other bundles
    # already follow (e.g. the WSL2 bundle never runs pinger-setup out of
    # the extracted payload directory either).
    Write-Log "  Copying base VHD into VM storage ($vmVhd)..."
    Copy-Item -Path $BaseVhd -Destination $vmVhd -Force
    Write-Log "  Resizing to ${DiskGB}GB (cloud-init's growpart module expands the filesystem into it at first boot)..."
    Resize-VHD -Path $vmVhd -SizeBytes ([int64]$DiskGB * 1GB)

    Write-Log "  Creating Generation 1 VM (the only generation plain Server 2012 supports; also works on 2012 R2 and later)..."
    New-VM -Name $VMName -Generation 1 -MemoryStartupBytes ([int64]$Memory * 1MB) -VHDPath $vmVhd -SwitchName $SwitchName | Out-Null
    Set-VMProcessor -VMName $VMName -Count $Cpus
    # DVD drive for the cloud-init seed disc -- Gen1 VMs attach it on the
    # IDE controller, same as the boot VHD.
    Add-VMDvdDrive -VMName $VMName -Path $SeedIso | Out-Null
    # KVP Data Exchange (used below to discover the guest's IP without any
    # network path needing to exist yet) needs this integration service
    # enabled -- on by default for a new VM, set explicitly so a re-run
    # against an already-existing VM (skipped above) can't silently miss it.
    Enable-VMIntegrationService -VMName $VMName -Name "Key-Value Pair Exchange" -ErrorAction SilentlyContinue
    Write-Log "  -> VM created ($Memory MB / $Cpus vCPU / ${DiskGB}GB disk, switch '$SwitchName')"
}

# --- Step 4: boot-time autostart, zero login ------------------------------------
# Hyper-V's own native "start this VM when the host boots" feature -- no
# scheduled task needed at all, unlike the WSL2 bundle (which needed one
# specifically because WSL has no equivalent built-in concept). This has
# been in Hyper-V since its very first version.
Write-Log "[4/6] Setting automatic start action..."
Set-VM -Name $VMName -AutomaticStartAction Start -AutomaticStartDelay 0
Write-Log "  -> VM will start automatically on every host boot"

# --- Step 5: start the VM and discover its IP -------------------------------------
Write-Log "[5/6] Starting the VM..."
if ((Get-VM -Name $VMName).State -ne "Running") {
    Start-VM -Name $VMName
}
Write-Log "  Waiting for the guest to report its IP address (KVP Data Exchange)..."
$deadline = (Get-Date).AddMinutes(5)
$ip = $null
while ((Get-Date) -lt $deadline) {
    $addrs = (Get-VMNetworkAdapter -VMName $VMName).IPAddresses | Where-Object { $_ -match '^\d+\.\d+\.\d+\.\d+$' }
    if ($addrs) { $ip = $addrs | Select-Object -First 1; break }
    Start-Sleep -Seconds 5
}
if (-not $ip) {
    throw "VM started but never reported an IP address via KVP within 5 minutes. Check manually: Get-VMNetworkAdapter -VMName $VMName, or connect to the VM console (vmconnect) to check network config."
}
Write-Log "  -> guest IP: $ip"

# --- Step 6: wait for the deploy to finish -------------------------------------
# cloud-init's runcmd (deploy/cloud-init/user-data.yaml) runs once at first
# boot: installs Docker Engine, runs `pinger-setup k8s deploy`, sets
# minikube's container to --restart=unless-stopped. This can take several
# minutes (image loading, k8s rollouts) -- poll /healthz the same way every
# other bundle in this project does rather than assuming a fixed wait.
Write-Log "[6/6] Waiting for Pingo to become healthy (first-boot provisioning can take several minutes)..."
$baseURL = "http://${ip}:30080"
$deadline = (Get-Date).AddMinutes(20)
$healthy = $false
while ((Get-Date) -lt $deadline) {
    try {
        $resp = Invoke-WebRequest -Uri "$baseURL/healthz" -UseBasicParsing -TimeoutSec 5 -ErrorAction Stop
        if ($resp.StatusCode -eq 200) { $healthy = $true; break }
    } catch { }
    Start-Sleep -Seconds 10
}

Write-Log "  Cleaning up resume task (if it exists)..."
Unregister-ScheduledTask -TaskName $ResumeTaskName -Confirm:$false -ErrorAction SilentlyContinue

Write-Log ""
if ($healthy) {
    Write-Log "=== Server2012 bootstrap complete ==="
    Write-Log "Pingo is running via minikube inside the '$VMName' Hyper-V VM, on real Docker Engine."
    Write-Log "Reachable at: $baseURL"
    Write-Log "It will come back automatically after any host reboot -- no login, no manual restart, ever."
    Write-Host ""
    Write-Host "Server2012 bootstrap complete. Pingo is running at $baseURL and will survive reboots with zero login." -ForegroundColor Green
} else {
    Write-Log "=== Server2012 bootstrap: VM is up but Pingo did not become healthy within 20 minutes ==="
    Write-Log "The VM itself started successfully and cloud-init's provisioning log is at /var/log/pingo-bootstrap.log inside the guest -- connect via 'vmconnect' or the Hyper-V Manager console to check it."
    Write-Host ""
    Write-Host "VM started, but Pingo did not report healthy in time. Check /var/log/pingo-bootstrap.log inside the VM (console: vmconnect)." -ForegroundColor Yellow
}
