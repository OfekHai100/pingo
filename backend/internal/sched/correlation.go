package sched

import (
	"sync"
	"time"

	"pinger/backend/internal/ws"
)

const (
	// correlationWindow bounds how far apart two devices' traceroute
	// resolutions can be and still be considered part of the same outage.
	correlationWindow = 90 * time.Second
	// correlationMinGroup is the minimum number of distinct targets sharing a
	// hop before a correlated_outage notification is broadcast.
	correlationMinGroup = 2
)

type correlationEntry struct {
	targetID int64
	target   ws.CorrelatedTarget
	at       time.Time
}

// correlationTracker groups targets that freshly transitioned from UP to
// DOWN/FLICKERING and share the same last-reachable-before-failure hop,
// within a sliding time window.
type correlationTracker struct {
	window time.Duration
	mu     sync.Mutex
	byHop  map[string][]correlationEntry
}

func newCorrelationTracker(window time.Duration) *correlationTracker {
	return &correlationTracker{window: window, byHop: make(map[string][]correlationEntry)}
}

// record adds an entry for the given hop and returns the current set of
// still-fresh targets sharing that hop (including the new one). A target
// re-resolving within the window replaces its previous entry rather than
// duplicating it.
func (c *correlationTracker) record(hop string, targetID int64, target ws.CorrelatedTarget, now time.Time) []ws.CorrelatedTarget {
	c.mu.Lock()
	defer c.mu.Unlock()

	cutoff := now.Add(-c.window)
	entries := c.byHop[hop][:0]
	for _, e := range c.byHop[hop] {
		if e.at.After(cutoff) && e.targetID != targetID {
			entries = append(entries, e)
		}
	}
	entries = append(entries, correlationEntry{targetID: targetID, target: target, at: now})
	c.byHop[hop] = entries

	c.pruneLocked(now)

	targets := make([]ws.CorrelatedTarget, len(entries))
	for i, e := range entries {
		targets[i] = e.target
	}
	return targets
}

// pruneLocked drops expired entries and empty hop groups. Must be called
// with c.mu held.
func (c *correlationTracker) pruneLocked(now time.Time) {
	cutoff := now.Add(-c.window)
	for hop, entries := range c.byHop {
		fresh := entries[:0]
		for _, e := range entries {
			if e.at.After(cutoff) {
				fresh = append(fresh, e)
			}
		}
		if len(fresh) == 0 {
			delete(c.byHop, hop)
		} else {
			c.byHop[hop] = fresh
		}
	}
}
