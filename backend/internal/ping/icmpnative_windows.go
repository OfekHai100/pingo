//go:build windows

package ping

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"pinger/backend/internal/metrics"
)

var (
	modIphlpapi          = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile   = modIphlpapi.NewProc("IcmpCreateFile")
	procIcmpSendEcho     = modIphlpapi.NewProc("IcmpSendEcho")
	procIcmpCloseHandle  = modIphlpapi.NewProc("IcmpCloseHandle")
	invalidHandleValue   = ^uintptr(0)
)

// icmpEchoPayloadSize matches typical ping.exe payloads (32 bytes) so
// native and exec traffic look alike on the wire.
const icmpEchoPayloadSize = 32

var icmpEchoPayload = func() []byte {
	b := make([]byte, icmpEchoPayloadSize)
	for i := range b {
		b[i] = byte('a' + i%23)
	}
	return b
}()

// icmpReplyBufferSize is sizeof(icmpEchoReply32) + payload + 8, per the
// IcmpSendEcho docs (the extra 8 bytes accommodate an IP header the API may
// prepend). Undersized buffers are rejected/classified as infrastructure
// errors — see icmpnative_windows_test.go.
const icmpReplyBufferSize = icmpEchoReply32Size + icmpEchoPayloadSize + 8

// NewICMPNativeProber constructs a native-ICMP Prober backed by a bounded
// pool of IcmpSendEcho handles, with a circuit breaker that falls back to
// the exec ping.exe path (execProbe) when native infrastructure looks
// broken. handleCap should track the *effective* worker concurrency (the
// governor-applied count), not the static config ceiling — see the caller in
// icmpprobe_windows.go.
//
// killSwitch=false (ping.icmp_native: false) forces exec-only with the
// breaker bypassed entirely — a deployment can disable native ICMP outright.
func NewICMPNativeProber(handleCap int, killSwitch bool, execProbe func(ctx context.Context, ip string, timeoutMs int) (int, bool)) *icmpNativeProber {
	if handleCap < 1 {
		handleCap = 1
	}
	p := &icmpNativeProber{
		handles:    make(chan uintptr, handleCap),
		handleCap:  handleCap,
		breaker:    newICMPCircuitBreaker(),
		killSwitch: killSwitch,
		execProbe:  execProbe,
		shutdown:   make(chan struct{}),
	}
	if !killSwitch {
		return p
	}
	if err := p.selfTest(); err != nil {
		log.Printf("ping: native ICMP self-test failed, starting in exec-only mode: %v", err)
		p.breaker.TripNow()
	}
	return p
}

// icmpNativeProber implements Prober using IcmpSendEcho, falling back to an
// injected exec-based single-echo function per the three-outcome model and
// circuit breaker described in mem-reduction-plan.md Step 7.
//
// Concurrency model: there is one shared prober instance called concurrently
// from up to ping.workers per-target goroutines (sched.go) — there are no
// persistent worker goroutines to own handles 1:1, so a bounded pool (not a
// single handle, which would serialize the whole sweep) is lazily filled up
// to handleCap.
type icmpNativeProber struct {
	handles   chan uintptr
	handleCap int

	createMu sync.Mutex
	created  int

	breaker    *icmpCircuitBreaker
	killSwitch bool
	execProbe  func(ctx context.Context, ip string, timeoutMs int) (rttMs int, ok bool)

	// Shutdown coordination — see Close for the ordering this implements.
	mu       sync.Mutex
	closed   bool
	activeWG sync.WaitGroup
	shutdown chan struct{}
}

func (p *icmpNativeProber) selfTest() error {
	h, err := p.createHandle()
	if err != nil {
		return err
	}
	defer icmpCloseHandle(h)

	loopback := ipToLittleEndianScalar(net.IPv4(127, 0, 0, 1))
	_, status, apiErr := icmpSendEchoRaw(h, loopback, 2000)
	if apiErr != nil {
		return apiErr
	}
	class := classifyICMPStatus(status)
	if class == classInfra {
		return fmt.Errorf("self-test echo to 127.0.0.1 returned infra-class status %d", status)
	}
	// classSuccess or classTargetFailure both prove the native API itself
	// works (a real reply, or a real "no route"/timeout decision) — either
	// is fine for a startup self-test; only classInfra means the API path
	// itself is broken.
	return nil
}

func (p *icmpNativeProber) createHandle() (uintptr, error) {
	h, _, callErr := procIcmpCreateFile.Call()
	if h == 0 || h == invalidHandleValue {
		return 0, fmt.Errorf("IcmpCreateFile failed: %w", callErr)
	}
	return h, nil
}

func icmpCloseHandle(h uintptr) {
	procIcmpCloseHandle.Call(h) //nolint:errcheck
}

// acquireHandle returns a pooled handle, lazily creating one if the pool
// hasn't reached handleCap yet, or blocking on the pool otherwise. Honors
// shutdown so a blocked waiter wakes immediately on Close rather than
// holding up shutdown indefinitely.
func (p *icmpNativeProber) acquireHandle(ctx context.Context) (uintptr, bool) {
	select {
	case h := <-p.handles:
		return h, true
	default:
	}

	p.createMu.Lock()
	if p.created < p.handleCap {
		h, err := p.createHandle()
		if err == nil {
			p.created++
			p.createMu.Unlock()
			return h, true
		}
		// Failed to create — fall through to waiting on the pool; another
		// in-flight caller may return a handle.
	}
	p.createMu.Unlock()

	select {
	case h := <-p.handles:
		return h, true
	case <-p.shutdown:
		return 0, false
	case <-ctx.Done():
		return 0, false
	}
}

// releaseHandle returns h to the pool. This is always a non-blocking,
// panic-free send: acquireHandle only ever creates a handle while
// created < handleCap, and the channel buffer is sized to exactly
// handleCap, so the number of live handles (checked out + pooled) can never
// exceed the buffer's capacity — a release always has room. Close() cannot
// be racing this send: acquire+release always happen strictly inside the
// Probe() call that Close's activeWG.Wait() is blocked on, so
// close(p.handles) can only run after every in-flight release has already
// completed (see Close's doc comment) — sending to an already-closed
// channel here would panic, so this ordering guarantee is load-bearing, not
// a nicety.
func (p *icmpNativeProber) releaseHandle(h uintptr) {
	p.handles <- h
}

// Close implements a specified shutdown ordering: (1) mark closed so new
// Probe calls fail fast — atomically with active-call registration, under
// mu, to close the classic check-then-register race; (2) wait for all
// active Probe calls (counted from entry, not from handle checkout) to
// finish, with shutdown wired into the handle-acquisition select so blocked
// waiters wake immediately; (3) only then drain the channel and
// IcmpCloseHandle every handle. A handle released concurrently with step 3
// lands in the drain (releaseHandle always sends to or closes it, and the
// drain below keeps reading until the channel is empty AND created handles
// are accounted for).
func (p *icmpNativeProber) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.shutdown)
	p.mu.Unlock()

	p.activeWG.Wait()

	close(p.handles)
	for h := range p.handles {
		icmpCloseHandle(h)
	}
	return nil
}

// Probe implements Prober. burstDuration bound: burst × (native timeout +
// exec-fallback timeout) — IcmpSendEcho is synchronous and its per-call
// timeout is what actually bounds blocking; ctx cancellation cannot
// interrupt an in-flight native call.
func (p *icmpNativeProber) Probe(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome {
	if ctx == nil {
		ctx = context.Background()
	}
	burst = normalizeBurst(burst)

	// Atomic closed-check + registration — see Close's doc comment for the
	// race this closes.
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ProbeOutcome{}
	}
	p.activeWG.Add(1)
	p.mu.Unlock()
	defer p.activeWG.Done()

	parsedIP := net.ParseIP(ip)
	v4 := parsedIP.To4()
	if v4 == nil {
		// IPv6/hostname/unparseable — native path is IPv4-literal only
		// (mem-reduction-plan.md Step 7 scope). Run the whole burst through
		// exec directly, bypassing native/breaker entirely: this is not an
		// infrastructure problem with the native path, just out of its
		// scope, so it must never trip the breaker or count as a no-data
		// cycle for what is actually a normal, working exec-based probe.
		return p.execOnlyBurst(ctx, ip, timeoutMs, burst)
	}
	destAddr := ipToLittleEndianScalar(parsedIP)

	sent := 0
	usable := 0
	successes := 0
	var samples []int

burstLoop:
	for i := 0; i < burst; i++ {
		if ctx.Err() != nil {
			break
		}
		select {
		case <-p.shutdown:
			// A bare "break" here would only break the select, not this for
			// loop — the classic Go gotcha — hence the label.
			break burstLoop
		default:
		}
		sent++

		rtt, ok, wasUsable := p.echoOnce(ctx, destAddr, ip, timeoutMs)
		if !wasUsable {
			continue
		}
		usable++
		if ok {
			successes++
			if rtt > 0 {
				samples = append(samples, rtt)
			} else {
				// RoundTripTime==0 on success clamps to 1ms, matching the
				// exec path's existing <1ms behavior.
				samples = append(samples, 1)
			}
		}
	}

	sr := 0.0
	if usable > 0 {
		sr = float64(successes) / float64(usable)
	}
	avg, jit := avgAndJitter(samples)
	return ProbeOutcome{SuccessRate: sr, AvgLatencyMs: avg, JitterMs: jit, SentEchoes: sent, UsableEchoes: usable}
}

// execOnlyBurst runs the whole burst through execProbe with no native
// involvement — used for non-IPv4-literal targets (out of the native path's
// scope). Delegates to execBurstOutcome (icmpprobe_windows.go) so the
// burst/avg/jitter aggregation exists in exactly one place.
func (p *icmpNativeProber) execOnlyBurst(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome {
	if p.execProbe == nil {
		return ProbeOutcome{}
	}
	return execBurstOutcome(ctx, ip, timeoutMs, burst, p.execProbe)
}

// echoOnce runs a single echo, native or exec depending on breaker state,
// classifying the result into the three-outcome model. Returns
// wasUsable=false only when neither native nor an exec retry produced
// evidence (native infra error AND the exec retry itself could not run).
func (p *icmpNativeProber) echoOnce(ctx context.Context, destAddr uint32, ip string, timeoutMs int) (rttMs int, ok bool, wasUsable bool) {
	attemptNative, halfOpen := true, false
	if p.killSwitch {
		attemptNative, halfOpen = p.breaker.ShouldAttemptNative()
	} else {
		attemptNative = false
	}

	if attemptNative {
		h, gotHandle := p.acquireHandle(ctx)
		if gotHandle {
			rtt, status, apiErr := icmpSendEchoRaw(h, destAddr, timeoutMs)
			p.releaseHandle(h)

			if apiErr != nil {
				p.breaker.RecordNativeAttempt(true)
				if halfOpen {
					p.breaker.RecordHalfOpenResult(false)
				}
				metrics.ICMPInfraErrorsTotal.Inc()
			} else {
				class := classifyICMPStatus(status)
				infra := class == classInfra
				p.breaker.RecordNativeAttempt(infra)
				if halfOpen {
					p.breaker.RecordHalfOpenResult(!infra)
				}
				switch class {
				case classSuccess:
					if rtt == 0 {
						rtt = 1
					}
					return rtt, true, true
				case classTargetFailure:
					return 0, false, true
				case classInfra:
					metrics.ICMPInfraErrorsTotal.Inc()
					// fall through to exec retry below
				}
			}
		} else {
			// Could not get a handle (shutdown/ctx) — no native attempt was
			// actually made, so don't touch the breaker; just fall through
			// to the exec retry, consistent with "infra problems get one
			// immediate exec retry."
		}
	}

	// Exec retry — either the breaker says exec-only, or this specific
	// native call hit an infra error / couldn't get a handle.
	if p.execProbe == nil {
		return 0, false, false
	}
	rtt, ok := p.execProbe(ctx, ip, timeoutMs)
	return rtt, ok, true
}

// icmpSendEchoRaw performs one synchronous IcmpSendEcho call and decodes the
// reply. apiErr is non-nil only for a call-level failure (r1==0 with a
// non-ICMP-status GetLastError, or a return value indicating the buffer/API
// itself rejected the request) — a normal target-failure status (timeout,
// unreachable, ...) is returned via status, not apiErr.
func icmpSendEchoRaw(handle uintptr, destAddr uint32, timeoutMs int) (rttMs int, status uint32, apiErr error) {
	if timeoutMs <= 0 {
		timeoutMs = 1000
	}
	replyBuf := make([]byte, icmpReplyBufferSize)

	// unsafe.Pointer → uintptr conversions happen inline in the Call(...)
	// argument expressions — the rule that makes the runtime keep the
	// pointee valid for the syscall's duration. Do not hoist these into
	// local uintptr variables; that would break the guarantee.
	r1, _, callErr := procIcmpSendEcho.Call(
		handle,
		uintptr(destAddr),
		uintptr(unsafe.Pointer(&icmpEchoPayload[0])),
		uintptr(uint16(len(icmpEchoPayload))),
		0, // RequestOptions — NULL is documented-valid (no custom TTL/flags)
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(uint32(timeoutMs)),
	)

	reply := (*icmpEchoReply32)(unsafe.Pointer(&replyBuf[0]))

	if r1 == 0 {
		// r1==0 covers BOTH "a documented IP_STATUS failure" (reply.Status
		// carries it, e.g. IP_REQ_TIMED_OUT) and "the call itself could not
		// be made" (reply.Status is left as whatever was in the
		// zero-initialized buffer, typically 0/ipSuccess, which would be a
		// lie). Distinguish using GetLastError: IcmpSendEcho always sets it
		// on failure, and per the docs its value equals the reply's Status
		// field for the documented IP_STATUS failures — so a reply.Status
		// that doesn't match GetLastError() means the buffer was never
		// populated by the driver, i.e. a genuine API-level failure.
		lastErr, _ := callErr.(windows.Errno)
		if uint32(lastErr) != reply.Status {
			return 0, 0, fmt.Errorf("IcmpSendEcho call failed: %w", callErr)
		}
		return 0, reply.Status, nil
	}

	return int(reply.RoundTripTime), reply.Status, nil
}

// ipToLittleEndianScalar returns ip's IPv4 bytes reinterpreted as a
// little-endian uint32 scalar — the documented IPAddr memory layout
// (network byte order in memory) as seen through a Go integer on a
// little-endian architecture (amd64/arm64, this project's only Windows
// targets): 127.0.0.1 → 0x0100007F, not 0x7F000001. Empirically verified
// against real IcmpSendEcho replies during development.
func ipToLittleEndianScalar(ip net.IP) uint32 {
	v4 := ip.To4()
	if v4 == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v4)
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
