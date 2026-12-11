package rollup

import (
	"context"
	"fmt"
	"log"
	"time"

	"pinger/backend/internal/db"
	"pinger/backend/internal/metrics"
	"pinger/backend/internal/reports"
)

// compactionGateSafetyFactor is the fraction of volume_capacity_gb the
// arithmetic gate will let Used+Required occupy — headroom against the
// heuristic nature of the WAL-growth allowance below.
const compactionGateSafetyFactor = 0.85

// compactionVacuumLockTimeout bounds how long VACUUM FULL waits to acquire
// its lock before failing fast (a contended lock retries next night rather
// than queueing behind stragglers).
const compactionVacuumLockTimeout = 5 * time.Second

// runPartitionCompaction is the nightly partition-compaction step
// (mem-reduction-plan.md Step 1), called after both thinning passes. Age
// alone does not prove thinAllHistory actually finished for this data — a
// partially-thinned partition compacted and marked would re-bloat when later
// deletes land — so this only runs when thinningOK reports this same run's
// thinning passes both succeeded (thinning re-sweeps the whole table nightly,
// so a clean run tonight does cover any older, already-past-cutoff
// partition). Never aborts the caller; all failures are logged.
func (j *RollupJob) runPartitionCompaction(ctx context.Context, thinningOK bool) {
	if !j.cfg.Rollup.Enable || !thinningOK || ctx.Err() != nil {
		return
	}

	limit := j.cfg.Rollup.CompactionsPerNight
	if limit <= 0 {
		return
	}

	candidates, err := j.store.EligibleCompactionPartitions(ctx, j.cfg.Rollup.PingHistoryThinAfterHours, j.now())
	if err != nil {
		log.Printf("rollup: compaction: failed to list eligible partitions: %v", err)
		j.refreshBlockedGauge(ctx)
		return
	}
	if len(candidates) == 0 {
		j.refreshBlockedGauge(ctx)
		return
	}

	compacted := 0
	for _, cand := range candidates {
		if compacted >= limit {
			break
		}
		if ctx.Err() != nil {
			return
		}
		// Compaction/report mutual exclusion: report temp files can appear
		// after the gate has already run and are invisible to its
		// arithmetic. Defer the whole night's remaining compactions rather
		// than busy-polling — a report job can run for the better part of
		// reportJobTimeout, and there is always tomorrow night.
		if reports.ActiveJobCount() > 0 {
			log.Printf("rollup: compaction: deferring remaining candidates — a report job is currently running")
			break
		}

		if j.compactOnePartition(ctx, cand) {
			compacted++
		}
	}
	j.refreshBlockedGauge(ctx)
}

// compactOnePartition re-evaluates the disk-space gate fresh (sequential
// compactions in the same run change Used as they go — never trust a gate
// check from an earlier candidate), takes the advisory lock, VACUUMs, and
// records the outcome. Returns true only on a fully successful compaction.
func (j *RollupJob) compactOnePartition(ctx context.Context, cand db.CompactionCandidate) bool {
	ok, reason := j.checkCompactionGate(ctx, cand.TotalBytes)
	if !ok {
		log.Printf("rollup: compaction: %s: disk-space gate refused: %s", cand.Name, reason)
		return false
	}

	hasPriv, err := j.store.HasMaintainPrivilege(ctx, cand.Name)
	if err != nil {
		log.Printf("rollup: compaction: %s: privilege check failed: %v", cand.Name, err)
		return false
	}
	if !hasPriv {
		log.Printf("rollup: compaction: %s: current role lacks owner/maintenance privilege — VACUUM would silently no-op; skipping", cand.Name)
		return false
	}

	lock, acquired, err := j.store.TryLockPartition(ctx, cand.Name)
	if err != nil {
		log.Printf("rollup: compaction: %s: failed to acquire advisory lock: %v", cand.Name, err)
		return false
	}
	if !acquired {
		log.Printf("rollup: compaction: %s: already locked by another instance/run — skipping", cand.Name)
		return false
	}
	defer lock.Release(context.Background())

	before := cand.TotalBytes
	start := time.Now()
	if vacuumErr := lock.VacuumFullAnalyzePartition(ctx, cand.Name, compactionVacuumLockTimeout); vacuumErr != nil {
		j.recordCompactionFailure(cand.Name, "vacuum failed: "+vacuumErr.Error())
		log.Printf("rollup: compaction: %s: VACUUM FULL failed after %s: %v", cand.Name, time.Since(start).Round(time.Second), vacuumErr)
		return false
	}
	duration := time.Since(start)

	if markErr := j.store.MarkCompactionComplete(ctx, cand.Name); markErr != nil {
		// The VACUUM itself succeeded — distinguished from a vacuum failure
		// so an operator can insert the marker manually instead of paying
		// another full rewrite for a bookkeeping failure.
		j.recordCompactionFailure(cand.Name, "vacuum succeeded but marker write failed: "+markErr.Error())
		log.Printf("rollup: compaction: %s: VACUUM FULL succeeded in %s but marker write failed: %v", cand.Name, duration.Round(time.Second), markErr)
		return false
	}

	if err := j.store.RecordCompactionOutcome(ctx, cand.Name, true, ""); err != nil {
		log.Printf("rollup: compaction: %s: succeeded but failed to reset the failure-streak record (non-fatal): %v", cand.Name, err)
	}
	metrics.PartitionCompactionsTotal.Inc()

	after, sizeErr := j.store.PartitionTotalBytes(ctx, cand.Name)
	if sizeErr != nil {
		log.Printf("rollup: compaction: %s: compacted in %s (before=%d bytes, after=<measure failed: %v>)", cand.Name, duration.Round(time.Second), before, sizeErr)
	} else {
		log.Printf("rollup: compaction: %s: compacted in %s (before=%d bytes, after=%d bytes, reclaimed=%d bytes)", cand.Name, duration.Round(time.Second), before, after, before-after)
	}
	return true
}

func (j *RollupJob) recordCompactionFailure(partitionName, reason string) {
	metrics.PartitionCompactionFailuresTotal.Inc()
	if err := j.store.RecordCompactionOutcome(context.Background(), partitionName, false, reason); err != nil {
		log.Printf("rollup: compaction: %s: failed to record failure (consecutive-failure streak may under-count): %v", partitionName, err)
	}
}

func (j *RollupJob) refreshBlockedGauge(ctx context.Context) {
	blocked, err := j.store.BlockedCompactionCount(ctx)
	if err != nil {
		log.Printf("rollup: compaction: failed to refresh blocked-partition gauge: %v", err)
		return
	}
	metrics.PartitionCompactionsBlocked.Set(float64(blocked))
}

// logCompactionGateConfig logs once at startup whether the compaction
// disk-space gate is configured — "if neither volume_capacity_gb nor a
// working host measurement is configured, compaction does not run" should be
// visible immediately, not discovered only when the first eligible partition
// silently never compacts.
func (j *RollupJob) logCompactionGateConfig() {
	dbCfg := j.cfg.DB
	if dbCfg.VolumeCapacityGB <= 0 {
		log.Printf("rollup: compaction: db.volume_capacity_gb is not configured — partition compaction will not run")
		return
	}
	switch {
	case dbCfg.VolumeStatURL != "":
		log.Printf("rollup: compaction: gate configured (volume_capacity_gb=%dGB, live check via db.volume_stat_url=%s)", dbCfg.VolumeCapacityGB, dbCfg.VolumeStatURL)
	case dbCfg.HostFreeSpacePath != "":
		log.Printf("rollup: compaction: gate configured (volume_capacity_gb=%dGB, live check via db.host_free_space_path=%s)", dbCfg.VolumeCapacityGB, dbCfg.HostFreeSpacePath)
	default:
		log.Printf("rollup: compaction: db.volume_capacity_gb is set but neither db.volume_stat_url nor db.host_free_space_path is configured — partition compaction will not run")
	}
}

// compactionGateArithmetic computes Required = candidateBytes + 2*maxWAL +
// tempFileMargin and checks Used+Required against the safety-factored
// capacity. Pure and DB-independent so it is unit-testable without a live
// connection. 2x max_wal_size: max_wal_size is a soft checkpoint target
// VACUUM FULL can overshoot; that margin plus the 0.85 safety factor absorbs
// the overshoot and temp files — a heuristic, not a proof, per the plan.
func compactionGateArithmetic(used, candidateBytes, maxWAL, tempFileMargin, capacityBytes int64) (required int64, ok bool, reason string) {
	required = candidateBytes + 2*maxWAL + tempFileMargin
	if float64(used+required) > compactionGateSafetyFactor*float64(capacityBytes) {
		return required, false, fmt.Sprintf("arithmetic gate: used=%d + required=%d exceeds %.0f%% of capacity (%d bytes)",
			used, required, compactionGateSafetyFactor*100, capacityBytes)
	}
	return required, true, ""
}

// checkCompactionGate is the enforceable disk-space gate: an inner
// arithmetic bound (is the rewrite sane for this volume's configured size)
// AND an outer live bound (does reality have room right now), both required.
// Deployment rule: if neither a live measurement path is configured nor
// volume_capacity_gb is set, compaction never runs — an unbounded automated
// rewrite with no gate is not an acceptable default.
func (j *RollupJob) checkCompactionGate(ctx context.Context, candidateBytes int64) (ok bool, reason string) {
	dbCfg := j.cfg.DB
	if dbCfg.VolumeCapacityGB <= 0 {
		return false, "db.volume_capacity_gb is not configured"
	}
	if dbCfg.VolumeStatURL == "" && dbCfg.HostFreeSpacePath == "" {
		return false, "neither db.volume_stat_url (k8s) nor db.host_free_space_path (compose/Windows) is configured"
	}

	used, err := j.store.MeasuredDatabaseAndWALBytes(ctx)
	if err != nil {
		return false, fmt.Sprintf("measuring used database+WAL bytes: %v", err)
	}
	maxWAL, err := j.store.MaxWalSizeBytes(ctx)
	if err != nil {
		return false, fmt.Sprintf("measuring max_wal_size: %v", err)
	}

	var tempFileMargin int64
	if dbCfg.TempFileLimitMB > 0 {
		workerCount := j.cfg.Report.WorkerCount
		if workerCount <= 0 {
			workerCount = 1
		}
		tempFileMargin = int64(dbCfg.TempFileLimitMB) * int64(workerCount) * 1024 * 1024
	}

	capacityBytes := int64(dbCfg.VolumeCapacityGB) * 1024 * 1024 * 1024
	required, arithOK, arithReason := compactionGateArithmetic(used, candidateBytes, maxWAL, tempFileMargin, capacityBytes)
	if !arithOK {
		return false, arithReason
	}

	var liveFreeBytes int64
	if dbCfg.VolumeStatURL != "" {
		liveFreeBytes, err = fetchVolstatFreeBytes(ctx, dbCfg.VolumeStatURL)
	} else {
		liveFreeBytes, err = hostFreeSpaceBytes(dbCfg.HostFreeSpacePath)
	}
	if err != nil {
		return false, fmt.Sprintf("live free-space measurement failed or stale: %v", err)
	}
	if liveFreeBytes < required {
		return false, fmt.Sprintf("live free space (%d bytes) is below required headroom (%d bytes)", liveFreeBytes, required)
	}

	return true, ""
}
