// Package resource senses the host machine (disk / RAM / CPU) and derives
// per-resource budgets so the application caps its own footprint to a share of
// the box — scaling down on a constrained host, plateauing at a ceiling on a
// roomy one. Sensing uses only unprivileged, own-process / global calls.
package resource

import "runtime"

// HostStats is a point-in-time snapshot of the machine's resources. All byte
// fields are best-effort; a zero total means the platform sensor could not read
// that dimension (the governor treats that as "unknown" and leaves the knob).
type HostStats struct {
	TotalRAMBytes     int64
	AvailableRAMBytes int64
	TotalDiskBytes    int64
	FreeDiskBytes     int64
	NumCPU            int
}

// SenseHost samples global RAM, the CPU count, and free/total disk for the
// volume containing dataPath (empty = the process working directory). It never
// requires elevated privileges (see docs/resource-auto-tuning-plan.md §9).
func SenseHost(dataPath string) (HostStats, error) {
	stats := HostStats{NumCPU: runtime.NumCPU()}
	if err := senseMemory(&stats); err != nil {
		return stats, err
	}
	if err := senseDisk(dataPath, &stats); err != nil {
		return stats, err
	}
	return stats, nil
}
