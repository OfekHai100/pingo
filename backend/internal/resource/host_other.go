//go:build !windows

package resource

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func senseMemory(stats *HostStats) error {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return fmt.Errorf("resource: open /proc/meminfo: %w", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		kb, perr := strconv.ParseInt(fields[1], 10, 64) // values are in kB
		if perr != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			stats.TotalRAMBytes = kb * 1024
		case "MemAvailable:":
			stats.AvailableRAMBytes = kb * 1024
		}
	}
	return sc.Err()
}

func senseDisk(dataPath string, stats *HostStats) error {
	path := dataPath
	if path == "" {
		if wd, err := os.Getwd(); err == nil {
			path = wd
		} else {
			path = "/"
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return fmt.Errorf("resource: statfs(%q): %w", path, err)
	}
	bsize := int64(st.Bsize)
	stats.TotalDiskBytes = int64(st.Blocks) * bsize
	stats.FreeDiskBytes = int64(st.Bavail) * bsize // available to unprivileged callers
	return nil
}
