//go:build windows

package hostnet

import "testing"

// TestDetectGateway is a manual cross-check, not an automated assertion —
// there is no portable "known good" gateway IP to assert against in CI. Run
// with `go test ./internal/hostnet/... -run TestDetectGateway -v` and
// compare the logged IP against `ipconfig`'s "Default Gateway" line by eye.
// This validates the mibIPForwardRow field order (gateway_windows.go's
// documented highest-risk item) against this real machine's routing table
// before anything is built on top of it.
func TestDetectGateway(t *testing.T) {
	ip, err := DetectGateway()
	if err != nil {
		t.Fatalf("DetectGateway failed: %v", err)
	}
	t.Logf("detected default gateway: %s — cross-check against `ipconfig`'s \"Default Gateway\" line", ip)
	if ip.To4() == nil {
		t.Fatalf("expected an IPv4 address, got %s", ip)
	}
}
