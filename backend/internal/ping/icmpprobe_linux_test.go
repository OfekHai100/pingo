//go:build linux

package ping

import (
	"context"
	"testing"
	"time"

	"golang.org/x/net/icmp"
)

// canRawICMP reports whether this process can open a raw ICMP socket right
// now (needs CAP_NET_RAW). Tests that need a real socket skip cleanly when
// it's unavailable, rather than failing every run in unprivileged CI —
// see icmpprobe_linux.go's NewICMPProbe doc comment for the same tradeoff
// the production fallback makes.
func canRawICMP(t *testing.T) bool {
	t.Helper()
	c, err := icmp.ListenPacket(icmpNetworkRaw, "0.0.0.0")
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// canDgramICMP reports whether unprivileged DGRAM ICMP sockets work here
// (gated by the net.ipv4.ping_group_range sysctl).
func canDgramICMP(t *testing.T) bool {
	t.Helper()
	c, err := icmp.ListenPacket(icmpNetworkDgram, "0.0.0.0")
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func TestAvgAndJitter(t *testing.T) {
	t.Parallel()
	if avg, jit := avgAndJitter(nil); avg != 0 || jit != 0 {
		t.Errorf("empty samples: got (%d, %d), want (0, 0)", avg, jit)
	}
	avg, jit := avgAndJitter([]int{10, 10, 10})
	if avg != 10 || jit != 0 {
		t.Errorf("constant samples: got (%d, %d), want (10, 0)", avg, jit)
	}
	avg, jit = avgAndJitter([]int{10, 20})
	if avg != 15 || jit != 5 {
		t.Errorf("two samples: got (%d, %d), want (15, 5)", avg, jit)
	}
}

func TestNewICMPProbeNativeDisabledReturnsTCP(t *testing.T) {
	t.Parallel()
	p := NewICMPProbe(4, false)
	if _, ok := p.(*TCPProbe); !ok {
		t.Fatalf("nativeEnabled=false: got %T, want *TCPProbe", p)
	}
}

func TestNewICMPProbeNativeEnabledFallsBackWithoutCapability(t *testing.T) {
	t.Parallel()
	if canRawICMP(t) {
		t.Skip("raw ICMP sockets are permitted in this environment — nothing to assert about the no-capability fallback")
	}
	if canDgramICMP(t) {
		t.Skip("dgram ICMP sockets are permitted in this environment — fallback stops before TCP")
	}
	p := NewICMPProbe(4, true)
	if _, ok := p.(*TCPProbe); !ok {
		t.Fatalf("self-test should fail without CAP_NET_RAW or ping_group_range: got %T, want *TCPProbe", p)
	}
}

func TestNewICMPProbeUsesDgramWithoutRawCapability(t *testing.T) {
	t.Parallel()
	if canRawICMP(t) {
		t.Skip("raw ICMP sockets are permitted — the dgram tier is not reached")
	}
	if !canDgramICMP(t) {
		t.Skip("dgram ICMP sockets unavailable (net.ipv4.ping_group_range)")
	}
	p := NewICMPProbe(4, true)
	lp, ok := p.(*icmpLinuxProber)
	if !ok {
		t.Fatalf("got %T, want *icmpLinuxProber (dgram)", p)
	}
	t.Cleanup(func() { lp.Close() })
	if lp.network != icmpNetworkDgram {
		t.Fatalf("network = %q, want %q", lp.network, icmpNetworkDgram)
	}

	out := lp.Probe(context.Background(), "127.0.0.1", 1000, 3)
	if out.SuccessRate != 1 {
		t.Errorf("SuccessRate = %v, want 1 (loopback over dgram ICMP should always reply)", out.SuccessRate)
	}
}

func TestICMPLinuxProberLoopbackEcho(t *testing.T) {
	t.Parallel()
	if !canRawICMP(t) {
		t.Skip("raw ICMP sockets need CAP_NET_RAW, unavailable in this environment")
	}

	p := newICMPLinuxProber(2, icmpNetworkRaw)
	t.Cleanup(func() { p.Close() })

	out := p.Probe(context.Background(), "127.0.0.1", 1000, 3)
	if out.SentEchoes != 3 {
		t.Errorf("SentEchoes = %d, want 3", out.SentEchoes)
	}
	if out.UsableEchoes != 3 {
		t.Errorf("UsableEchoes = %d, want 3 (loopback should never produce infra errors)", out.UsableEchoes)
	}
	if out.SuccessRate != 1 {
		t.Errorf("SuccessRate = %v, want 1 (loopback should always reply)", out.SuccessRate)
	}
}

func TestICMPLinuxProberNonIPv4FallsBackToTCP(t *testing.T) {
	t.Parallel()
	if !canRawICMP(t) {
		t.Skip("raw ICMP sockets need CAP_NET_RAW, unavailable in this environment")
	}

	p := newICMPLinuxProber(2, icmpNetworkRaw)
	t.Cleanup(func() { p.Close() })

	// ::1 (IPv6 loopback) is out of the raw-socket path's IPv4-literal scope
	// — Probe must delegate to TCPProbe rather than trying (and failing) to
	// send a v4 echo to it.
	out := p.Probe(context.Background(), "::1", 200, 1)
	if out.SentEchoes != 1 {
		t.Errorf("SentEchoes = %d, want 1", out.SentEchoes)
	}
}

func TestICMPLinuxProberPoolNeverExceedsCap(t *testing.T) {
	t.Parallel()
	if !canRawICMP(t) {
		t.Skip("raw ICMP sockets need CAP_NET_RAW, unavailable in this environment")
	}

	const poolCap = 2
	p := newICMPLinuxProber(poolCap, icmpNetworkRaw)
	t.Cleanup(func() { p.Close() })

	var conns []*icmp.PacketConn
	for i := 0; i < poolCap; i++ {
		c, err := p.acquireConn(context.Background())
		if err != nil {
			t.Fatalf("acquireConn #%d: %v", i, err)
		}
		conns = append(conns, c)
	}
	if p.created != poolCap {
		t.Errorf("created = %d, want %d", p.created, poolCap)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := p.acquireConn(ctx); err == nil {
		t.Error("acquireConn succeeded beyond handleCap with nothing released — pool cap not enforced")
	}

	for _, c := range conns {
		p.releaseConn(c)
	}
	if len(p.conns) != poolCap {
		t.Errorf("pool length after releasing all = %d, want %d", len(p.conns), poolCap)
	}
}

func TestICMPLinuxProberCloseIsIdempotent(t *testing.T) {
	t.Parallel()
	if !canRawICMP(t) {
		t.Skip("raw ICMP sockets need CAP_NET_RAW, unavailable in this environment")
	}

	p := newICMPLinuxProber(2, icmpNetworkRaw)
	if err := p.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	out := p.Probe(context.Background(), "127.0.0.1", 500, 1)
	if out != (ProbeOutcome{}) {
		t.Errorf("Probe after Close = %+v, want zero value", out)
	}
}
