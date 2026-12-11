param(
    [string]$WorkspaceRoot = (Split-Path -Parent $PSScriptRoot)
)

$ErrorActionPreference = "Stop"
$helpers = Join-Path $PSScriptRoot "dev-process.ps1"
$stopScript = Join-Path $WorkspaceRoot "stop-dev.ps1"
$runDirectory = Join-Path ([IO.Path]::GetTempPath()) ("pingo-process-test-" + [Guid]::NewGuid())
. $helpers

$managed = $null
$unrelated = $null

try {
    $managed = Start-Process -FilePath "cmd.exe" `
        -ArgumentList "/c cd /d `"$WorkspaceRoot`" && ping -n 60 127.0.0.1 >nul" `
        -WindowStyle Hidden `
        -PassThru
    Write-PingoProcessFile `
        -Name "backend" `
        -ProcessId $managed.Id `
        -WorkspaceRoot $WorkspaceRoot `
        -RunDirectory $runDirectory

    $unrelated = Start-Process -FilePath "node.exe" `
        -ArgumentList '-e "setInterval(function(){}, 1000)"' `
        -WindowStyle Hidden `
        -PassThru

    Start-Sleep -Milliseconds 300
    if (-not (Get-Process -Id $unrelated.Id -ErrorAction SilentlyContinue)) {
        throw "Unrelated Node test process exited before stop-dev ran"
    }

    & $stopScript -SkipDocker -RunDirectory $runDirectory
    Start-Sleep -Milliseconds 300

    if (Get-Process -Id $managed.Id -ErrorAction SilentlyContinue) {
        throw "Managed process $($managed.Id) was not stopped"
    }
    if (-not (Get-Process -Id $unrelated.Id -ErrorAction SilentlyContinue)) {
        throw "Unrelated Node process $($unrelated.Id) was stopped"
    }

    Write-Host "Dev process isolation test passed." -ForegroundColor Green
} finally {
    if ($managed -and (Get-Process -Id $managed.Id -ErrorAction SilentlyContinue)) {
        Stop-PingoProcessTree -ProcessId $managed.Id
    }
    if ($unrelated -and (Get-Process -Id $unrelated.Id -ErrorAction SilentlyContinue)) {
        Stop-Process -Id $unrelated.Id -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $runDirectory) {
        $resolvedTemp = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\')
        $resolvedRun = [IO.Path]::GetFullPath($runDirectory)
        if (-not $resolvedRun.StartsWith($resolvedTemp + '\', [StringComparison]::OrdinalIgnoreCase)) {
            throw "Refusing to remove test directory outside the temp root: $resolvedRun"
        }
        Remove-Item -LiteralPath $resolvedRun -Recurse -Force
    }
}
