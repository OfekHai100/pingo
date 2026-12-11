//go:build linux

package main

import "os"

// removeInstallRoot deletes the install root, including the currently
// running pinger-setup binary. POSIX allows unlinking a file a process
// still has open (the inode stays alive for the running process, it's just
// no longer reachable by path), so a plain RemoveAll works, unlike Windows.
func removeInstallRoot(installRoot string) error {
	return os.RemoveAll(installRoot)
}
