param(
    [int]$WarnVhdxSizeGB = 50,
    [int]$BuildCacheMaxAgeHours = 168,
    [switch]$PruneAnonymousVolumes
)

$ErrorActionPreference = "Stop"
$DockerVhdx = Join-Path $env:LOCALAPPDATA "Docker\wsl\disk\docker_data.vhdx"
$RunDir = Join-Path (Split-Path -Parent $PSScriptRoot) ".run"
$LogFile = Join-Path $RunDir "docker-storage-maintenance.log"
$LogMaxBytes = 10MB

New-Item -ItemType Directory -Path $RunDir -Force | Out-Null

function Write-MaintenanceLog {
    param([string]$Message)

    # Log is appended to forever across runs; rotate it the same way NSSM
    # rotates service logs so scripts/cleanup-logs.ps1 can bound its size.
    if ((Test-Path -LiteralPath $LogFile) -and (Get-Item -LiteralPath $LogFile).Length -ge $LogMaxBytes) {
        $rotated = "$LogFile-$([DateTime]::Now.ToString('yyyyMMddHHmmss'))"
        Rename-Item -LiteralPath $LogFile -NewName (Split-Path -Leaf $rotated) -ErrorAction SilentlyContinue
    }

    $line = "{0} {1}" -f [DateTime]::Now.ToString("yyyy-MM-dd HH:mm:ss"), $Message
    Add-Content -LiteralPath $LogFile -Value $line -Encoding UTF8
    Write-Host $line
}

function Invoke-DockerLogged {
    param(
        [Parameter(Mandatory = $true)][string[]]$Arguments,
        [switch]$DiscardOutput
    )

    $previousPreference = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $output = & docker.exe @Arguments 2>&1 | Out-String
        $exitCode = $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $previousPreference
    }

    if (-not $DiscardOutput -and $output) {
        Add-Content -LiteralPath $LogFile -Value $output.TrimEnd() -Encoding UTF8
    }
    if ($exitCode -ne 0) {
        throw "docker $($Arguments -join ' ') failed with exit code $exitCode"
    }
    return $output
}

if (-not (Get-Command docker.exe -ErrorAction SilentlyContinue)) {
    Write-MaintenanceLog "Docker CLI is unavailable; skipping cleanup."
    exit 0
}

try {
    try {
        [void](Invoke-DockerLogged -Arguments @("info") -DiscardOutput)
    } catch {
        Write-MaintenanceLog "Docker Desktop is not running; skipping cleanup."
        exit 0
    }

    Write-MaintenanceLog "Pruning dangling images."
    [void](Invoke-DockerLogged -Arguments @("image", "prune", "-f"))

    Write-MaintenanceLog "Pruning build cache unused for more than $BuildCacheMaxAgeHours hours."
    [void](Invoke-DockerLogged -Arguments @(
        "builder", "prune", "-f", "--filter", "until=${BuildCacheMaxAgeHours}h"
    ))

    if ($PruneAnonymousVolumes) {
        Write-MaintenanceLog "Pruning unused anonymous volumes."
        [void](Invoke-DockerLogged -Arguments @("volume", "prune", "-f"))
    }

    $summary = Invoke-DockerLogged -Arguments @("system", "df", "--format", "{{json .}}") -DiscardOutput
    Add-Content -LiteralPath $LogFile -Value $summary -Encoding UTF8
} catch {
    Write-MaintenanceLog "Cleanup failed: $($_.Exception.Message)"
    exit 1
}

if (Test-Path -LiteralPath $DockerVhdx) {
    $sizeGB = [math]::Round((Get-Item -LiteralPath $DockerVhdx).Length / 1GB, 2)
    Write-MaintenanceLog "Docker VHDX size is ${sizeGB} GB."
    if ($sizeGB -ge $WarnVhdxSizeGB) {
        Write-MaintenanceLog "WARNING: Docker VHDX exceeds ${WarnVhdxSizeGB} GB; run compact-docker-vhdx.ps1."
        exit 2
    }
}

exit 0
