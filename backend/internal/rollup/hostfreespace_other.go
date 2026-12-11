//go:build !windows

package rollup

import "fmt"

// hostFreeSpaceBytes is unsupported off Windows. The compose/dev deployment
// target this backs (db.host_free_space_path) is Windows-hosted by design
// (mem-reduction-plan.md Step 1); a non-Windows build failing loudly here is
// preferable to a silently-wrong stat.
func hostFreeSpaceBytes(path string) (int64, error) {
	return 0, fmt.Errorf("rollup: host_free_space_path live check is unsupported on this platform")
}
