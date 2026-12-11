// Package pgtune computes the host-adaptive PostgreSQL memory settings for
// native-mode installs (docs/offline-installer-plan.md Part D). Same formula
// as scripts/postgres-mem-limit.ps1 (5% of total RAM, clamped [768, 2048]
// MiB, rounded to the nearest 256 MiB) — that script sizes the whole
// container's memory budget; here the result is PostgresMemLimitMB, and
// shared_buffers/effective_cache_size are carved out of it per Part D
// ("shared_buffers = 25% of limit, effective_cache_size = 50%").
package pgtune

const (
	floorMiB       = 768
	ceilMiB        = 2048
	roundToMiB     = 256
	maxConnections = 50
	tempFileLimit  = 2048
)

type Limits struct {
	PostgresMemLimitMB   int
	SharedBuffersMB      int
	EffectiveCacheSizeMB int
	MaxConnections       int
	TempFileLimitMB      int
}

// Compute derives Limits from total physical RAM, matching
// scripts/postgres-mem-limit.ps1 exactly (same floor/ceiling/rounding).
func Compute(totalRAMBytes uint64) Limits {
	totalMiB := int(totalRAMBytes / (1024 * 1024))

	target := totalMiB * 5 / 100
	if target < floorMiB {
		target = floorMiB
	}
	if target > ceilMiB {
		target = ceilMiB
	}

	rounded := ((target + roundToMiB/2) / roundToMiB) * roundToMiB
	if rounded < floorMiB {
		rounded = floorMiB
	}

	return Limits{
		PostgresMemLimitMB:   rounded,
		SharedBuffersMB:      rounded * 25 / 100,
		EffectiveCacheSizeMB: rounded * 50 / 100,
		MaxConnections:       maxConnections,
		TempFileLimitMB:      tempFileLimit,
	}
}

// ComputeForHost is Compute(TotalPhysicalMemoryBytes()).
func ComputeForHost() (Limits, error) {
	total, err := TotalPhysicalMemoryBytes()
	if err != nil {
		return Limits{}, err
	}
	return Compute(total), nil
}
