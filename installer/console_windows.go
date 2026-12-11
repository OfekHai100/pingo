//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// kernel32 is already declared in diskfree_windows.go (same package, same
// build tag) -- reused here rather than a second LazyDLL for the same DLL.
var (
	procGetConsoleMode = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

const enableVirtualTerminalProcessing = 0x0004

// setupConsole enables ANSI color escape codes, which are off by default on
// a fresh conhost.exe. Returns whether they'll actually render, so callers
// can skip them entirely rather than printing raw escapes into a console
// that won't interpret them (output piped to a file, or a legacy console
// predating Windows 10 1511's virtual-terminal support).
//
// Deliberately does NOT touch the console output codepage: an earlier
// revision set CP_UTF8 here so the startup banner could be Hebrew, but
// Hebrew turned out not to render in a real logon console regardless (the
// codepage isn't the only thing involved -- the console font has to carry
// the glyphs too, and the default one doesn't). That output is all plain
// ASCII English now, so there's nothing left to justify globally changing
// the codepage of whatever console this happens to run in.
func setupConsole() bool {
	h := syscall.Handle(os.Stdout.Fd())
	var mode uint32
	if r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode))); r == 0 {
		return false
	}
	r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode|enableVirtualTerminalProcessing))
	return r != 0
}
