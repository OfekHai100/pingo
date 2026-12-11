//go:build windows

package resource

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatusEx mirrors the Win32 MEMORYSTATUSEX struct.
type memoryStatusEx struct {
	cbSize                  uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

// GlobalMemoryStatusEx is not exported by x/sys/windows, so bind it from
// kernel32 directly. It is a basic, unprivileged Win32 call.
var (
	modkernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = modkernel32.NewProc("GlobalMemoryStatusEx")
)

func senseMemory(stats *HostStats) error {
	var m memoryStatusEx
	m.cbSize = uint32(unsafe.Sizeof(m))
	r1, _, callErr := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r1 == 0 {
		return fmt.Errorf("resource: GlobalMemoryStatusEx failed: %w", callErr)
	}
	stats.TotalRAMBytes = int64(m.ullTotalPhys)
	stats.AvailableRAMBytes = int64(m.ullAvailPhys)
	return nil
}

func senseDisk(dataPath string, stats *HostStats) error {
	path := dataPath
	if path == "" {
		if wd, err := os.Getwd(); err == nil {
			path = wd
		} else {
			path = "."
		}
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("resource: bad data_path %q: %w", path, err)
	}
	var freeAvailToCaller, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeAvailToCaller, &totalBytes, &totalFree); err != nil {
		return fmt.Errorf("resource: GetDiskFreeSpaceEx(%q) failed: %w", path, err)
	}
	stats.TotalDiskBytes = int64(totalBytes)
	// Free space actually usable by this process (honours per-user quotas).
	stats.FreeDiskBytes = int64(freeAvailToCaller)
	return nil
}
