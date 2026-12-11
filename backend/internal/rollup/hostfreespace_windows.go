//go:build windows

package rollup

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// hostFreeSpaceBytes returns the live free space (bytes actually usable by
// this process) on the volume/directory holding path, via GetDiskFreeSpaceEx
// — the compose/Windows live outer bound for the partition-compaction
// disk-space gate (mem-reduction-plan.md Step 1). Reused pattern from
// internal/resource/host_windows.go's senseDisk.
func hostFreeSpaceBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, fmt.Errorf("rollup: bad host_free_space_path %q: %w", path, err)
	}
	var freeAvailToCaller, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeAvailToCaller, &totalBytes, &totalFree); err != nil {
		return 0, fmt.Errorf("rollup: GetDiskFreeSpaceEx(%q) failed: %w", path, err)
	}
	return int64(freeAvailToCaller), nil
}
