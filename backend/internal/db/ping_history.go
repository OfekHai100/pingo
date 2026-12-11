package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// PingSample is one probe-cycle observation written to ping_history.
// Evidence fields are nullable in the DB; zero/empty values are written as NULL.
type PingSample struct {
	TargetID      int64
	Status        string
	LatencyMs     int
	PacketLossPct float32
	JitterMs      int
	CheckedAt     time.Time

	// Evidence fields — populated by the scheduler; NULL for rows written before
	// this column set was added (migration 017).
	Quality          string  // GOOD, DEGRADED, BAD, or "" → NULL
	ReasonCode       string  // bounded reason code or "" → NULL
	ThresholdVersion int32   // FNV fingerprint of active thresholds; 0 → NULL
	EffLossPct       float32 // effective degraded-loss threshold at collection time; 0 → NULL
	EffBadLossPct    float32
	EffJitterMs      float32
	EffBadJitterMs   float32
	EffSuccessPct    float32
}

// thresholdTuple is the 5 eff_* threshold values normalized into
// threshold_versions by migration 054. Comparable with ==.
type thresholdTuple struct {
	effLossPct     float32
	effBadLossPct  float32
	effJitterMs    float32
	effBadJitterMs float32
	effSuccessPct  float32
}

// validateBatchThresholdTuples groups a flush batch's samples by
// ThresholdVersion (skipping the NULL/zero version), rejecting the batch if
// two samples claim the same version with different tuples. The map is built
// with an equality check on every insert — a naive last-writer-wins build
// would silently keep only the last sample's tuple and validate nothing.
// Pure and DB-independent so it is unit-testable without a live connection.
func validateBatchThresholdTuples(rows []PingSample) (versions map[int32]thresholdTuple, firstSeenAt map[int32]time.Time, err error) {
	versions = make(map[int32]thresholdTuple)
	firstSeenAt = make(map[int32]time.Time)
	for _, r := range rows {
		if r.ThresholdVersion == 0 {
			continue // NULL threshold_version — nothing to normalize for this row
		}
		tup := thresholdTuple{r.EffLossPct, r.EffBadLossPct, r.EffJitterMs, r.EffBadJitterMs, r.EffSuccessPct}
		checkedAt := r.CheckedAt
		if checkedAt.IsZero() {
			checkedAt = time.Now().UTC()
		}
		if existing, ok := versions[r.ThresholdVersion]; ok {
			if existing != tup {
				return nil, nil, fmt.Errorf("db: ping history batch has conflicting threshold tuples for version %d: %+v vs %+v", r.ThresholdVersion, existing, tup)
			}
			if checkedAt.Before(firstSeenAt[r.ThresholdVersion]) {
				firstSeenAt[r.ThresholdVersion] = checkedAt
			}
		} else {
			versions[r.ThresholdVersion] = tup
			firstSeenAt[r.ThresholdVersion] = checkedAt
		}
	}
	return versions, firstSeenAt, nil
}

// WritePingHistoryBatch writes a batch of samples to ping_history. Every
// distinct non-zero ThresholdVersion in the batch is upserted into
// threshold_versions and verified against the batch's own tuple before the
// history COPY runs, all inside one transaction, in this order:
//
//  1. Intra-batch validation: reject the flush if two samples in the same
//     batch claim the same version with different tuples (built with an
//     equality check on every insert — a naive map build would silently
//     keep the last writer and validate only the survivor).
//  2. Upsert the deduplicated versions with ON CONFLICT DO UPDATE, keeping
//     the earliest first_seen_at across out-of-order arrivals (LEAST).
//  3. SELECT the stored tuple per version and compare with the batch's
//     tuple — a mismatch here is a genuine hash collision across
//     historical data, not just this batch, and fails the flush loudly
//     rather than silently keeping either side.
//  4. Run the ping_history COPY, then commit.
//
// No in-process version cache: the verification SELECT is one trivial
// indexed query per distinct version per flush (the whole fleet normally
// shares one active version), cheap enough that a cache would be premature.
func (s *Store) WritePingHistoryBatch(ctx context.Context, rows []PingSample) error {
	if len(rows) == 0 {
		return nil
	}

	versions, firstSeenAt, err := validateBatchThresholdTuples(rows)
	if err != nil {
		return err
	}

	pool, err := s.getPool()
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("db: begin ping history batch tx: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	for version, tup := range versions {
		if _, err := tx.Exec(ctx, `
			INSERT INTO threshold_versions
				(version, eff_loss_pct, eff_bad_loss_pct, eff_jitter_ms, eff_bad_jitter_ms, eff_success_pct, first_seen_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (version) DO UPDATE
				SET first_seen_at = LEAST(threshold_versions.first_seen_at, EXCLUDED.first_seen_at)`,
			version, tup.effLossPct, tup.effBadLossPct, tup.effJitterMs, tup.effBadJitterMs, tup.effSuccessPct, firstSeenAt[version],
		); err != nil {
			return fmt.Errorf("db: upsert threshold_versions version %d: %w", version, err)
		}

		var stored thresholdTuple
		if err := tx.QueryRow(ctx, `
			SELECT eff_loss_pct, eff_bad_loss_pct, eff_jitter_ms, eff_bad_jitter_ms, eff_success_pct
			FROM threshold_versions WHERE version = $1`, version,
		).Scan(&stored.effLossPct, &stored.effBadLossPct, &stored.effJitterMs, &stored.effBadJitterMs, &stored.effSuccessPct); err != nil {
			return fmt.Errorf("db: verify threshold_versions version %d: %w", version, err)
		}
		if stored != tup {
			return fmt.Errorf("db: threshold_version hash collision: version %d stored=%+v incoming=%+v", version, stored, tup)
		}
	}

	if _, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"ping_history"},
		[]string{
			"target_id", "status", "latency_ms", "packet_loss_pct", "jitter_ms", "checked_at",
			"quality", "reason_code", "threshold_version",
		},
		// mem-reduction-plan.md Step 9: CopyFromSlice boxes each row's 9
		// values lazily as pgx pulls them for the wire, instead of
		// pre-building the entire [][]any up front (pingSamplesToCopyRows,
		// removed — a double allocation for no benefit once Step 4 dropped
		// this from 14 to 9 values/row).
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
			return pingSampleToCopyRow(rows[i]), nil
		}),
	); err != nil {
		return fmt.Errorf("db: copy ping_history batch: %w", err)
	}

	return tx.Commit(ctx)
}

// ThinDownHistoryOlderThan removes redundant sustained-DOWN samples older than
// cutoff, keeping the earliest DOWN sample in each (target_id, hour) bucket. UP
// and FLICKERING samples — and anything newer than cutoff — are never touched.
//
// This is safe because nothing reads sub-hour DOWN detail beyond the cutoff:
// the hourly rollup already records per-hour DOWN time, the device incident view
// only looks back 24h, Grafana serves ranges beyond a few hours from the hourly
// rollup, and incident boundaries (the DOWN→… edges) live in the logs table, not
// here. A permanently-down target writes one raw row per down-interval (~1/min);
// collapsing those to ~1/hour past the cutoff caps that growth ~60x.
//
// The EXISTS predicate keeps a row only when an earlier DOWN sample shares its
// (target, hour) bucket, so the operation is idempotent: once each bucket holds a
// single DOWN row, re-running deletes nothing. Returns the number of rows deleted.
func (s *Store) ThinDownHistoryOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM ping_history ph
		WHERE ph.status = 'DOWN'
		  AND ph.checked_at < $1
		  AND EXISTS (
		      SELECT 1 FROM ping_history keep
		      WHERE keep.target_id = ph.target_id
		        AND keep.status = 'DOWN'
		        AND keep.checked_at < ph.checked_at
		        AND date_trunc('hour', keep.checked_at) = date_trunc('hour', ph.checked_at)
		  )
	`, cutoff.UTC())
	if err != nil {
		return 0, fmt.Errorf("db: thin sustained-DOWN ping_history: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ThinAllHistoryOlderThan collapses all ping_history samples older than cutoff
// to at most one row per (target_id, bucketMinutes-minute window), regardless
// of status. The earliest sample in each bucket is kept; all others are removed.
//
// This is the second nightly thinning pass. UP targets probed every 30s produce
// 10 rows per 5-minute window; this reduces that to 1 (~10× reduction). DOWN
// rows already thinned to 1/hour by ThinDownHistoryOlderThan are unaffected
// (no two rows share a 5-minute bucket when spaced an hour apart).
// Returns the number of rows deleted.
func (s *Store) ThinAllHistoryOlderThan(ctx context.Context, cutoff time.Time, bucketMinutes int) (int64, error) {
	if bucketMinutes <= 0 {
		bucketMinutes = 5
	}
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM ping_history ph
		WHERE ph.checked_at < $1
		  AND EXISTS (
		      SELECT 1 FROM ping_history keep
		      WHERE keep.target_id = ph.target_id
		        AND keep.checked_at < ph.checked_at
		        AND (extract(epoch from keep.checked_at)::bigint / ($2 * 60)) =
		            (extract(epoch from ph.checked_at)::bigint / ($2 * 60))
		  )
	`, cutoff.UTC(), bucketMinutes)
	if err != nil {
		return 0, fmt.Errorf("db: thin all ping_history to %d-minute buckets: %w", bucketMinutes, err)
	}
	return tag.RowsAffected(), nil
}

// pingSampleToCopyRow boxes one PingSample's 9 COPY values on demand — called
// lazily per row by pgx.CopyFromSlice as it pulls rows for the wire (see
// WritePingHistoryBatch), rather than pre-boxing the whole batch up front.
func pingSampleToCopyRow(s PingSample) []any {
	checkedAt := s.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}
	return []any{
		s.TargetID,
		s.Status,
		s.LatencyMs,
		s.PacketLossPct,
		s.JitterMs,
		checkedAt,
		strOrNil(s.Quality),
		strOrNil(s.ReasonCode),
		int32OrNil(s.ThresholdVersion),
	}
}

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func int32OrNil(v int32) any {
	if v == 0 {
		return nil
	}
	return v
}
