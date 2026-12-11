function Get-PingoRunDirectory {
    param(
        [Parameter(Mandatory = $true)][string]$WorkspaceRoot,
        [string]$RunDirectory
    )

    if ($RunDirectory) {
        return [IO.Path]::GetFullPath($RunDirectory)
    }
    return Join-Path ([IO.Path]::GetFullPath($WorkspaceRoot)) ".run"
}

function Write-PingoProcessFile {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][int]$ProcessId,
        [Parameter(Mandatory = $true)][string]$WorkspaceRoot,
        [string]$RunDirectory
    )

    $resolvedRoot = [IO.Path]::GetFullPath($WorkspaceRoot).TrimEnd('\')
    $process = Get-CimInstance Win32_Process -Filter "ProcessId=$ProcessId" -ErrorAction Stop
    if (-not $process.CommandLine -or $process.CommandLine.IndexOf($resolvedRoot, [StringComparison]::OrdinalIgnoreCase) -lt 0) {
        throw "Refusing to record process $ProcessId because its command line does not identify workspace $resolvedRoot"
    }

    $runDir = Get-PingoRunDirectory -WorkspaceRoot $resolvedRoot -RunDirectory $RunDirectory
    New-Item -ItemType Directory -Path $runDir -Force | Out-Null

    $metadata = [ordered]@{
        name               = $Name
        pid                = $ProcessId
        executable_path    = $process.ExecutablePath
        command_line       = $process.CommandLine
        workspace_root     = $resolvedRoot
        process_created_at = $process.CreationDate.ToUniversalTime().ToString("o")
        recorded_at        = [DateTime]::UtcNow.ToString("o")
    }

    $metadata |
        ConvertTo-Json |
        Set-Content -LiteralPath (Join-Path $runDir "$Name.pid") -Encoding UTF8
}

function Remove-PingoProcessFile {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][string]$WorkspaceRoot,
        [string]$RunDirectory
    )

    $runDir = Get-PingoRunDirectory -WorkspaceRoot $WorkspaceRoot -RunDirectory $RunDirectory
    Remove-Item -LiteralPath (Join-Path $runDir "$Name.pid") -Force -ErrorAction SilentlyContinue
}

function Stop-PingoProcessTree {
    param([Parameter(Mandatory = $true)][int]$ProcessId)

    $processes = @(Get-CimInstance Win32_Process -ErrorAction SilentlyContinue)
    $pending = [Collections.Generic.Stack[int]]::new()
    $descendants = [Collections.Generic.List[int]]::new()
    $pending.Push($ProcessId)

    while ($pending.Count -gt 0) {
        $parentId = $pending.Pop()
        foreach ($child in $processes | Where-Object { $_.ParentProcessId -eq $parentId }) {
            $descendants.Add([int]$child.ProcessId)
            $pending.Push([int]$child.ProcessId)
        }
    }

    for ($i = $descendants.Count - 1; $i -ge 0; $i--) {
        Stop-Process -Id $descendants[$i] -Force -ErrorAction SilentlyContinue
    }
    Stop-Process -Id $ProcessId -Force -ErrorAction SilentlyContinue
}

function Stop-PingoManagedProcess {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][string]$WorkspaceRoot,
        [string]$RunDirectory
    )

    $resolvedRoot = [IO.Path]::GetFullPath($WorkspaceRoot).TrimEnd('\')
    $runDir = Get-PingoRunDirectory -WorkspaceRoot $resolvedRoot -RunDirectory $RunDirectory
    $pidFile = Join-Path $runDir "$Name.pid"
    if (-not (Test-Path -LiteralPath $pidFile)) {
        Write-Host "  $Name not running (no PID file)" -ForegroundColor Gray
        return $false
    }

    try {
        $metadata = Get-Content -LiteralPath $pidFile -Raw | ConvertFrom-Json
    } catch {
        Write-Warning "Ignoring invalid $Name PID file: $pidFile"
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
        return $false
    }

    if ([IO.Path]::GetFullPath([string]$metadata.workspace_root).TrimEnd('\') -ne $resolvedRoot) {
        Write-Warning "Ignoring $Name PID file for a different workspace"
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
        return $false
    }

    $processId = [int]$metadata.pid
    $process = Get-CimInstance Win32_Process -Filter "ProcessId=$processId" -ErrorAction SilentlyContinue
    if (-not $process) {
        Write-Warning "$Name PID $processId is stale"
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
        return $false
    }

    $createdAt = $process.CreationDate.ToUniversalTime().ToString("o")
    $matchesIdentity =
        $process.ExecutablePath -eq [string]$metadata.executable_path -and
        $process.CommandLine -eq [string]$metadata.command_line -and
        $createdAt -eq [string]$metadata.process_created_at -and
        $process.CommandLine.IndexOf($resolvedRoot, [StringComparison]::OrdinalIgnoreCase) -ge 0

    if (-not $matchesIdentity) {
        Write-Warning "PID $processId no longer matches the recorded $Name process; leaving it running"
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
        return $false
    }

    Stop-PingoProcessTree -ProcessId $processId
    Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
    Write-Host "  $Name stopped" -ForegroundColor Green
    return $true
}
