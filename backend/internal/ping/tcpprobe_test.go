package ping

import (
	"context"
	"testing"
	"time"
)

func TestTCPProbeReturnsQuicklyWhenContextCanceled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	outcome := (&TCPProbe{}).Probe(ctx, "203.0.113.1", 5000, 3)
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("canceled probe took %s, want under 100ms", elapsed)
	}
	if outcome.SuccessRate != 0 || outcome.AvgLatencyMs != 0 || outcome.JitterMs != 0 || outcome.SentEchoes != 0 || outcome.UsableEchoes != 0 {
		t.Fatalf("Probe() = %+v, want all zero values", outcome)
	}
}
