//go:build linux

package ping

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"pinger/backend/internal/metrics"
)

// icmpOutcomeClass mirrors icmpreply_windows.go's three-outcome model
// (mem-reduction-plan.md Step 7) for the raw-socket path: classSuccess (a
// matching echo reply arrived), classTargetFailure (no reply within the
// timeout — real evidence the target is unwell), classInfra (the local
// socket/syscall itself failed — never counts against the target). The two
// files never compile together (mutually exclusive build tags), so reusing
// the same names here is deliberate, not a collision.
type icmpOutcomeClass int

const (
	classSuccess icmpOutcomeClass = iota
	classTargetFailure
	classInfra
)

// icmpLinuxPayload mirrors the 32-byte payload icmpnative_windows.go sends,
// so traffic looks the same on the wire across platforms.
var icmpLinuxPayload = func() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte('a' + i%23)
	}
	return b
}()

// icmpProtoICMP is the IANA protocol number for ICMPv4, needed by
// icmp.ParseMessage — obtained from the package itself rather than
// hardcoding the magic number 1.
var icmpProtoICMP = ipv4.ICMPTypeEcho.Protocol()

// NewICMPProbe constructs the Linux Prober: a raw-ICMP-socket prober backed
// by a bounded pool of sockets (mirrors the Windows IcmpSendEcho handle-pool
// design in icmpnative_windows.go) when nativeEnabled and a startup
// self-test succeeds. Raw ICMP sockets need CAP_NET_RAW — see
// k8s/backend.yaml's securityContext for where that capability is granted to
// the (non-root) container process. Without it, the same prober is retried on
// an unprivileged DGRAM ICMP socket ("udp4"), which the kernel allows for any
// process whose gid falls inside the net.ipv4.ping_group_range sysctl
// (enabled by default on Ubuntu-class distros; the offline installer's
// preflight reports the RHEL remediation). Only when both self-tests fail
// does the run degrade to TCPProbe — the pre-existing non-Windows behavior —
// so missing privileges degrade rather than break anything.
func NewICMPProbe(handleCap int, nativeEnabled bool) Prober {
	if !nativeEnabled {
		return &TCPProbe{}
	}
	p := newICMPLinuxProber(handleCap, icmpNetworkRaw)
	rawErr := p.selfTest()
	if rawErr == nil {
		return p
	}
	p = newICMPLinuxProber(handleCap, icmpNetworkDgram)
	if dgramErr := p.selfTest(); dgramErr != nil {
		log.Printf("ping: raw ICMP self-test failed (likely missing CAP_NET_RAW): %v", rawErr)
		log.Printf("ping: unprivileged DGRAM ICMP self-test failed (net.ipv4.ping_group_range?), falling back to TCP probe: %v", dgramErr)
		return &TCPProbe{}
	}
	log.Printf("ping: raw ICMP unavailable (%v) — using unprivileged DGRAM ICMP sockets", rawErr)
	return p
}

// Socket flavors for icmpLinuxProber. Raw needs CAP_NET_RAW; dgram is the
// unprivileged SOCK_DGRAM/IPPROTO_ICMP flavor gated by net.ipv4.ping_group_range.
const (
	icmpNetworkRaw   = "ip4:icmp"
	icmpNetworkDgram = "udp4"
)

// icmpLinuxProber implements Prober using a bounded pool of raw ICMP
// sockets, each checked out exclusively for one echo (write, then blocking
// read-with-deadline on that same socket) so replies never need
// demultiplexing across concurrently-checked-out sockets — the same
// single-owner-per-call shape as icmpnative_windows.go's handle pool, for
// the same reason: one shared instance is called concurrently from up to
// ping.workers per-target goroutines (sched.go).
type icmpLinuxProber struct {
	conns     chan *icmp.PacketConn
	handleCap int

	// network selects the socket flavor (icmpNetworkRaw or icmpNetworkDgram).
	// It changes three things: the ListenPacket network, the address type
	// WriteTo requires, and reply matching — on dgram sockets the kernel
	// rewrites the echo ID to the socket's own identifier and only delivers
	// replies to this socket's requests, so matching is by Seq alone.
	network string

	createMu sync.Mutex
	created  int

	id  int
	seq uint32 // atomic

	mu       sync.Mutex
	closed   bool
	activeWG sync.WaitGroup
	shutdown chan struct{}
}

func newICMPLinuxProber(handleCap int, network string) *icmpLinuxProber {
	if handleCap < 1 {
		handleCap = 1
	}
	return &icmpLinuxProber{
		conns:     make(chan *icmp.PacketConn, handleCap),
		handleCap: handleCap,
		network:   network,
		id:        os.Getpid() & 0xffff,
		shutdown:  make(chan struct{}),
	}
}

func (p *icmpLinuxProber) selfTest() error {
	c, err := icmp.ListenPacket(p.network, "0.0.0.0")
	if err != nil {
		return fmt.Errorf("%s ICMP socket unavailable: %w", p.network, err)
	}
	defer c.Close()

	_, class, err := p.echoOnConn(c, net.IPv4(127, 0, 0, 1), 2000)
	if err != nil {
		return err
	}
	if class == classInfra {
		return errors.New("self-test echo to 127.0.0.1 returned an infra-class result")
	}
	// classSuccess or classTargetFailure both prove the raw socket path
	// itself works — either a real reply or a real "no response" decision;
	// only classInfra means the socket/syscall path itself is broken.
	return nil
}

// acquireConn returns a pooled connection, lazily creating one if the pool
// hasn't reached handleCap yet, or waiting on the pool otherwise. Honors
// shutdown/ctx so a blocked waiter doesn't hold up Close indefinitely.
func (p *icmpLinuxProber) acquireConn(ctx context.Context) (*icmp.PacketConn, error) {
	select {
	case c := <-p.conns:
		return c, nil
	default:
	}

	p.createMu.Lock()
	if p.created < p.handleCap {
		c, err := icmp.ListenPacket(p.network, "0.0.0.0")
		if err == nil {
			p.created++
			p.createMu.Unlock()
			return c, nil
		}
		p.createMu.Unlock()
		return nil, err
	}
	p.createMu.Unlock()

	select {
	case c := <-p.conns:
		return c, nil
	case <-p.shutdown:
		return nil, errors.New("prober closed")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// releaseConn returns c to the pool. Never blocks: the channel is sized to
// handleCap and a released connection was always checked out from either the
// channel or the created<handleCap path, so there is always room — except
// when a previous discardConn already freed this slot's "created" count
// without shrinking the channel's capacity, in which case the surplus
// connection is just closed instead of blocking.
func (p *icmpLinuxProber) releaseConn(c *icmp.PacketConn) {
	select {
	case p.conns <- c:
	default:
		c.Close()
	}
}

// discardConn closes a connection that just errored (classInfra) instead of
// returning it to the pool, and frees its slot so acquireConn can create a
// fresh replacement later.
func (p *icmpLinuxProber) discardConn(c *icmp.PacketConn) {
	c.Close()
	p.createMu.Lock()
	p.created--
	p.createMu.Unlock()
}

// Close closes every pooled connection, following the same shutdown
// ordering as icmpNativeProber.Close (icmpnative_windows.go): mark closed
// under mu (atomically with active-call registration in Probe, closing the
// check-then-register race), wait for in-flight Probe calls to finish, only
// then drain and close the pool.
func (p *icmpLinuxProber) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.shutdown)
	p.mu.Unlock()

	p.activeWG.Wait()

	close(p.conns)
	for c := range p.conns {
		c.Close()
	}
	return nil
}

// Probe implements Prober.
func (p *icmpLinuxProber) Probe(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome {
	if ctx == nil {
		ctx = context.Background()
	}
	burst = normalizeBurst(burst)

	dest := net.ParseIP(ip)
	if dest == nil || dest.To4() == nil {
		// Hostnames/IPv6 are out of this raw-socket path's scope, mirroring
		// icmpnative_windows.go's IPv4-literal-only native scope — TCP
		// already covers everything else.
		return (&TCPProbe{}).Probe(ctx, ip, timeoutMs, burst)
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ProbeOutcome{}
	}
	p.activeWG.Add(1)
	p.mu.Unlock()
	defer p.activeWG.Done()

	sent, usable, successes := 0, 0, 0
	var samples []int

burstLoop:
	for i := 0; i < burst; i++ {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-p.shutdown:
			break burstLoop
		default:
		}
		sent++

		c, aerr := p.acquireConn(ctx)
		if aerr != nil {
			// Could not get a connection (shutdown/ctx) — no attempt was
			// actually made, so this echo produced no evidence at all.
			continue
		}

		rtt, class, eerr := p.echoOnConn(c, dest, timeoutMs)
		if eerr != nil {
			metrics.ICMPInfraErrorsTotal.Inc()
			p.discardConn(c)
			continue
		}
		p.releaseConn(c)

		if class == classInfra {
			metrics.ICMPInfraErrorsTotal.Inc()
			continue
		}
		usable++
		if class == classSuccess {
			successes++
			samples = append(samples, rtt)
		}
	}

	sr := 0.0
	if usable > 0 {
		sr = float64(successes) / float64(usable)
	}
	avg, jit := avgAndJitter(samples)
	return ProbeOutcome{SuccessRate: sr, AvgLatencyMs: avg, JitterMs: jit, SentEchoes: sent, UsableEchoes: usable}
}

// echoOnConn sends one echo request on c and blocks until a matching reply
// arrives or timeoutMs elapses. c is assumed to be exclusively owned by the
// caller for the duration of this call (see icmpLinuxProber's doc comment),
// so replies never need demultiplexing by peer address — only the embedded
// ID+Seq, which this process/call pair set.
func (p *icmpLinuxProber) echoOnConn(c *icmp.PacketConn, dest net.IP, timeoutMs int) (rttMs int, class icmpOutcomeClass, err error) {
	if timeoutMs <= 0 {
		timeoutMs = 1000
	}
	seq := int(atomic.AddUint32(&p.seq, 1) & 0xffff)

	wm := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{ID: p.id, Seq: seq, Data: icmpLinuxPayload},
	}
	wb, merr := wm.Marshal(nil)
	if merr != nil {
		return 0, classInfra, merr
	}

	// Dgram ICMP sockets speak net.UDPAddr; raw sockets net.IPAddr.
	var dst net.Addr = &net.IPAddr{IP: dest}
	if p.network == icmpNetworkDgram {
		dst = &net.UDPAddr{IP: dest}
	}

	sentAt := time.Now()
	if _, werr := c.WriteTo(wb, dst); werr != nil {
		return 0, classInfra, werr
	}

	deadline := sentAt.Add(time.Duration(timeoutMs) * time.Millisecond)
	rb := make([]byte, 1500)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			// No matching reply arrived in time — real evidence the target
			// isn't responding, not an infra problem.
			return 0, classTargetFailure, nil
		}
		if serr := c.SetReadDeadline(time.Now().Add(remaining)); serr != nil {
			return 0, classInfra, serr
		}

		n, _, rerr := c.ReadFrom(rb)
		if rerr != nil {
			if ne, ok := rerr.(net.Error); ok && ne.Timeout() {
				return 0, classTargetFailure, nil
			}
			return 0, classInfra, rerr
		}

		rm, perr := icmp.ParseMessage(icmpProtoICMP, rb[:n])
		if perr != nil {
			// Malformed/unrelated datagram — keep waiting for the real reply
			// within the remaining deadline.
			continue
		}
		echo, ok := rm.Body.(*icmp.Echo)
		if rm.Type != ipv4.ICMPTypeEchoReply || !ok || echo.Seq != seq {
			// A reply for a different in-flight echo, or unrelated ICMP
			// traffic (e.g. an error for another flow) received on this raw,
			// unfiltered socket — not ours, keep waiting.
			continue
		}
		if p.network == icmpNetworkRaw && echo.ID != p.id {
			// Raw sockets see every echo reply on the host, so the ID must be
			// ours too. Dgram sockets can't check this: the kernel rewrites
			// the ID to a per-socket identifier and already delivers only
			// this socket's replies, so Seq alone identifies the echo.
			continue
		}

		rtt := int(time.Since(sentAt).Milliseconds())
		if rtt == 0 {
			rtt = 1
		}
		return rtt, classSuccess, nil
	}
}

func avgAndJitter(samples []int) (avg, jit int) {
	if len(samples) == 0 {
		return 0, 0
	}
	sum := 0
	for _, s := range samples {
		sum += s
	}
	avg = sum / len(samples)
	dev := 0.0
	for _, s := range samples {
		d := float64(s - avg)
		if d < 0 {
			d = -d
		}
		dev += d
	}
	jit = int(dev / float64(len(samples)))
	return avg, jit
}
