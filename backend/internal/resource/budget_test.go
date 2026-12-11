package resource

import "testing"

const (
	miB = int64(1) << 20
	giB = int64(1) << 30
	tiB = int64(1) << 40
)

func baseSettings() Settings {
	return Settings{
		DiskShareTotal:  0.60,
		DiskShareAvail:  0.80,
		DiskMarginBytes: 5 * giB,
		DiskFloorBytes:  512 * miB,

		RAMShareTotal:        0.50,
		RAMShareAvail:        0.80,
		RAMMarginBytes:       512 * miB,
		RAMCapBytes:          4 * giB,
		GomemlimitFraction:   0.85,
		GomemlimitFloorBytes: 64 * miB,
		PerWorkerBytes:       8 * miB,
		WorkerRAMShare:       0.30,
		CriticalMarginBytes:  256 * miB,

		WorkersPerCPU:      32,
		GomaxprocsFraction: 1.0,
		WorkerFloor:        1,
		BurstFloor:         1,

		DBConnsPerCPU:  2,
		DBConnFloor:    4,
		DBMaxConnsCeil: 32,
		DBPerConnBytes: 12 * miB,
		DBConnRAMShare: 0.25,

		MinViableRAMBytes:  96 * miB,
		MinViableDiskBytes: 256 * miB,
	}
}

func roomyInputs() Inputs {
	return Inputs{
		Host: HostStats{
			TotalRAMBytes:     64 * giB,
			AvailableRAMBytes: 60 * giB,
			TotalDiskBytes:    tiB,
			FreeDiskBytes:     900 * giB,
			NumCPU:            8,
		},
		ProcessRSSBytes:        200 * miB,
		AppDataUsageBytes:      100 * miB,
		MaxWorkers:             256,
		MaxBurst:               3,
		AppDataBudgetCeilBytes: 28 * giB,
		Settings:               baseSettings(),
	}
}

func TestComputeBudgets_RoomyHostPlateausAtCeilings(t *testing.T) {
	b := ComputeBudgets(roomyInputs())

	if b.RAMBudgetBytes != 4*giB {
		t.Fatalf("ram budget = %d, want cap %d", b.RAMBudgetBytes, 4*giB)
	}
	if b.AppDataBudgetBytes != 28*giB {
		t.Fatalf("app_data budget = %d, want ceiling %d", b.AppDataBudgetBytes, 28*giB)
	}
	// workersRAM = (4 GiB * 0.30) / 8 MiB = 153; workersCPU = 8*32 = 256; ceiling 256.
	if b.Workers != 153 {
		t.Fatalf("workers = %d, want 153 (RAM-bound)", b.Workers)
	}
	if b.Gomaxprocs != 8 {
		t.Fatalf("gomaxprocs = %d, want 8", b.Gomaxprocs)
	}
	if b.Burst != 3 {
		t.Fatalf("burst = %d, want full 3", b.Burst)
	}
	if b.MinViableBreached || b.Shedding {
		t.Fatalf("roomy host must not breach/shed: breach=%v shed=%v", b.MinViableBreached, b.Shedding)
	}
}

func TestComputeBudgets_NeverExceedsCeilingOnHugeHost(t *testing.T) {
	in := roomyInputs()
	in.Host.TotalRAMBytes = 1024 * giB
	in.Host.AvailableRAMBytes = 1000 * giB
	in.Host.TotalDiskBytes = 100 * tiB
	in.Host.FreeDiskBytes = 90 * tiB
	in.Host.NumCPU = 128
	b := ComputeBudgets(in)

	if b.RAMBudgetBytes > in.Settings.RAMCapBytes {
		t.Fatalf("ram budget %d exceeded cap %d on huge host", b.RAMBudgetBytes, in.Settings.RAMCapBytes)
	}
	if b.AppDataBudgetBytes > in.AppDataBudgetCeilBytes {
		t.Fatalf("app_data %d exceeded ceiling %d", b.AppDataBudgetBytes, in.AppDataBudgetCeilBytes)
	}
	if b.Workers > in.MaxWorkers {
		t.Fatalf("workers %d exceeded ceiling %d", b.Workers, in.MaxWorkers)
	}
}

func TestComputeBudgets_SmallHostScalesDownTogether(t *testing.T) {
	in := roomyInputs()
	in.Host = HostStats{
		TotalRAMBytes:     giB,
		AvailableRAMBytes: 400 * miB,
		TotalDiskBytes:    20 * giB,
		FreeDiskBytes:     6 * giB,
		NumCPU:            1,
	}
	in.ProcessRSSBytes = 50 * miB
	in.AppDataUsageBytes = 0
	b := ComputeBudgets(in)

	if b.RAMBudgetBytes != 64*miB {
		t.Fatalf("ram budget = %d, want floor %d", b.RAMBudgetBytes, 64*miB)
	}
	if b.GomemlimitBytes != 64*miB {
		t.Fatalf("gomemlimit = %d, want floor %d", b.GomemlimitBytes, 64*miB)
	}
	if b.Workers != 2 { // (64 MiB * 0.30)/8 MiB = 2
		t.Fatalf("workers = %d, want 2", b.Workers)
	}
	if b.Burst != 1 { // workers <= 2 -> burst floor
		t.Fatalf("burst = %d, want floor 1", b.Burst)
	}
	if b.Gomaxprocs != 1 {
		t.Fatalf("gomaxprocs = %d, want 1", b.Gomaxprocs)
	}
	if b.AppDataBudgetBytes != 512*miB {
		t.Fatalf("app_data = %d, want disk floor %d", b.AppDataBudgetBytes, 512*miB)
	}
	if b.MinViableBreached || b.Shedding {
		t.Fatalf("400 MiB avail is above floors: breach=%v shed=%v", b.MinViableBreached, b.Shedding)
	}
}

func TestComputeBudgets_LoadShedOnCriticalRAM(t *testing.T) {
	in := roomyInputs()
	in.Host.TotalRAMBytes = 2 * giB
	in.Host.AvailableRAMBytes = 200 * miB // below 256 MiB critical, above 96 MiB min-viable
	in.Host.NumCPU = 4
	b := ComputeBudgets(in)

	if !b.Shedding {
		t.Fatal("expected shedding when available RAM below critical margin")
	}
	if b.Workers != in.Settings.WorkerFloor || b.Burst != in.Settings.BurstFloor {
		t.Fatalf("shedding must floor workers/burst: workers=%d burst=%d", b.Workers, b.Burst)
	}
	if b.MinViableBreached {
		t.Fatal("200 MiB is above the 96 MiB min-viable floor")
	}
}

func TestComputeBudgets_MinViableGateOnTinyHost(t *testing.T) {
	in := roomyInputs()
	in.Host.TotalRAMBytes = giB
	in.Host.AvailableRAMBytes = 50 * miB // below 96 MiB min-viable
	b := ComputeBudgets(in)

	if !b.MinViableBreached {
		t.Fatal("expected min-viable breach")
	}
	if b.Workers != 1 || b.Burst != 1 {
		t.Fatalf("breach must hold smallest footprint: workers=%d burst=%d", b.Workers, b.Burst)
	}
	if b.GomemlimitBytes != in.Settings.GomemlimitFloorBytes {
		t.Fatalf("breach gomemlimit = %d, want floor %d", b.GomemlimitBytes, in.Settings.GomemlimitFloorBytes)
	}
}

func TestComputeBudgets_DiskManagementOffWhenNoCeiling(t *testing.T) {
	in := roomyInputs()
	in.AppDataBudgetCeilBytes = 0 // storage guard disabled
	b := ComputeBudgets(in)
	if b.AppDataBudgetBytes != 0 {
		t.Fatalf("app_data override = %d, want 0 (no disk management)", b.AppDataBudgetBytes)
	}
}

func TestComputeBudgets_DiskBudgetNeverExceedsFreeSpace(t *testing.T) {
	in := roomyInputs()
	in.Host.TotalDiskBytes = 20 * giB
	in.Host.FreeDiskBytes = 300 * miB // small, but above the 256 MiB min-viable
	in.AppDataUsageBytes = 0
	b := ComputeBudgets(in)

	if b.AppDataBudgetBytes > in.Host.FreeDiskBytes {
		t.Fatalf("app_data budget %d exceeds free disk %d", b.AppDataBudgetBytes, in.Host.FreeDiskBytes)
	}
}

func TestComputeBudgets_DBPoolScalesWithHost(t *testing.T) {
	// Roomy 8-core host: CPU-bound (8 * 2 = 16), under the 32 ceiling.
	b := ComputeBudgets(roomyInputs())
	if b.DBMaxConns != 16 {
		t.Fatalf("db max_conns = %d, want 16 (CPU-bound: 8 × 2)", b.DBMaxConns)
	}
	if b.DBMinConns != 2 { // 16/6 = 2
		t.Fatalf("db min_conns = %d, want 2", b.DBMinConns)
	}

	// Huge host: clamped to the db.max_conns ceiling, never above.
	huge := roomyInputs()
	huge.Host.NumCPU = 128
	huge.Host.TotalRAMBytes = 1024 * giB
	huge.Host.AvailableRAMBytes = 1000 * giB
	hb := ComputeBudgets(huge)
	if hb.DBMaxConns != huge.Settings.DBMaxConnsCeil {
		t.Fatalf("db max_conns = %d, want ceiling %d on huge host", hb.DBMaxConns, huge.Settings.DBMaxConnsCeil)
	}

	// Tiny host: floored, never below DBConnFloor.
	tiny := roomyInputs()
	tiny.Host = HostStats{TotalRAMBytes: giB, AvailableRAMBytes: 400 * miB, TotalDiskBytes: 20 * giB, FreeDiskBytes: 6 * giB, NumCPU: 1}
	tb := ComputeBudgets(tiny)
	if tb.DBMaxConns != tiny.Settings.DBConnFloor {
		t.Fatalf("db max_conns = %d, want floor %d on tiny host", tb.DBMaxConns, tiny.Settings.DBConnFloor)
	}
	if tb.DBMinConns < 2 {
		t.Fatalf("db min_conns = %d, want >= 2", tb.DBMinConns)
	}
}

func TestComputeBudgets_DBPoolDisabledWhenNoCeiling(t *testing.T) {
	in := roomyInputs()
	in.Settings.DBMaxConnsCeil = 0 // pool derivation off (e.g. governor disabled)
	b := ComputeBudgets(in)
	if b.DBMaxConns != 0 || b.DBMinConns != 0 {
		t.Fatalf("expected no DB pool derivation, got max=%d min=%d", b.DBMaxConns, b.DBMinConns)
	}
}

func TestComputeBudgets_MoreRAMIsMonotonicInWorkers(t *testing.T) {
	prev := 0
	for _, gb := range []int64{1, 2, 4, 8, 16, 32, 64} {
		in := roomyInputs()
		in.Host.TotalRAMBytes = gb * giB
		in.Host.AvailableRAMBytes = gb * giB * 9 / 10
		in.Host.NumCPU = 16 // keep CPU non-binding
		b := ComputeBudgets(in)
		if b.Workers < prev {
			t.Fatalf("workers dropped as RAM grew: %d GiB -> %d workers (prev %d)", gb, b.Workers, prev)
		}
		prev = b.Workers
	}
}
