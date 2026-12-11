package sched

import (
	"testing"

	"pinger/backend/internal/domain"
)

func TestNonLoopbackDeviceCounts(t *testing.T) {
	t.Parallel()

	mk := func(id int64, ip, status string) *TargetState {
		return NewTargetState(id, ip, status, domain.QualityGood, testThresholds(1))
	}

	scheduler := &Scheduler{
		states: map[int64]*TargetState{
			1: mk(1, "10.0.0.1", domain.StatusDown),
			2: mk(2, "10.0.0.2", domain.StatusDown),
			3: mk(3, "10.0.0.3", domain.StatusUp),
			4: mk(4, "127.0.0.1", domain.StatusDown), // loopback, excluded
			5: mk(5, "::1", domain.StatusDown),       // loopback, excluded
		},
	}

	down, total := scheduler.NonLoopbackDeviceCounts()
	if down != 2 {
		t.Fatalf("down = %d, want 2", down)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
}

func TestNonLoopbackDeviceCountsAllDown(t *testing.T) {
	t.Parallel()

	mk := func(id int64, ip, status string) *TargetState {
		return NewTargetState(id, ip, status, domain.QualityGood, testThresholds(1))
	}

	scheduler := &Scheduler{
		states: map[int64]*TargetState{
			1: mk(1, "10.0.0.1", domain.StatusDown),
			2: mk(2, "10.0.0.2", domain.StatusDown),
		},
	}

	down, total := scheduler.NonLoopbackDeviceCounts()
	if down != total || total != 2 {
		t.Fatalf("down=%d total=%d, want down==total==2", down, total)
	}
}

func TestNonLoopbackDeviceCountsEmpty(t *testing.T) {
	t.Parallel()

	scheduler := &Scheduler{states: map[int64]*TargetState{}}

	down, total := scheduler.NonLoopbackDeviceCounts()
	if down != 0 || total != 0 {
		t.Fatalf("down=%d total=%d, want 0/0", down, total)
	}
}
