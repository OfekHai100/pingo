//go:build linux

package main

import (
	"fmt"

	"pinger/installer/internal/autostart"
)

// printLingerReminder prints the one-liner Part C calls for: the systemd
// --user autostart unit won't start at boot without an active login session
// unless `loginctl enable-linger` has been run, and that needs root, which
// this unprivileged install can't do for itself.
func printLingerReminder() {
	enabled, err := autostart.LingerEnabled()
	if err != nil || enabled {
		return
	}
	cmd, err := autostart.EnableLingerCommand()
	if err != nil {
		return
	}
	fmt.Println()
	fmt.Println("NOTE: autostart won't survive a reboot until lingering is enabled for this user.")
	fmt.Println("Run this once (as an admin, only needed one time):")
	fmt.Println("  " + cmd)
}
