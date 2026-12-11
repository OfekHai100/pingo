package voltune

import "testing"

func gib(n uint64) uint64 { return n * 1024 * 1024 * 1024 }

func TestComputeAppliesSafetyFraction(t *testing.T) {
	cases := []struct {
		name       string
		freeGiB    uint64
		wantVolGB  int
	}{
		{"64GB free -> 32GB gate (matches dev config's ~53% ratio ballpark)", 64, 32},
		{"10GB free -> 5GB gate", 10, 5},
		{"1GB free clamps to floor", 1, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Compute(gib(c.freeGiB))
			if got != c.wantVolGB {
				t.Errorf("Compute(%dGiB) = %d, want %d", c.freeGiB, got, c.wantVolGB)
			}
		})
	}
}

func TestComputeZeroFreeBytesDisablesGate(t *testing.T) {
	if got := Compute(0); got != 0 {
		t.Errorf("Compute(0) = %d, want 0 (gate disabled)", got)
	}
}
