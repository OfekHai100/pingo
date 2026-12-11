package resource

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestGovernor_AppliesBootDerivedValues(t *testing.T) {
	host := HostStats{
		TotalRAMBytes:     8 * giB,
		AvailableRAMBytes: 6 * giB,
		TotalDiskBytes:    100 * giB,
		FreeDiskBytes:     50 * giB,
		NumCPU:            4,
	}
	settings := baseSettings()
	cfg := GovernorConfig{
		Enabled:                true,
		PollInterval:           time.Hour, // ticker will not fire during the test
		MaxWorkers:             256,
		MaxBurst:               3,
		AppDataBudgetCeilBytes: 28 * giB,
		Settings:               settings,
	}
	providers := Providers{
		Sensor:     func(string) (HostStats, error) { return host, nil },
		ProcessRSS: func() int64 { return 100 * miB },
		DBBytes:    func(context.Context) int64 { return giB },
	}

	var gotWorkers, gotGmp, gotBurst int
	var gotMem, gotBudget int64
	applied := false
	appliers := Appliers{
		SetWorkers:            func(n int) { gotWorkers = n; applied = true },
		SetGOMAXPROCS:         func(n int) { gotGmp = n },
		SetBurst:              func(n int) { gotBurst = n },
		SetMemoryLimitBytes:   func(b int64) { gotMem = b },
		SetAppDataBudgetBytes: func(b int64) { gotBudget = b },
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	StartGovernor(ctx, &wg, cfg, providers, appliers)
	cancel()
	wg.Wait()

	if !applied {
		t.Fatal("governor did not apply any budget on boot")
	}
	want := ComputeBudgets(Inputs{
		Host:                   host,
		ProcessRSSBytes:        100 * miB,
		AppDataUsageBytes:      giB,
		MaxWorkers:             256,
		MaxBurst:               3,
		AppDataBudgetCeilBytes: 28 * giB,
		Settings:               settings,
	})
	if gotWorkers != want.Workers {
		t.Fatalf("workers applied %d, want %d", gotWorkers, want.Workers)
	}
	if gotGmp != want.Gomaxprocs {
		t.Fatalf("gomaxprocs applied %d, want %d", gotGmp, want.Gomaxprocs)
	}
	if gotBurst != want.Burst {
		t.Fatalf("burst applied %d, want %d", gotBurst, want.Burst)
	}
	if gotMem != want.GomemlimitBytes {
		t.Fatalf("gomemlimit applied %d, want %d", gotMem, want.GomemlimitBytes)
	}
	if gotBudget != want.AppDataBudgetBytes {
		t.Fatalf("app_data budget applied %d, want %d", gotBudget, want.AppDataBudgetBytes)
	}
}

func TestGovernor_DisabledDoesNothing(t *testing.T) {
	sensed := false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	StartGovernor(ctx, &wg, GovernorConfig{Enabled: false}, Providers{
		Sensor: func(string) (HostStats, error) { sensed = true; return HostStats{}, nil },
	}, Appliers{})
	wg.Wait()
	if sensed {
		t.Fatal("a disabled governor must not sense or apply")
	}
}
