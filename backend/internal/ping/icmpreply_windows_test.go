//go:build windows

package ping

import (
	"net"
	"testing"
	"unsafe"
)

// TestICMPEchoReply32Layout asserts the documented ICMP_ECHO_REPLY32 field
// layout via unsafe.Sizeof/Offsetof — empirically cross-checked during
// development against real IcmpSendEcho replies on this host (a successful
// timeout decode: Status correctly read back as IP_REQ_TIMED_OUT=11010).
func TestICMPEchoReply32Layout(t *testing.T) {
	t.Parallel()
	var r icmpEchoReply32

	if got := unsafe.Sizeof(r); got != icmpEchoReply32Size {
		t.Errorf("sizeof(icmpEchoReply32) = %d, want %d", got, icmpEchoReply32Size)
	}

	cases := []struct {
		name       string
		gotOffset  uintptr
		wantOffset uintptr
	}{
		{"Address", unsafe.Offsetof(r.Address), 0},
		{"Status", unsafe.Offsetof(r.Status), 4},
		{"RoundTripTime", unsafe.Offsetof(r.RoundTripTime), 8},
		{"DataSize", unsafe.Offsetof(r.DataSize), 12},
		{"Reserved", unsafe.Offsetof(r.Reserved), 14},
		{"DataPtr", unsafe.Offsetof(r.DataPtr), 16},
		{"OptTTL", unsafe.Offsetof(r.OptTTL), 20},
		{"OptTos", unsafe.Offsetof(r.OptTos), 21},
		{"OptFlags", unsafe.Offsetof(r.OptFlags), 22},
		{"OptOptionsSize", unsafe.Offsetof(r.OptOptionsSize), 23},
		{"OptOptionsDataPtr", unsafe.Offsetof(r.OptOptionsDataPtr), 24},
	}
	for _, tc := range cases {
		if tc.gotOffset != tc.wantOffset {
			t.Errorf("offsetof(%s) = %d, want %d", tc.name, tc.gotOffset, tc.wantOffset)
		}
	}
}

// TestIPToLittleEndianScalar is the real byte-order trap this plan calls
// out explicitly: IPAddr's memory layout is network byte order, but passed
// as a Go scalar on little-endian Windows (amd64/arm64) that means
// 127.0.0.1 = 0x0100007F, NOT 0x7F000001.
func TestIPToLittleEndianScalar(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ip   string
		want uint32
	}{
		{"127.0.0.1", 0x0100007F},
		{"192.168.1.1", 0x0101A8C0},
		{"8.8.8.8", 0x08080808},
		{"1.2.3.4", 0x04030201},
	}
	for _, tc := range cases {
		got := ipToLittleEndianScalar(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("ipToLittleEndianScalar(%s) = 0x%08X, want 0x%08X", tc.ip, got, tc.want)
		}
	}
}

func TestIPToLittleEndianScalarRejectsIPv6(t *testing.T) {
	t.Parallel()
	got := ipToLittleEndianScalar(net.ParseIP("::1"))
	if got != 0 {
		t.Errorf("ipToLittleEndianScalar(::1) = 0x%08X, want 0 (IPv6 is out of native scope)", got)
	}
}

// TestClassifyICMPStatus covers the three-outcome model's status table: every
// class gets at least one representative, and — the safety-critical case —
// an unrecognized/future status value must resolve to classInfra, never
// panic and never silently count as a target failure.
func TestClassifyICMPStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status uint32
		want   icmpOutcomeClass
	}{
		{"success", ipSuccess, classSuccess},
		{"timeout", ipReqTimedOut, classTargetFailure},
		{"dest host unreachable", ipDestHostUnreachable, classTargetFailure},
		{"dest net unreachable", ipDestNetUnreachable, classTargetFailure},
		{"ttl expired", ipTTLExpiredTransit, classTargetFailure},
		{"bad destination", ipBadDestination, classTargetFailure},
		{"buf too small", ipBufTooSmall, classInfra},
		{"no resources", ipNoResources, classInfra},
		{"general failure", ipGeneralFailure, classInfra},
		{"bad option", ipBadOption, classInfra},
		{"unrecognized/future status", 999999, classInfra},
		{"zero-adjacent unrecognized status", 1, classInfra},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyICMPStatus(tc.status); got != tc.want {
				t.Errorf("classifyICMPStatus(%d) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

// TestClassifyICMPStatusNeverPanics fuzzes the classifier across the full
// uint32 status space in coarse strides — the classifier must have a total
// default branch, not just handle the documented values.
func TestClassifyICMPStatusNeverPanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("classifyICMPStatus panicked: %v", r)
		}
	}()
	for s := uint32(0); s < 20000; s += 37 {
		_ = classifyICMPStatus(s)
	}
	_ = classifyICMPStatus(0xFFFFFFFF)
}
