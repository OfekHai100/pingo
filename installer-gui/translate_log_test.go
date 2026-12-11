package main

import (
	"strings"
	"testing"
)

// Real pinger-setup.exe stdout lines, captured from live install/uninstall
// runs this session (both minimal and full profile, both purge-data
// variants) -- not hand-guessed strings, the actual output.
var realCapturedLines = []string{
	"[1/8] Creating install/data directories...",
	"[2/8] Extracting payload...",
	"[3/8] Pointing current -> 0.3.0...",
	"[4/8] Generating secrets...",
	"[5/8] Initializing PostgreSQL...",
	"[6/8] Rendering config...",
	"[7/8] Bootstrapping first admin and starting services...",
	"[8/8] Verifying full mode...",
	"Registering autostart...",
	"  -> hkcu-run-key",
	"Install complete: full mode: healthz 200, degraded:false",
	"URL: http://127.0.0.1:18081",
	"Admin username: admin",
	"Admin password (default -- change it after first login): admin",
	"Data dir: C:\\pingo-console-test\\data",
	"Stopping services...",
	"stopping backend...",
	"stopping postgres...",
	"stop complete",
	"Removing autostart...",
	"Purging data directory (--purge-data): C:\\pingo-uninstall-test\\data",
	"Data preserved at: C:\\pingo-uninstall-test\\data (pass --purge-data to remove it)",
	"Removing install directory: C:\\pingo-uninstall-test\\install",
	"Uninstall complete.",
}

func TestTranslateLogLine_KnownLinesProduceHebrew(t *testing.T) {
	// Every line in realCapturedLines comes from cmd_install.go /
	// cmd_uninstall.go (including the "stopping X..." lines that
	// cmd_uninstall.go's internal runStop call also surfaces) -- all of
	// them are expected to have a translation entry.
	for _, line := range realCapturedLines {
		got := translateLogLine(line)
		if got == "" {
			t.Errorf("translateLogLine(%q) returned empty string", line)
			continue
		}
		if !strings.ContainsFunc(got, isHebrewRune) {
			t.Errorf("translateLogLine(%q) = %q, expected a Hebrew translation but got none", line, got)
		}
	}
}

// TestTranslateLogLine_StartsWithHebrewLetter enforces the bidi rule the
// translation table is built around: the log box is a plain EDIT control
// that guesses each line's reading direction from its first character, so a
// translated line starting with a neutral character (bracket, parenthesis,
// dash, space) can render in the wrong direction. Every translated line has
// to start with an actual Hebrew letter.
func TestTranslateLogLine_StartsWithHebrewLetter(t *testing.T) {
	for _, line := range realCapturedLines {
		got := translateLogLine(line)
		if got == "" {
			continue
		}
		first := []rune(got)[0]
		if !isHebrewRune(first) {
			t.Errorf("translateLogLine(%q) = %q, must start with a Hebrew letter but starts with %q", line, got, first)
		}
	}
}

// TestTranslateLogLine_UnknownLineFallsBackSafely guards the documented
// fallback path: arbitrary/unanticipated text (a raw Go error, say) must
// come back unchanged (modulo the bracket-reorder bidi workaround) rather
// than panicking or silently dropping content.
func TestTranslateLogLine_UnknownLineFallsBackSafely(t *testing.T) {
	line := "ERROR: something unanticipated: connection refused"
	got := translateLogLine(line)
	if got != line {
		t.Errorf("translateLogLine(%q) = %q, want unchanged (no bracket to reorder)", line, got)
	}
}

func isHebrewRune(r rune) bool {
	return r >= 0x0590 && r <= 0x05FF
}

// TestTranslateLogLine_NoPanicOnEmptyOrWeirdInput is a light fuzz-style
// sanity check -- every regex here has capture groups; a malformed pattern
// or an off-by-one in a render func would panic on an unusual match rather
// than fail cleanly.
func TestTranslateLogLine_NoPanicOnEmptyOrWeirdInput(t *testing.T) {
	inputs := []string{"", "[", "[3/8]", "[3/8] Pointing current -> ...", strings.Repeat("x", 500)}
	for _, in := range inputs {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("translateLogLine(%q) panicked: %v", in, r)
				}
			}()
			translateLogLine(in)
		}()
	}
}
