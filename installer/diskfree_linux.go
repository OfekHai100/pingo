//go:build linux

package main

import (
	"fmt"
	"syscall"
)

// diskFreeBytes returns (totalBytes, freeBytesAvailableToCaller) for the
// volume holding path. Not used to size db.volume_capacity_gb/
// host_free_space_path at install time -- backend/internal/rollup's live
// compaction-gate check (host_free_space_path) is Windows-only by design
// (backend/internal/rollup/hostfreespace_other.go), so there is nothing on
// Linux for an install-time measurement to feed.
func diskFreeBytes(path string) (totalBytes, freeBytes uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	return uint64(st.Blocks) * uint64(st.Bsize), uint64(st.Bavail) * uint64(st.Bsize), nil
}

func diskFreeString(path string) string {
	total, free, err := diskFreeBytes(path)
	if err != nil {
		return fmt.Sprintf("(error: %v)", err)
	}
	return fmt.Sprintf("%.1f GB free of %.1f GB", float64(free)/1e9, float64(total)/1e9)
}
