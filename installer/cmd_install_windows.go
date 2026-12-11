//go:build windows

package main

// printLingerReminder has nothing to do on Windows -- schtasks logon tasks
// need no linger-equivalent step.
func printLingerReminder() {}
