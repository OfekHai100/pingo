package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"pinger/installer/internal/procs"
)

// selfDeleteHelperArg is a hidden pinger-setup subcommand (not listed in
// usage/dispatch) that removeInstallRoot re-execs itself as on Windows: wait
// for the original process to exit, then remove the install root. Checked
// at the very top of main(), before normal flag/subcommand parsing.
const selfDeleteHelperArg = "__self_delete_helper"

// maybeRunSelfDeleteHelper returns true if this invocation was the hidden
// helper (and has already done its work and the caller should exit
// immediately), false for a normal pinger-setup invocation.
func maybeRunSelfDeleteHelper() bool {
	if len(os.Args) < 4 || os.Args[1] != selfDeleteHelperArg {
		return false
	}
	pid, err := strconv.Atoi(os.Args[2])
	if err != nil {
		return true
	}
	installRoot := os.Args[3]

	deadline := time.Now().Add(30 * time.Second)
	for procs.IsAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	// Brief extra grace period: the parent's own file handles (log files,
	// pidfiles) may take a moment to fully release after process exit.
	time.Sleep(300 * time.Millisecond)

	if err := os.RemoveAll(installRoot); err != nil {
		// Nothing to report to (this runs fully detached, no one is
		// watching stdout) -- best-effort is all that's possible here.
		fmt.Fprintf(os.Stderr, "self-delete helper: %v\n", err)
	}
	return true
}
