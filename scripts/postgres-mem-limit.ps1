# Computes a host-adaptive memory limit for the PostgreSQL dev container and
# prints it as a Docker size string (e.g. "1536m"). The deploy flow exports this
# as $env:POSTGRES_MEM_LIMIT before `docker compose up`; docker-compose.dev.yml
# reads ${POSTGRES_MEM_LIMIT:-1.5g}.
#
# Rationale: PostgreSQL's real allocation here is ~365 MiB; the rest of the Docker
# memory reading is reclaimable file cache. We grant a modest, host-scaled cache
# headroom — ~5% of total RAM — clamped to [768 MiB, 2048 MiB]. That keeps the hot
# working set cached without letting the container balloon on a large host or
# starve (and risk OOM-kills) on a small one. This is the deploy-time counterpart
# to the in-process DB-pool governor (backend sizes max_conns to the host at boot).

$ErrorActionPreference = "Stop"

$totalBytes = (Get-CimInstance -ClassName Win32_ComputerSystem).TotalPhysicalMemory
$totalMiB   = [math]::Floor($totalBytes / 1MB)

$floorMiB = 768
$ceilMiB  = 2048

$targetMiB = [math]::Floor($totalMiB * 0.05)
if ($targetMiB -lt $floorMiB) { $targetMiB = $floorMiB }
if ($targetMiB -gt $ceilMiB)  { $targetMiB = $ceilMiB }

# Round to the nearest 256 MiB for a tidy limit, then re-clamp to the floor.
$roundedMiB = [math]::Round($targetMiB / 256) * 256
if ($roundedMiB -lt $floorMiB) { $roundedMiB = $floorMiB }

Write-Output "${roundedMiB}m"
