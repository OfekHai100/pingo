//go:build !windows

package main

// setupConsole is a no-op on non-Windows: real terminals there already
// default to UTF-8 and already support ANSI color escape codes.
func setupConsole() bool { return true }
