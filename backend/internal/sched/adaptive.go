package sched

import (
	"log"
	"math"
	"net"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

const (
	adaptiveChangeFraction = 0.10
	adaptiveMinUpdateGap   = 2 * time.Minute
)

var adaptiveTierBoundaries = [...]int{500, 1000, 2500, 5000, 10000, 20000, 50000}

func (s *Scheduler) currentIntervals() config.EffectiveIntervals {
	if current := s.effective.Load(); current != nil {
		return *current
	}
	return config.StaticEffectiveIntervals(s.pingConfig())
}

func (s *Scheduler) initializeIntervals(targetCount int, now time.Time) {
	static := config.StaticEffectiveIntervals(s.pingConfig())
	if !s.pingConfig().Adaptive.Enabled {
		s.storeIntervals(static)
		recommended := config.ComputeAdaptiveIntervals(targetCount, s.pingConfig())
		log.Printf(
			"sched: adaptive advisory disabled N=%d configured up=%ds flick=%ds down=%d-%ds recommended up=%ds flick=%ds down=%d-%ds",
			targetCount,
			static.UpSec, static.FlickSec, static.DownMinSec, static.DownMaxSec,
			recommended.UpSec, recommended.FlickSec, recommended.DownMinSec, recommended.DownMaxSec,
		)
		s.updateAdaptiveMetrics()
		return
	}

	effective := config.ComputeAdaptiveIntervals(targetCount, s.pingConfig())
	s.storeIntervals(effective)
	s.lastAdaptiveN.Store(int64(targetCount))
	s.lastAdaptiveAt.Store(now.UnixNano())
	s.logAdaptiveIntervals(targetCount, effective)
	s.updateAdaptiveMetrics()
}

func (s *Scheduler) maybeRecomputeAdaptive(targetCount int, now time.Time) bool {
	if !s.pingConfig().Adaptive.Enabled ||
		!shouldRecomputeAdaptive(
			int(s.lastAdaptiveN.Load()),
			targetCount,
			loadUnixNanoTime(s.lastAdaptiveAt.Load()),
			now,
		) {
		return false
	}

	previous := s.currentIntervals()
	next := config.ComputeAdaptiveIntervals(targetCount, s.pingConfig())
	s.lastAdaptiveN.Store(int64(targetCount))
	s.lastAdaptiveAt.Store(now.UnixNano())
	if next == previous {
		s.logAdaptiveCeilingWarning(targetCount, next)
		s.updateAdaptiveMetrics()
		return false
	}

	s.storeIntervals(next)
	s.logAdaptiveIntervals(targetCount, next)
	s.updateAdaptiveMetrics()
	return true
}

func shouldRecomputeAdaptive(lastN, currentN int, lastUpdate, now time.Time) bool {
	if currentN < 0 {
		currentN = 0
	}
	if lastN < 0 {
		lastN = 0
	}
	if !lastUpdate.IsZero() && now.Sub(lastUpdate) < adaptiveMinUpdateGap {
		return false
	}
	if lastN == 0 {
		return currentN != 0
	}

	changeRatio := math.Abs(float64(currentN-lastN)) / float64(lastN)
	return changeRatio >= adaptiveChangeFraction || adaptiveTier(lastN) != adaptiveTier(currentN)
}

func adaptiveTier(n int) int {
	for i, boundary := range adaptiveTierBoundaries {
		if n < boundary {
			return i
		}
	}
	return len(adaptiveTierBoundaries)
}

func (s *Scheduler) storeIntervals(intervals config.EffectiveIntervals) {
	next := intervals
	s.effective.Store(&next)
}

func (s *Scheduler) logAdaptiveIntervals(targetCount int, intervals config.EffectiveIntervals) {
	log.Printf(
		"sched: adaptive intervals N=%d up=%ds flick=%ds down=%d-%ds",
		targetCount, intervals.UpSec, intervals.FlickSec, intervals.DownMinSec, intervals.DownMaxSec,
	)

	s.logAdaptiveCeilingWarning(targetCount, intervals)
}

func (s *Scheduler) logAdaptiveCeilingWarning(targetCount int, intervals config.EffectiveIntervals) {
	ceilings := config.ComputeAdaptiveCeilings(targetCount, s.pingConfig(), intervals)
	if ceilings.Up || ceilings.Flickering || ceilings.Down {
		log.Printf(
			"sched: WARNING: fleet N=%d exceeds single-instance capacity at workers=%d (up_ceiling=%t flickering_ceiling=%t down_ceiling=%t); raise workers, lower timeout_ms, or shard",
			targetCount, s.pingConfig().Workers, ceilings.Up, ceilings.Flickering, ceilings.Down,
		)
	}
}

func (s *Scheduler) updateAdaptiveMetrics() {
	intervals := s.currentIntervals()
	metrics.EffectiveIntervalUpSeconds.Set(float64(intervals.UpSec))
	metrics.EffectiveIntervalFlickeringSeconds.Set(float64(intervals.FlickSec))
	metrics.EffectiveIntervalDownMinSeconds.Set(float64(intervals.DownMinSec))
	metrics.EffectiveIntervalDownMaxSeconds.Set(float64(intervals.DownMaxSec))

	upCount, flickeringCount, downCount := s.targetStatusCounts()
	busy := config.EstimateAdaptiveBusyWorkers(
		upCount, flickeringCount, downCount, s.pingConfig(), intervals,
	)
	metrics.EstimatedBusyWorkers.Set(busy)
	if s.pingConfig().Workers > 0 {
		metrics.AdaptiveHeadroomRatio.Set(busy / float64(s.pingConfig().Workers))
	} else {
		metrics.AdaptiveHeadroomRatio.Set(0)
	}

	ceilings := config.AdaptiveCeilings{}
	if s.pingConfig().Adaptive.Enabled {
		ceilings = config.ComputeAdaptiveCeilings(upCount+flickeringCount+downCount, s.pingConfig(), intervals)
	}
	setBoolGauge(metrics.AdaptiveAtCeiling.WithLabelValues("up"), ceilings.Up)
	setBoolGauge(metrics.AdaptiveAtCeiling.WithLabelValues("flickering"), ceilings.Flickering)
	setBoolGauge(metrics.AdaptiveAtCeiling.WithLabelValues("down"), ceilings.Down)
}

func (s *Scheduler) targetStatusCounts() (up, flickering, down int) {
	s.statesMu.RLock()
	defer s.statesMu.RUnlock()
	for _, state := range s.states {
		switch state.Status {
		case domain.StatusDown:
			down++
		case domain.StatusFlickering:
			flickering++
		default:
			up++
		}
	}
	return up, flickering, down
}

// NonLoopbackDeviceCounts reports how many non-loopback monitored devices
// are currently DOWN, and how many exist in total — used by the host-network
// monitor (internal/hostnet) to infer a genuine "all devices down" outage as
// opposed to the host itself having lost network connectivity.
func (s *Scheduler) NonLoopbackDeviceCounts() (down, total int) {
	s.statesMu.RLock()
	defer s.statesMu.RUnlock()
	for _, state := range s.states {
		if ip := net.ParseIP(state.IP); ip != nil && ip.IsLoopback() {
			continue
		}
		total++
		if state.Status == domain.StatusDown {
			down++
		}
	}
	return down, total
}

type gaugeSetter interface {
	Set(float64)
}

func setBoolGauge(gauge gaugeSetter, value bool) {
	if value {
		gauge.Set(1)
		return
	}
	gauge.Set(0)
}

type AdaptiveStatus struct {
	Enabled              bool                      `json:"enabled"`
	Mode                 string                    `json:"mode"`
	TargetCount          int                       `json:"target_count"`
	StatusCounts         AdaptiveStatusCounts      `json:"status_counts"`
	Workers              int                       `json:"workers"`
	WorkerBudget         float64                   `json:"worker_budget"`
	EstimatedBusyWorkers float64                   `json:"estimated_busy_workers"`
	WorkerLoadRatio      float64                   `json:"worker_load_ratio"`
	Effective            config.EffectiveIntervals `json:"effective_intervals"`
	Configured           config.EffectiveIntervals `json:"configured_intervals"`
	Recommended          config.EffectiveIntervals `json:"recommended_intervals"`
	Adapted              bool                      `json:"adapted"`
	Ceilings             config.AdaptiveCeilings   `json:"ceilings"`
	Limits               AdaptiveLimits            `json:"limits"`
	Probe                AdaptiveProbeConfig       `json:"probe"`
	LastRecomputedAt     *time.Time                `json:"last_recomputed_at"`
}

type AdaptiveStatusCounts struct {
	Up         int `json:"up"`
	Flickering int `json:"flickering"`
	Down       int `json:"down"`
}

type AdaptiveLimits struct {
	TargetBusyFraction    float64 `json:"target_busy_fraction"`
	MaxSpawnRate          float64 `json:"max_spawn_rate"`
	UpMinSeconds          int     `json:"up_min_seconds"`
	UpMaxSeconds          int     `json:"up_max_seconds"`
	FlickMinSeconds       int     `json:"flick_min_seconds"`
	DownMinFloorSeconds   int     `json:"down_min_floor_seconds"`
	DownMaxFloorSeconds   int     `json:"down_max_floor_seconds"`
	DownMaxCeilingSeconds int     `json:"down_max_ceiling_seconds"`
}

type AdaptiveProbeConfig struct {
	TimeoutMs int `json:"timeout_ms"`
	Burst     int `json:"burst"`
	BurstDown int `json:"burst_down"`
}

func (s *Scheduler) AdaptiveStatus() AdaptiveStatus {
	upCount, flickeringCount, downCount := s.targetStatusCounts()
	targetCount := upCount + flickeringCount + downCount
	effective := s.currentIntervals()
	configured := config.StaticEffectiveIntervals(s.pingConfig())
	recommended := config.ComputeAdaptiveIntervals(targetCount, s.pingConfig())
	busy := config.EstimateAdaptiveBusyWorkers(
		upCount, flickeringCount, downCount, s.pingConfig(), effective,
	)
	workers := s.pingConfig().Workers
	loadRatio := 0.0
	if workers > 0 {
		loadRatio = busy / float64(workers)
	}

	var lastRecomputedAt *time.Time
	if value := s.lastAdaptiveAt.Load(); value != 0 {
		timestamp := loadUnixNanoTime(value)
		lastRecomputedAt = &timestamp
	}

	mode := "fixed"
	if s.pingConfig().Adaptive.Enabled {
		mode = "adaptive"
	}

	a := s.pingConfig().Adaptive
	return AdaptiveStatus{
		Enabled:              a.Enabled,
		Mode:                 mode,
		TargetCount:          targetCount,
		StatusCounts:         AdaptiveStatusCounts{Up: upCount, Flickering: flickeringCount, Down: downCount},
		Workers:              workers,
		WorkerBudget:         a.TargetBusyFraction * float64(workers),
		EstimatedBusyWorkers: busy,
		WorkerLoadRatio:      loadRatio,
		Effective:            effective,
		Configured:           configured,
		Recommended:          recommended,
		Adapted:              effective != configured,
		Ceilings:             config.ComputeAdaptiveCeilings(targetCount, s.pingConfig(), effective),
		Limits: AdaptiveLimits{
			TargetBusyFraction:    a.TargetBusyFraction,
			MaxSpawnRate:          a.MaxSpawnRate,
			UpMinSeconds:          a.UpMinSeconds,
			UpMaxSeconds:          a.UpMaxSeconds,
			FlickMinSeconds:       a.FlickMinSeconds,
			DownMinFloorSeconds:   a.DownMinFloorSeconds,
			DownMaxFloorSeconds:   a.DownMaxFloorSeconds,
			DownMaxCeilingSeconds: a.DownMaxCeilingSeconds,
		},
		Probe: AdaptiveProbeConfig{
			TimeoutMs: s.pingConfig().TimeoutMs,
			Burst:     s.pingConfig().Burst,
			BurstDown: s.pingConfig().BurstDown,
		},
		LastRecomputedAt: lastRecomputedAt,
	}
}
