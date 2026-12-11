//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceExW = kernel32.NewProc("GetDiskFreeSpaceExW")
)

// diskFreeBytes returns (totalBytes, freeBytesAvailableToCaller) for the
// volume holding path, via GetDiskFreeSpaceEx -- same API
// backend/internal/rollup/hostfreespace_windows.go uses at runtime for the
// live compaction gate check, so install-time sizing and the nightly
// live-check agree on what "free" means.
func diskFreeBytes(path string) (totalBytes, freeBytes uint64, err error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeBytesAvailable, total, totalFree uint64
	r, _, callErr := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&freeBytesAvailable)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r == 0 {
		return 0, 0, callErr
	}
	return total, freeBytesAvailable, nil
}

func diskFreeString(path string) string {
	total, free, err := diskFreeBytes(path)
	if err != nil {
		return fmt.Sprintf("(error: %v)", err)
	}
	return fmt.Sprintf("%.1f GB free of %.1f GB", float64(free)/1e9, float64(total)/1e9)
}
