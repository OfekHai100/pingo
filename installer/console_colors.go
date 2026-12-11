package main

// ANSI color codes for the startup console's banner and status lines
// (installer/cmd_lifecycle.go's runStart). OS-agnostic -- whether they
// actually render is decided per-OS by setupConsole (console_windows.go /
// console_other.go); colorize is a no-op passthrough when they won't.
const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiBlue   = "\x1b[94m"
	ansiGreen  = "\x1b[92m"
	ansiYellow = "\x1b[93m"
	ansiRed    = "\x1b[91m"
)

// colorizer returns a function that wraps text in an ANSI color code, or
// returns text unchanged if useColor is false -- callers get one closure to
// pass around instead of checking useColor at every call site.
func colorizer(useColor bool) func(text, code string) string {
	return func(text, code string) string {
		if !useColor {
			return text
		}
		return code + text + ansiReset
	}
}
