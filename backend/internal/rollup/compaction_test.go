package rollup

import (
	"strings"
	"testing"

	"pinger/backend/internal/config"
)

const gb = int64(1024 * 1024 * 1024)

func TestCompactionGateArithmeticWithinBudget(t *testing.T) {
	t.Parallel()
	// used=1GB, candidate=0.5GB, maxWAL=0.1GB, tempMargin=0, capacity=5GB.
	// required = 0.5 + 0.2 = 0.7GB; used+required = 1.7GB <= 0.85*5=4.25GB.
	required, ok, reason := compactionGateArithmetic(1*gb, gb/2, gb/10, 0, 5*gb)
	if !ok {
		t.Fatalf("expected the gate to pass, got reason: %s", reason)
	}
	wantRequired := gb/2 + 2*(gb/10)
	if required != wantRequired {
		t.Errorf("required = %d, want %d", required, wantRequired)
	}
}

func TestCompactionGateArithmeticExceedsBudget(t *testing.T) {
	t.Parallel()
	// used=4GB, candidate=1GB, maxWAL=0, capacity=5GB.
	// required = 1GB; used+required = 5GB > 0.85*5=4.25GB.
	_, ok, reason := compactionGateArithmetic(4*gb, gb, 0, 0, 5*gb)
	if ok {
		t.Fatal("expected the gate to refuse when used+required exceeds 85% of capacity")
	}
	if !strings.Contains(reason, "arithmetic gate") {
		t.Errorf("reason = %q, want it to mention the arithmetic gate", reason)
	}
}

func TestCompactionGateArithmeticIncludesTempFileMargin(t *testing.T) {
	t.Parallel()
	// Identical to the passing case above, but with a temp-file margin large
	// enough to push required over budget — proving the margin is actually
	// added, not silently dropped.
	_, okWithoutMargin, _ := compactionGateArithmetic(1*gb, gb/2, gb/10, 0, 5*gb)
	if !okWithoutMargin {
		t.Fatal("baseline (no margin) should pass")
	}
	_, okWithMargin, reason := compactionGateArithmetic(1*gb, gb/2, gb/10, 3*gb, 5*gb)
	if okWithMargin {
		t.Fatal("expected a 3GB temp-file margin to push required over the 85% budget")
	}
	if !strings.Contains(reason, "arithmetic gate") {
		t.Errorf("reason = %q, want it to mention the arithmetic gate", reason)
	}
}

func TestCompactionGateArithmeticDoublesMaxWAL(t *testing.T) {
	t.Parallel()
	// required must be candidateBytes + 2*maxWAL, not 1x — the plan
	// explicitly doubles it to absorb max_wal_size's soft-target overshoot.
	required, _, _ := compactionGateArithmetic(0, gb, gb, 0, 100*gb)
	want := gb + 2*gb
	if required != want {
		t.Errorf("required = %d, want %d (candidateBytes + 2*maxWAL)", required, want)
	}
}

func TestLogCompactionGateConfigDoesNotPanicWhenUnconfigured(t *testing.T) {
	t.Parallel()
	// Smoke test: must not panic on a zero-value config (VolumeCapacityGB=0,
	// no live-check path configured either).
	j := &RollupJob{cfg: &config.Config{}}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("logCompactionGateConfig panicked on zero-value config: %v", r)
		}
	}()
	j.logCompactionGateConfig()
}
