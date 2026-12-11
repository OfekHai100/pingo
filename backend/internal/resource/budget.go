package resource

import "math"

// Settings holds the resolved numeric tunables for the budget math (defaults
// applied by config). All shares are fractions in (0,1]; all *Bytes are absolute.
type Settings struct {
	// Disk
	DiskShareTotal float64
	DiskShareAvail float64
	DiskMarginBytes int64
	DiskFloorBytes  int64 // small absolute floor so the storage guard always has something to work with

	// RAM
	RAMShareTotal        float64
	RAMShareAvail        float64
	RAMMarginBytes       int64
	RAMCapBytes          int64 // absolute ceiling for the RAM budget (resource.ram.cap_mb)
	GomemlimitFraction   float64
	GomemlimitFloorBytes int64
	PerWorkerBytes       int64
	WorkerRAMShare       float64
	CriticalMarginBytes  int64 // available-RAM level below which the load-shed valve engages

	// CPU / workers
	WorkersPerCPU      int
	GomaxprocsFraction float64
	WorkerFloor        int
	BurstFloor         int

	// DB connection pool (host-derived once at boot; pgx pools cannot be
	// resized after construction, so these are consumed at startup only).
	DBConnsPerCPU  int     // connections per CPU core (dominant driver)
	DBConnFloor    int     // minimum pool size on a constrained host
	DBMaxConnsCeil int     // operator's db.max_conns ceiling; 0 disables pool derivation
	DBPerConnBytes int64   // RAM charged per connection for the secondary RAM cap
	DBConnRAMShare float64 // share of the RAM budget usable for connections

	// Minimum-viable-host gate
	MinViableRAMBytes  int64
	MinViableDiskBytes int64
}

// Inputs bundles the live host snapshot, our own footprint, and the static
// config ceilings the governor must stay within.
type Inputs struct {
	Host              HostStats
	ProcessRSSBytes   int64 // U for RAM (own process footprint)
	AppDataUsageBytes int64 // U for disk (current DB size)

	MaxWorkers             int   // ping.workers — absolute worker ceiling
	MaxBurst               int   // ping.burst — absolute burst ceiling
	AppDataBudgetCeilBytes int64 // rollup.app_data_budget_gb — disk ceiling; 0 disables disk management

	Settings Settings
}

// Budgets is the derived plan: what every governed knob should be set to.
type Budgets struct {
	AppDataBudgetBytes int64 // 0 = do not override the storage guard (disk management off)
	RAMBudgetBytes     int64
	GomemlimitBytes    int64
	Workers            int
	Gomaxprocs         int
	Burst              int
	DBMaxConns         int // host-derived pool ceiling, applied at boot (0 = leave configured value)
	DBMinConns         int
	MinViableBreached  bool
	Shedding           bool // RAM load-shed valve engaged
}

// ComputeBudgets is the pure heart of the governor: given the host snapshot and
// the static ceilings, it derives every knob via clamp(min(share-of-total,
// share-of-available) − margin, floor, ceil). Scarce host → scale down to the
// floor; roomy host → plateau at the ceiling. Never unbounded, never zero.
func ComputeBudgets(in Inputs) Budgets {
	s := in.Settings
	h := in.Host
	var b Budgets

	// ---- RAM budget ----
	ramByTotal := scale(h.TotalRAMBytes, s.RAMShareTotal)
	ramByAvail := scale(h.AvailableRAMBytes+in.ProcessRSSBytes, s.RAMShareAvail)
	ramUsable := minInt64(ramByTotal, ramByAvail) - s.RAMMarginBytes
	b.RAMBudgetBytes = clampInt64(ramUsable, s.GomemlimitFloorBytes, s.RAMCapBytes)
	b.GomemlimitBytes = maxInt64(scale(b.RAMBudgetBytes, s.GomemlimitFraction), s.GomemlimitFloorBytes)

	// ---- Workers (RAM × CPU, capped by the static ceiling) ----
	workersRAM := math.MaxInt32
	if s.PerWorkerBytes > 0 {
		workersRAM = int(float64(b.RAMBudgetBytes) * s.WorkerRAMShare / float64(s.PerWorkerBytes))
	}
	workersCPU := h.NumCPU * s.WorkersPerCPU
	workers := minInt(minInt(workersRAM, workersCPU), in.MaxWorkers)
	if workers < s.WorkerFloor {
		workers = s.WorkerFloor
	}
	b.Workers = workers

	// ---- GOMAXPROCS ----
	gmp := int(math.Round(float64(h.NumCPU) * s.GomaxprocsFraction))
	b.Gomaxprocs = clampInt(gmp, 1, maxInt(h.NumCPU, 1))

	// ---- Burst (steps down on a constrained host → cheaper probes) ----
	burst := in.MaxBurst
	switch {
	case workers <= 2:
		burst = s.BurstFloor
	case workers <= 8 && burst > 2:
		burst = 2
	}
	b.Burst = clampInt(burst, s.BurstFloor, maxInt(in.MaxBurst, s.BurstFloor))

	// ---- DB connection pool (host-derived; applied once at boot, never live) ----
	// Scale with CPU — the dominant driver for a batched-write monitoring
	// workload — with a secondary RAM cap that only bites on a tiny host, clamped
	// to the operator's db.max_conns ceiling. The pool's idle floor (min_conns +
	// idle timeout) already bounds steady-state memory, so this governs the peak.
	if s.DBMaxConnsCeil > 0 && s.DBConnsPerCPU > 0 {
		connsByCPU := h.NumCPU * s.DBConnsPerCPU
		connsByRAM := math.MaxInt32
		if s.DBPerConnBytes > 0 && s.DBConnRAMShare > 0 {
			connsByRAM = int(float64(b.RAMBudgetBytes) * s.DBConnRAMShare / float64(s.DBPerConnBytes))
		}
		dbMax := clampInt(minInt(connsByCPU, connsByRAM), s.DBConnFloor, maxInt(s.DBMaxConnsCeil, s.DBConnFloor))
		b.DBMaxConns = dbMax
		b.DBMinConns = clampInt(dbMax/6, 2, dbMax)
	}

	// ---- Disk / app_data_budget (only when the storage guard is enabled) ----
	if in.AppDataBudgetCeilBytes > 0 {
		diskByTotal := scale(h.TotalDiskBytes, s.DiskShareTotal)
		diskByAvail := scale(h.FreeDiskBytes+in.AppDataUsageBytes, s.DiskShareAvail)
		diskUsable := minInt64(diskByTotal, diskByAvail) - s.DiskMarginBytes
		// Never floor the disk budget above what is physically free: cap the floor
		// at the available headroom so we cannot ask the guard to retain more than
		// the disk can hold (the guard + write-pause then enforce it).
		floor := minInt64(s.DiskFloorBytes, maxInt64(h.FreeDiskBytes+in.AppDataUsageBytes, 0))
		b.AppDataBudgetBytes = clampInt64(diskUsable, floor, in.AppDataBudgetCeilBytes)
	}

	// ---- RAM load-shed valve: critically low available RAM → back off to floors ----
	if h.TotalRAMBytes > 0 && h.AvailableRAMBytes < s.CriticalMarginBytes {
		b.Shedding = true
		b.Workers = s.WorkerFloor
		b.Burst = s.BurstFloor
	}

	// ---- Minimum-viable-host gate: even the floor would over-commit the host ----
	if (h.TotalRAMBytes > 0 && h.AvailableRAMBytes < s.MinViableRAMBytes) ||
		(in.AppDataBudgetCeilBytes > 0 && h.TotalDiskBytes > 0 && h.FreeDiskBytes < s.MinViableDiskBytes) {
		b.MinViableBreached = true
		b.Workers = s.WorkerFloor
		b.Burst = s.BurstFloor
		b.GomemlimitBytes = s.GomemlimitFloorBytes
		b.RAMBudgetBytes = s.GomemlimitFloorBytes
	}

	return b
}

func scale(v int64, frac float64) int64 {
	if v <= 0 || frac <= 0 {
		return 0
	}
	return int64(float64(v) * frac)
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func clampInt64(v, lo, hi int64) int64 {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
