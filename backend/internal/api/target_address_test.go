package api

import (
	"errors"
	"net"
	"testing"
)

func TestNormalizeTargetAddress(t *testing.T) {
	lookup := func(host string) ([]net.IP, error) {
		switch host {
		case "router.example.com":
			return []net.IP{net.ParseIP("2001:db8::5"), net.ParseIP("192.0.2.5")}, nil
		case "ipv6.example.com":
			return []net.IP{net.ParseIP("2001:db8::8")}, nil
		default:
			return nil, errors.New("not found")
		}
	}

	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "IPv4", input: " 192.0.2.10 ", want: "192.0.2.10"},
		{name: "IPv6", input: "2001:db8::10", want: "2001:db8::10"},
		{name: "hostname", input: "router.example.com", want: "192.0.2.5"},
		{name: "URL", input: "https://router.example.com:8443/health?full=1", want: "192.0.2.5"},
		{name: "IPv6 only hostname", input: "ipv6.example.com", want: "2001:db8::8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeTargetAddressWithLookup(tc.input, lookup)
			if err != nil {
				t.Fatalf("normalizeTargetAddressWithLookup(%q): %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("normalizeTargetAddressWithLookup(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeTargetAddressMapsUnresolvableValuesToDownAddress(t *testing.T) {
	lookup := func(string) ([]net.IP, error) { return nil, errors.New("not found") }
	for _, input := range []string{"unknown.example", "https://unknown.example/health"} {
		got, err := normalizeTargetAddressWithLookup(input, lookup)
		if err != nil || got != unresolvedTargetAddress("unknown.example") {
			t.Errorf("normalizeTargetAddressWithLookup(%q) = %q, %v; want deterministic unresolved address", input, got, err)
		}
	}
}

func TestNormalizeTargetAddressRejectsMalformedValues(t *testing.T) {
	lookup := func(string) ([]net.IP, error) { return nil, errors.New("not found") }
	for _, input := range []string{"", "https://", "router.example.com/health", "router.example.com:443"} {
		if _, err := normalizeTargetAddressWithLookup(input, lookup); err == nil {
			t.Errorf("normalizeTargetAddressWithLookup(%q) succeeded, want error", input)
		}
	}
}
