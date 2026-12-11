//go:build windows

package ping

import (
	"errors"
	"testing"
)

func TestParsePingOutputEnglishTimeEquals(t *testing.T) {
	t.Parallel()
	out := "Reply from 10.0.0.1: bytes=32 time=23ms TTL=64"
	rtt, ok := parsePingOutput(out, nil)
	if !ok || rtt != 23 {
		t.Fatalf("rtt=%d ok=%v, want rtt=23 ok=true", rtt, ok)
	}
}

func TestParsePingOutputEnglishTimeLessThan(t *testing.T) {
	t.Parallel()
	out := "Reply from 10.0.0.1: bytes=32 time<1ms TTL=64"
	rtt, ok := parsePingOutput(out, nil)
	if !ok || rtt != 1 {
		t.Fatalf("rtt=%d ok=%v, want rtt=1 ok=true", rtt, ok)
	}
}

// TestParsePingOutputLocalizedTimeTokenReturnsSentinelNotTimeout is the core
// regression test: on a non-English Windows locale, "time=" may be translated
// (e.g. Hebrew) while "ttl=" stays a stable success marker. The fallback must
// return the 0 sentinel — excluded from latency stats downstream (§11) — not
// timeoutMs, which would fabricate a fake multi-hundred-ms latency spike for
// what is actually a fast, healthy reply.
func TestParsePingOutputLocalizedTimeTokenReturnsSentinelNotTimeout(t *testing.T) {
	t.Parallel()
	// Simulates a localized reply line: ttl= is present (English token, stable
	// per Windows ping.exe across locales) but the RTT token is translated and
	// does not match either "time=" or "time<".
	out := "תגובה מ- 10.0.0.1: בתים=32 זמן=23ms TTL=64"
	rtt, ok := parsePingOutput(out, nil)
	if !ok {
		t.Fatal("ttl= present should still count as a successful probe")
	}
	if rtt != 0 {
		t.Fatalf("rtt=%d, want 0 (sentinel for unparseable RTT, not a fabricated timeout value)", rtt)
	}
}

func TestParsePingOutputNoTTLIsFailure(t *testing.T) {
	t.Parallel()
	out := "Request timed out."
	rtt, ok := parsePingOutput(out, nil)
	if ok || rtt != 0 {
		t.Fatalf("rtt=%d ok=%v, want rtt=0 ok=false for a timeout with no ttl=", rtt, ok)
	}
}

func TestParsePingOutputNoTTLWithCmdErrIsFailure(t *testing.T) {
	t.Parallel()
	out := "General failure."
	rtt, ok := parsePingOutput(out, errors.New("exit status 1"))
	if ok || rtt != 0 {
		t.Fatalf("rtt=%d ok=%v, want rtt=0 ok=false", rtt, ok)
	}
}

// TestParsePingOutputUnparseableWithCmdErrIsFailure covers the pre-existing
// branch where ttl= somehow appears alongside a non-nil command error and no
// parseable RTT: treated as failure rather than falling through to the
// success-with-sentinel-RTT path.
func TestParsePingOutputUnparseableWithCmdErrIsFailure(t *testing.T) {
	t.Parallel()
	out := "reply from 10.0.0.1: ttl=64 (unparseable rtt token)"
	rtt, ok := parsePingOutput(out, errors.New("some transient exec error"))
	if ok || rtt != 0 {
		t.Fatalf("rtt=%d ok=%v, want rtt=0 ok=false when cmdErr is non-nil", rtt, ok)
	}
}
