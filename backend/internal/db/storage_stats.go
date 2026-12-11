package db

import (
	"context"
	"time"
)

type StorageStats struct {
	DatabaseBytes         int64
	PingHistoryBytes      int64
	LargestPartitionBytes int64
	OldestSampleAt        *time.Time
}

func (s *Store) GetStorageStats(ctx context.Context) (StorageStats, error) {
	pool, err := s.getPool()
	if err != nil {
		return StorageStats{}, err
	}
	var stats StorageStats
	err = pool.QueryRow(ctx, `
		WITH partitions AS (
			SELECT child.oid
			FROM pg_inherits
			JOIN pg_class parent ON parent.oid = pg_inherits.inhparent
			JOIN pg_class child ON child.oid = pg_inherits.inhrelid
			WHERE parent.oid = 'ping_history'::regclass
		)
		SELECT
			pg_database_size(current_database()),
			COALESCE((SELECT SUM(pg_total_relation_size(oid)) FROM partitions), 0),
			COALESCE((SELECT MAX(pg_total_relation_size(oid)) FROM partitions), 0),
			(SELECT MIN(checked_at) FROM ping_history)
	`).Scan(
		&stats.DatabaseBytes,
		&stats.PingHistoryBytes,
		&stats.LargestPartitionBytes,
		&stats.OldestSampleAt,
	)
	return stats, err
}
