package config

import (
	"math"
	"math/rand"
	"testing"
)

func adaptiveTestPingConfig() PingConfig {
	return PingConfig{
		TimeoutMs: 1200,
		Burst:     3,
		BurstDown: 1,
		Workers:   256,
		Adaptive: AdaptiveConfig{
			TargetBusyFraction:    0.40,
			SpawnOverheadMs:       float64Ptr(25),
			UpRTTEstimateMs:       float64Ptr(20),
			FlickTimeoutFraction:  float64Ptr(0.5),
			FlickFleetFraction:    float64Ptr(0.15),
			MaxSpawnRate:          400,
			UpMinSeconds:          20,
			UpMaxSeconds:          120,
			FlickMinSeconds:       10,
			DownMinFloorSeconds:   10,
			DownMaxFloorSeconds:   60,
			DownMaxCeilingSeconds: 600,
		},
	}
}

func TestComputeAdaptiveIntervalsWorkedExamples(t *testing.T) {
	t.Parallel()

	tests := []struct {
		n    int
		want EffectiveIntervals
	}{
		{n: 500, want: EffectiveIntervals{UpSec: 20, FlickSec: 10, DownMinSec: 10, DownMaxSec: 60}},
		{n: 1000, want: EffectiveIntervals{UpSec: 20, FlickSec: 10, DownMinSec: 10, DownMaxSec: 60}},
		{n: 2500, want: EffectiveIntervals{UpSec: 30, FlickSec: 14, DownMinSec: 12, DownMaxSec: 60}},
		{n: 5000, want: EffectiveIntervals{UpSec: 38, FlickSec: 28, DownMinSec: 24, DownMaxSec: 96}},
		{n: 10000, want: EffectiveIntervals{UpSec: 75, FlickSec: 55, DownMinSec: 48, DownMaxSec: 192}},
	}

	p := adaptiveTestPingConfig()
	for _, tt := range tests {
		got := ComputeAdaptiveIntervals(tt.n, p)
		assertIntervalNear(t, tt.n, "up", got.UpSec, tt.want.UpSec, 10)
		assertIntervalNear(t, tt.n, "flickering", got.FlickSec, tt.want.FlickSec, 1)
		assertIntervalNear(t, tt.n, "down min", got.DownMinSec, tt.want.DownMinSec, 1)
		assertIntervalNear(t, tt.n, "down max", got.DownMaxSec, tt.want.DownMaxSec, 1)
	}
}

func TestComputeAdaptiveIntervalsProperties(t *testing.T) {
	t.Parallel()

	p := adaptiveTestPingConfig()
	rng := rand.New(rand.NewSource(42))
	previous := ComputeAdaptiveIntervals(0, p)
	for n := 1; n <= 50000; n++ {
		current := ComputeAdaptiveIntervals(n, p)
		if current.UpSec < previous.UpSec ||
			current.FlickSec < previous.FlickSec ||
			current.DownMinSec < previous.DownMinSec ||
			current.DownMaxSec < previous.DownMaxSec {
			t.Fatalf("intervals decreased at N=%d: previous=%+v current=%+v", n, previous, current)
		}
		if current.UpSec < p.Adaptive.UpMinSeconds || current.UpSec > p.Adaptive.UpMaxSeconds {
			t.Fatalf("UP interval outside bounds at N=%d: %+v", n, current)
		}
		if current.FlickSec < p.Adaptive.FlickMinSeconds || current.FlickSec > current.UpSec {
			t.Fatalf("FLICKERING interval outside bounds at N=%d: %+v", n, current)
		}
		if current.DownMinSec < p.Adaptive.DownMinFloorSeconds ||
			current.DownMaxSec < p.Adaptive.DownMaxFloorSeconds ||
			current.DownMaxSec > p.Adaptive.DownMaxCeilingSeconds {
			t.Fatalf("DOWN interval outside bounds at N=%d: %+v", n, current)
		}
		previous = current
	}

	for i := 0; i < 1000; i++ {
		n := rng.Intn(50000) + 1
		current := ComputeAdaptiveIntervals(n, p)
		ceilings := ComputeAdaptiveCeilings(n, p, current)
		meanDown := float64(current.DownMinSec+current.DownMaxSec) / 2
		costDown := float64(p.BurstDown) * (float64(p.TimeoutMs) + *p.Adaptive.SpawnOverheadMs) / 1000
		busy := float64(n) * costDown / meanDown
		budget := p.Adaptive.TargetBusyFraction * float64(p.Workers)
		if !ceilings.Down && busy > budget+1e-9 {
			t.Fatalf("DOWN budget exceeded without ceiling signal at N=%d: busy=%f budget=%f", n, busy, budget)
		}
	}
}

func TestComputeAdaptiveIntervalsRespectsPinsAndZeroCost(t *testing.T) {
	t.Parallel()

	p := adaptiveTestPingConfig()
	p.Adaptive.UpMinSeconds = 30
	p.Adaptive.UpMaxSeconds = 30
	p.Adaptive.SpawnOverheadMs = float64Ptr(0)

	got := ComputeAdaptiveIntervals(10000, p)
	if got.UpSec != 30 {
		t.Fatalf("pinned UP interval = %d, want 30", got.UpSec)
	}
}

func assertIntervalNear(t *testing.T, n int, label string, got, want, tolerance int) {
	t.Helper()
	if math.Abs(float64(got-want)) > float64(tolerance) {
		t.Fatalf("N=%d %s interval = %d, want %d (+/-%d)", n, label, got, want, tolerance)
	}
}
