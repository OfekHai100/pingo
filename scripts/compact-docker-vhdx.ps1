param(
    [string]$VhdxPath = (Join-Path $env:LOCALAPPDATA "Docker\wsl\disk\docker_data.vhdx"),
    [switch]$SkipDockerRestart
)

$ErrorActionPreference = "Stop"
$VhdxPath = [IO.Path]::GetFullPath($VhdxPath)
$ExpectedDockerRoot = [IO.Path]::GetFullPath((Join-Path $env:LOCALAPPDATA "Docker\wsl\disk"))

if (-not $VhdxPath.StartsWith($ExpectedDockerRoot, [StringComparison]::OrdinalIgnoreCase)) {
    throw "Refusing to compact a VHDX outside Docker's WSL disk directory: $VhdxPath"
}
if (-not (Test-Path -LiteralPath $VhdxPath)) {
    throw "Docker VHDX not found: $VhdxPath"
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
$isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    $arguments = @(
        "-NoProfile",
        "-ExecutionPolicy", "Bypass",
        "-File", "`"$PSCommandPath`"",
        "-VhdxPath", "`"$VhdxPath`""
    )
    if ($SkipDockerRestart) {
        $arguments += "-SkipDockerRestart"
    }
    $elevated = Start-Process powershell.exe -Verb RunAs -ArgumentList $arguments -Wait -PassThru
    exit $elevated.ExitCode
}

$beforeBytes = (Get-Item -LiteralPath $VhdxPath).Length
$diskpartScript = Join-Path $env:TEMP "pingo-compact-docker-vhdx.txt"
$diskpartLog = Join-Path (Split-Path -Parent $PSScriptRoot) ".run\docker-vhdx-compact.log"

New-Item -ItemType Directory -Path (Split-Path -Parent $diskpartLog) -Force | Out-Null

try {
    docker desktop stop | Out-Null
    & wsl.exe --shutdown
    Start-Sleep -Seconds 3

    @"
select vdisk file="$VhdxPath"
compact vdisk
exit
"@ | Set-Content -LiteralPath $diskpartScript -Encoding ASCII

    & diskpart.exe /s $diskpartScript *> $diskpartLog
    if ($LASTEXITCODE -ne 0) {
        throw "DiskPart compaction failed. See $diskpartLog"
    }
} finally {
    Remove-Item -LiteralPath $diskpartScript -Force -ErrorAction SilentlyContinue
    if (-not $SkipDockerRestart) {
        docker desktop start | Out-Null
    }
}

$afterBytes = (Get-Item -LiteralPath $VhdxPath).Length
$reclaimedBytes = [math]::Max(0, $beforeBytes - $afterBytes)
Write-Host ("Docker VHDX compacted: {0:N2} GB -> {1:N2} GB; reclaimed {2:N2} GB" -f
    ($beforeBytes / 1GB), ($afterBytes / 1GB), ($reclaimedBytes / 1GB))
