//go:build windows

package ping

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var pingTimePattern = regexp.MustCompile(`time[=<]\s*(\d+)ms`)

// ICMPProbe is the pure-exec (ping.exe) prober — kept as the always-available
// fallback: NewICMPProbe wraps it in native ICMP when
// ping.EffectiveICMPNative() is true, and every echo classInfra/native-
// unavailable case in icmpnative_windows.go retries through execEchoOnce,
// the same single-echo primitive this type's Probe loops over.
type ICMPProbe struct{}

// NewICMPProbe constructs the Windows Prober: native IcmpSendEcho (bounded
// handle pool sized to handleCap, with a circuit breaker falling back to
// exec) when nativeEnabled, or a plain exec-only ICMPProbe otherwise. The
// returned value also implements io.Closer when native is enabled — callers
// should type-assert and Close it at shutdown (see sched.go).
func NewICMPProbe(handleCap int, nativeEnabled bool) Prober {
	if !nativeEnabled {
		return &ICMPProbe{}
	}
	return NewICMPNativeProber(handleCap, true, execEchoOnce)
}

func (p *ICMPProbe) Probe(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome {
	return execBurstOutcome(ctx, ip, timeoutMs, burst, execEchoOnce)
}

// execBurstOutcome runs burst echoes through echo (an execEchoOnce-shaped
// single-echo function) and aggregates them into a ProbeOutcome. Shared by
// ICMPProbe.Probe (always exec) and icmpNativeProber's non-IPv4/exec-only
// paths (icmpnative_windows.go) so the burst/avg/jitter aggregation logic
// exists in exactly one place. Every attempted echo on this path produces
// real evidence (success or a definite failure) — there is no
// infrastructure-error concept off the native path — so UsableEchoes always
// equals what was actually sent.
func execBurstOutcome(ctx context.Context, ip string, timeoutMs int, burst int, echo func(context.Context, string, int) (int, bool)) ProbeOutcome {
	if ctx == nil {
		ctx = context.Background()
	}
	burst = normalizeBurst(burst)

	sent := 0
	successes := 0
	var samples []int

	for i := 0; i < burst; i++ {
		if ctx.Err() != nil {
			break
		}
		sent++

		rtt, ok := echo(ctx, ip, timeoutMs)
		if ok {
			successes++
			// rtt == 0 is the "ttl= found but no parseable RTT text" sentinel
			// (locale-specific ping.exe output) — exclude it from the avg/jitter
			// sample set rather than let it drag latency toward zero, matching
			// how downstream analytics already exclude non-positive latency (§11).
			if rtt > 0 {
				samples = append(samples, rtt)
			}
		}
	}

	sr := 0.0
	if sent > 0 {
		sr = float64(successes) / float64(sent)
	}
	avg, jit := avgAndJitter(samples)
	return ProbeOutcome{SuccessRate: sr, AvgLatencyMs: avg, JitterMs: jit, SentEchoes: sent, UsableEchoes: sent}
}

// execEchoOnce runs one echo through ping.exe with the same timeout envelope
// ICMPProbe.Probe has always used. Matches the (ctx, ip, timeoutMs) -> (rtt,
// ok) shape icmpNativeProber expects for its exec fallback.
func execEchoOnce(ctx context.Context, ip string, timeoutMs int) (int, bool) {
	attemptCtx, cancel := context.WithTimeout(ctx, probeAttemptTimeout(timeoutMs)+500*time.Millisecond)
	defer cancel()
	return pingOnce(attemptCtx, ip, timeoutMs)
}

func pingOnce(ctx context.Context, ip string, timeoutMs int) (int, bool) {
	if timeoutMs <= 0 {
		timeoutMs = 1000
	}

	cmd := exec.CommandContext(ctx, "ping", "-n", "1", "-w", strconv.Itoa(timeoutMs), ip)
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return 0, false
	}

	return parsePingOutput(string(out), err)
}

// parsePingOutput decides success and RTT from raw ping.exe output. Split out
// from pingOnce so the locale-fallback decision is unit-testable without
// shelling out to a real ping.exe process.
func parsePingOutput(out string, cmdErr error) (int, bool) {
	text := strings.ToLower(out)

	// "ttl=" is a stable success marker in Windows ping output.
	if !strings.Contains(text, "ttl=") {
		return 0, false
	}

	if m := pingTimePattern.FindStringSubmatch(text); len(m) == 2 {
		if rtt, convErr := strconv.Atoi(m[1]); convErr == nil {
			return rtt, true
		}
	}

	// Some responses may show "time<1ms" in locale-specific ways.
	if strings.Contains(text, "time<") {
		return 1, true
	}

	if cmdErr != nil {
		return 0, false
	}

	// Fallback: ttl= confirms a real echo reply, but the RTT text didn't match
	// either known pattern — most likely a non-English Windows locale where
	// "time=" is translated. Returning timeoutMs here would fabricate a fake
	// multi-hundred-ms latency spike for what may be a fast, healthy ping;
	// returning 0 instead signals "no valid RTT sample" (§11: callers exclude
	// non-positive latency from avg/jitter/rollup stats) while still counting
	// the probe as successful, since the device did in fact respond.
	return 0, true
}
