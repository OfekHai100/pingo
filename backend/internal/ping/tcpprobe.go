package ping

import (
	"context"
	"math"
	"net"
	"time"
)

type TCPProbe struct{}

func (p *TCPProbe) Probe(ctx context.Context, ip string, timeoutMs int, burst int) ProbeOutcome {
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

		attemptCtx, cancel := context.WithTimeout(ctx, probeAttemptTimeout(timeoutMs))
		start := time.Now()
		d := net.Dialer{}
		conn, err := d.DialContext(attemptCtx, "tcp", net.JoinHostPort(ip, "80"))
		cancel()
		if err == nil {
			conn.Close()
			successes++
			samples = append(samples, int(time.Since(start).Milliseconds()))
		}
	}
	// Every dial attempt produces real evidence (connected or definitively
	// failed/timed out) — no infrastructure-error concept on this path.
	sr := 0.0
	if sent > 0 {
		sr = float64(successes) / float64(sent)
	}
	avg, jit := 0, 0
	if len(samples) > 0 {
		sum := 0
		for _, s := range samples {
			sum += s
		}
		avg = sum / len(samples)
		// jitter ≈ mean absolute deviation
		dev := 0.0
		for _, s := range samples {
			dev += math.Abs(float64(s - avg))
		}
		jit = int(dev / float64(len(samples)))
	}
	return ProbeOutcome{SuccessRate: sr, AvgLatencyMs: avg, JitterMs: jit, SentEchoes: sent, UsableEchoes: sent}
}
