package rollup

import (
	"context"
	"sync"
	"testing"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
)

type retentionStoreStub struct {
	calls chan int
	stats db.StorageStats
}

func (s *retentionStoreStub) DropPartitionsOlderThanDays(_ context.Context, days int) error {
	s.calls <- days
	return nil
}

func (s *retentionStoreStub) GetStorageStats(context.Context) (db.StorageStats, error) {
	return s.stats, nil
}

func (s *retentionStoreStub) EnsureCurrentAndNextPartitions(context.Context) error {
	return nil
}

func retentionConfig() config.RollupConfig {
	return config.RollupConfig{
		PingHistoryRetentionDays:     30,
		AppDataBudgetGB:              36,
		NonHistoryReserveGB:          8,
		PingHistoryEstimatedRowBytes: 200,
		PingHistoryMinRetentionDays:  7,
		PingHistoryHardFloorDays:     1,
		PingHistoryPauseThresholdPct: 95,
	}
}

func TestStartPingHistoryRetentionRunsImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &retentionStoreStub{calls: make(chan int, 1)}
	var workers sync.WaitGroup

	controller := StartPingHistoryRetention(ctx, &workers, store, retentionConfig(), func() ProbeRateSnapshot {
		return ProbeRateSnapshot{
			TargetCount:    1115,
			UpCount:        169,
			DownCount:      946,
			UpSeconds:      20,
			DownMinSeconds: 10,
			DownMaxSeconds: 60,
		}
	})

	select {
	case days := <-store.calls:
		if days != 30 {
			t.Fatalf("retention days = %d, want 30", days)
		}
	case <-time.After(time.Second):
		t.Fatal("retention did not run immediately")
	}
	if got := controller.RetentionStatus().EffectiveRetentionDays; got != 30 {
		t.Fatalf("effective retention = %d, want 30", got)
	}

	cancel()
	workers.Wait()
}

func TestStartPingHistoryRetentionDisabledBudgetStillUsesConfiguredRetention(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &retentionStoreStub{calls: make(chan int, 1)}
	var workers sync.WaitGroup
	cfg := retentionConfig()
	cfg.AppDataBudgetGB = 0

	controller := StartPingHistoryRetention(ctx, &workers, store, cfg, nil)

	select {
	case days := <-store.calls:
		if days != 30 {
			t.Fatalf("retention days = %d, want 30", days)
		}
	case <-time.After(time.Second):
		t.Fatal("retention did not run immediately")
	}
	if controller.RetentionStatus().Enabled {
		t.Fatal("budget unexpectedly enabled")
	}

	cancel()
	workers.Wait()
}

func TestComputeRetentionStatusShortensForHigherWriteRate(t *testing.T) {
	cfg := retentionConfig()
	stats := db.StorageStats{DatabaseBytes: 8 << 30, PingHistoryBytes: 7 << 30}
	now := time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC)

	allUp := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount: 1115,
		UpCount:     1115,
		UpSeconds:   20,
	}, stats, now)
	if allUp.EffectiveRetentionDays != 21 {
		t.Fatalf("all-UP retention = %d, want 21", allUp.EffectiveRetentionDays)
	}

	allFlickering := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount:       1115,
		FlickeringCount:   1115,
		FlickeringSeconds: 10,
	}, stats, now)
	if allFlickering.EffectiveRetentionDays != 7 {
		t.Fatalf("all-FLICKERING retention = %d, want 7", allFlickering.EffectiveRetentionDays)
	}
	if allFlickering.MinimumCannotFit {
		t.Fatal("7-day floor should fit the configured 28 GiB history budget")
	}
}

func TestComputeRetentionStatusNeverExpandsConfiguredRetention(t *testing.T) {
	cfg := retentionConfig()
	status := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount: 10,
		UpCount:     10,
		UpSeconds:   120,
	}, db.StorageStats{}, time.Now())
	if status.EffectiveRetentionDays != cfg.PingHistoryRetentionDays {
		t.Fatalf(
			"effective retention = %d, want configured cap %d",
			status.EffectiveRetentionDays,
			cfg.PingHistoryRetentionDays,
		)
	}
}

func TestComputeRetentionStatusSignalsWhenMinimumCannotFit(t *testing.T) {
	cfg := retentionConfig()
	cfg.AppDataBudgetGB = 10
	cfg.NonHistoryReserveGB = 8
	status := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount:       1115,
		FlickeringCount:   1115,
		FlickeringSeconds: 10,
	}, db.StorageStats{}, time.Now())
	if !status.MinimumCannotFit {
		t.Fatal("expected minimum retention capacity warning")
	}
	// The budget is authoritative: when the soft minimum cannot fit, retention
	// drops to the hard floor (1) rather than holding 7 days over budget.
	if status.EffectiveRetentionDays != 1 {
		t.Fatalf("effective retention = %d, want hard floor 1", status.EffectiveRetentionDays)
	}
}

func TestComputeRetentionStatusDynamicReserveShrinksBudget(t *testing.T) {
	cfg := retentionConfig()
	// 18 GiB of non-history data far exceeds the 8 GiB configured reserve, so the
	// raw-history budget must shrink to 36 - 18 = 18 GiB rather than staying 28.
	stats := db.StorageStats{DatabaseBytes: 20 << 30, PingHistoryBytes: 2 << 30}
	status := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount: 1115,
		UpCount:     1115,
		UpSeconds:   20,
	}, stats, time.Now())

	if status.NonHistoryBytes != 18<<30 {
		t.Fatalf("non-history bytes = %d, want %d", status.NonHistoryBytes, int64(18)<<30)
	}
	if status.NonHistoryReserveBytes != 18<<30 {
		t.Fatalf("reserve = %d, want dynamic %d", status.NonHistoryReserveBytes, int64(18)<<30)
	}
	if status.PingHistoryBudgetBytes != 18<<30 {
		t.Fatalf("history budget = %d, want %d", status.PingHistoryBudgetBytes, int64(18)<<30)
	}
	// 18 GiB budget holds fewer days than the static 28 GiB would have (21).
	if status.EffectiveRetentionDays >= 21 {
		t.Fatalf("effective retention = %d, want < 21 under the shrunken budget", status.EffectiveRetentionDays)
	}
}

func TestComputeRetentionStatusDropsBelowSoftMinimumToHardFloor(t *testing.T) {
	cfg := retentionConfig()
	cfg.PingHistoryMinRetentionDays = 7
	cfg.PingHistoryHardFloorDays = 2
	cfg.AppDataBudgetGB = 10 // 2 GiB history budget after the 8 GiB reserve
	status := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount:       1115,
		FlickeringCount:   1115,
		FlickeringSeconds: 10,
	}, db.StorageStats{}, time.Now())

	if !status.MinimumCannotFit {
		t.Fatal("expected minimum-cannot-fit when 7 days exceed a 2 GiB budget")
	}
	if status.EffectiveRetentionDays != 2 {
		t.Fatalf("effective retention = %d, want hard floor 2 (below soft min 7)", status.EffectiveRetentionDays)
	}
}

func TestDecideHistoryWritePauseHysteresis(t *testing.T) {
	const budget = int64(100)
	// Not paused: only flips on once usage reaches 95 %.
	if decideHistoryWritePause(false, 94, budget, 95) {
		t.Fatal("should not pause below 95% of budget")
	}
	if !decideHistoryWritePause(false, 95, budget, 95) {
		t.Fatal("should pause at 95% of budget")
	}
	// Already paused: stays paused until usage drops below the resume margin (90 %).
	if !decideHistoryWritePause(true, 91, budget, 95) {
		t.Fatal("should remain paused at 91% (above 90% resume threshold)")
	}
	if decideHistoryWritePause(true, 89, budget, 95) {
		t.Fatal("should resume below 90% of budget")
	}
	// Disabled budget never pauses.
	if decideHistoryWritePause(true, 1_000, 0, 95) {
		t.Fatal("disabled budget must never pause writes")
	}
}

func TestComputeRetentionStatusUsesObservedGrowthWhenItIsHigher(t *testing.T) {
	cfg := retentionConfig()
	oldest := time.Now().AddDate(0, 0, -20)
	status := computeRetentionStatus(cfg, ProbeRateSnapshot{
		TargetCount: 10,
		UpCount:     10,
		UpSeconds:   120,
	}, db.StorageStats{
		PingHistoryBytes: 26 << 30,
		OldestSampleAt:   &oldest,
	}, time.Now())

	if status.EffectiveRetentionDays >= cfg.PingHistoryRetentionDays {
		t.Fatalf(
			"effective retention = %d, expected observed growth to shorten configured %d days",
			status.EffectiveRetentionDays,
			cfg.PingHistoryRetentionDays,
		)
	}
}

func TestComputeRetentionStatusWithBudgetOverrideShrinksHistoryBudget(t *testing.T) {
	cfg := retentionConfig() // static app budget 36 GiB, reserve 8 GiB → 28 GiB history
	snapshot := ProbeRateSnapshot{TargetCount: 1115, UpCount: 1115, UpSeconds: 20}

	// A governor override of 20 GiB (well under the static 36 GiB) must carve the
	// reserve out of the override, not the static budget: 20 - 8 = 12 GiB history.
	override := int64(20) << 30
	status := computeRetentionStatusWithBudget(cfg, snapshot, db.StorageStats{}, time.Now(), override)
	if status.AppDataBudgetBytes != override {
		t.Fatalf("app budget = %d, want override %d", status.AppDataBudgetBytes, override)
	}
	if want := int64(12) << 30; status.PingHistoryBudgetBytes != want {
		t.Fatalf("history budget = %d, want %d", status.PingHistoryBudgetBytes, want)
	}

	// The shrunken budget must hold fewer days than the static 28 GiB (21 days).
	full := computeRetentionStatus(cfg, snapshot, db.StorageStats{}, time.Now())
	if status.EffectiveRetentionDays >= full.EffectiveRetentionDays {
		t.Fatalf(
			"override retention = %d, want fewer than static %d",
			status.EffectiveRetentionDays, full.EffectiveRetentionDays,
		)
	}
}

func TestSetAppDataBudgetBytesClampsToStaticCeiling(t *testing.T) {
	c := &PingHistoryRetentionController{cfg: retentionConfig()} // static ceiling 36 GiB
	ceil := int64(36) << 30

	// Below the ceiling: used verbatim.
	c.SetAppDataBudgetBytes(20 << 30)
	if got := c.resolvedAppDataBudgetBytes(); got != 20<<30 {
		t.Fatalf("resolved = %d, want 20 GiB override", got)
	}
	// Above the ceiling: clamped down to the static maximum.
	c.SetAppDataBudgetBytes(100 << 30)
	if got := c.resolvedAppDataBudgetBytes(); got != ceil {
		t.Fatalf("resolved = %d, want clamp to static ceiling %d", got, ceil)
	}
	// Zero clears the override → static budget is authoritative again.
	c.SetAppDataBudgetBytes(0)
	if got := c.resolvedAppDataBudgetBytes(); got != ceil {
		t.Fatalf("resolved = %d, want static %d after clearing override", got, ceil)
	}
}
