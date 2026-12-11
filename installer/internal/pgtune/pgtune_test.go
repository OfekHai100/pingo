package pgtune

import "testing"

func gib(n uint64) uint64 { return n * 1024 * 1024 * 1024 }

// Table matches scripts/postgres-mem-limit.ps1's own floor/ceiling/rounding
// exactly (verified by hand against the PowerShell formula for each size).
func TestComputeMatchesPowerShellFormula(t *testing.T) {
	cases := []struct {
		name      string
		ramGiB    uint64
		wantLimit int
	}{
		{"4GB host clamps to floor", 4, 768},
		{"8GB host clamps to floor", 8, 768},
		{"16GB host: 5% rounds to 768", 16, 768},
		{"32GB host: 5% rounds to 1536", 32, 1536},
		{"64GB host clamps to ceiling", 64, 2048},
		{"128GB host clamps to ceiling", 128, 2048},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Compute(gib(c.ramGiB)).PostgresMemLimitMB
			if got != c.wantLimit {
				t.Errorf("Compute(%dGiB).PostgresMemLimitMB = %d, want %d", c.ramGiB, got, c.wantLimit)
			}
		})
	}
}

func TestComputeDerivedFields(t *testing.T) {
	l := Compute(gib(32))
	if l.PostgresMemLimitMB != 1536 {
		t.Fatalf("PostgresMemLimitMB = %d, want 1536", l.PostgresMemLimitMB)
	}
	if l.SharedBuffersMB != 384 { // 25% of 1536
		t.Errorf("SharedBuffersMB = %d, want 384", l.SharedBuffersMB)
	}
	if l.EffectiveCacheSizeMB != 768 { // 50% of 1536
		t.Errorf("EffectiveCacheSizeMB = %d, want 768", l.EffectiveCacheSizeMB)
	}
	if l.MaxConnections != 50 {
		t.Errorf("MaxConnections = %d, want 50", l.MaxConnections)
	}
	if l.TempFileLimitMB != 2048 {
		t.Errorf("TempFileLimitMB = %d, want 2048", l.TempFileLimitMB)
	}
}

func TestComputeNeverBelowFloor(t *testing.T) {
	l := Compute(gib(1)) // tiny/degenerate host
	if l.PostgresMemLimitMB != 768 {
		t.Errorf("PostgresMemLimitMB = %d, want floor 768", l.PostgresMemLimitMB)
	}
}

func TestComputeForHostReturnsSaneValue(t *testing.T) {
	l, err := ComputeForHost()
	if err != nil {
		t.Fatal(err)
	}
	if l.PostgresMemLimitMB < 768 || l.PostgresMemLimitMB > 2048 {
		t.Errorf("PostgresMemLimitMB out of expected clamp range: %d", l.PostgresMemLimitMB)
	}
	t.Logf("real host limits: %+v", l)
}
