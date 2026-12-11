package storagewatch

import (
	"context"
	"log"
	"sync"
	"time"

	"pinger/backend/internal/db"
	"pinger/backend/internal/metrics"
)

const checkInterval = 5 * time.Minute

type statsStore interface {
	GetStorageStats(context.Context) (db.StorageStats, error)
}

func Start(ctx context.Context, workers *sync.WaitGroup, store statsStore, retentionDays int) {
	workers.Add(1)
	go func() {
		defer workers.Done()
		run(ctx, store, retentionDays, checkInterval)
	}()
}

func run(ctx context.Context, store statsStore, retentionDays int, interval time.Duration) {
	collect := func() {
		stats, err := store.GetStorageStats(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("storage metrics: collection failed: %v", err)
			}
			return
		}

		metrics.DatabaseSizeBytes.Set(float64(stats.DatabaseBytes))
		metrics.PingHistorySizeBytes.Set(float64(stats.PingHistoryBytes))
		metrics.PingHistoryLargestPartitionBytes.Set(float64(stats.LargestPartitionBytes))
		metrics.PingHistoryRetentionDays.Set(float64(retentionDays))
		if stats.OldestSampleAt == nil {
			metrics.PingHistoryOldestSampleUnix.Set(0)
		} else {
			metrics.PingHistoryOldestSampleUnix.Set(float64(stats.OldestSampleAt.Unix()))
		}
	}

	collect()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			collect()
		}
	}
}
