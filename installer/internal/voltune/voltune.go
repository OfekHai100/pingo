// Package voltune sizes the mem-reduction-plan.md Step 1 partition-compaction
// disk-space gate (db.volume_capacity_gb) for native-mode installs, from the
// data volume's free space at install time. Mirrors pgtune's split between a
// pure formula (this file) and an OS-specific measurement (diskFreeBytes in
// the installer package).
package voltune

const (
	// safetyFraction matches backend/config.yaml's hand-tuned dev value
	// (34GB capacity against ~64GB free measured 2026-07-20, ~53%) --
	// free space drifts over time, so the gate is sized well under what's
	// free today rather than against it exactly.
	safetyFraction = 0.5
	floorGB        = 1
)

// Compute derives a conservative volume_capacity_gb from currently-free
// bytes on the volume backing pgdata. Returns 0 (gate disabled) if freeBytes
// is 0 -- e.g. the measurement failed and the caller passed 0 through rather
// than erroring the whole install over an optional feature.
func Compute(freeBytes uint64) int {
	if freeBytes == 0 {
		return 0
	}
	freeGB := int(freeBytes / (1024 * 1024 * 1024))
	capacityGB := int(float64(freeGB) * safetyFraction)
	return max(capacityGB, floorGB)
}
