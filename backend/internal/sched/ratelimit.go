package sched

import (
	"strings"
	"sync"
	"time"
)

// SubnetLimiter limits concurrency per /24 subnet.
type SubnetLimiter struct {
	mu           sync.Mutex
	limiters     map[string]*subnetLimiterEntry
	max          int
	cleanupEvery time.Duration
	lastCleanup  time.Time
	now          func() time.Time
}

type subnetLimiterEntry struct {
	sem       chan struct{}
	refs      int
	idleSince time.Time
}

func NewSubnetLimiter(max int) *SubnetLimiter {
	if max <= 0 {
		max = 64
	}
	return &SubnetLimiter{
		limiters:     make(map[string]*subnetLimiterEntry),
		max:          max,
		cleanupEvery: time.Minute,
		now:          time.Now,
	}
}

func (sl *SubnetLimiter) Acquire(ip string) {
	key := subnetKey(ip)
	sl.mu.Lock()
	now := sl.now()
	entry, ok := sl.limiters[key]
	if !ok {
		entry = &subnetLimiterEntry{sem: make(chan struct{}, sl.max)}
		sl.limiters[key] = entry
	}
	entry.refs++
	entry.idleSince = time.Time{}
	sl.cleanupLocked(now)
	sl.mu.Unlock()

	entry.sem <- struct{}{}
}

func (sl *SubnetLimiter) Release(ip string) {
	key := subnetKey(ip)
	sl.mu.Lock()
	entry, ok := sl.limiters[key]
	sl.mu.Unlock()
	if ok {
		<-entry.sem
		sl.mu.Lock()
		if entry.refs > 0 {
			entry.refs--
		}
		if entry.refs == 0 {
			entry.idleSince = sl.now()
		}
		sl.cleanupLocked(entry.idleSince)
		sl.mu.Unlock()
	}
}

func (sl *SubnetLimiter) cleanupLocked(now time.Time) {
	if sl.cleanupEvery <= 0 || now.IsZero() {
		return
	}
	if sl.lastCleanup.IsZero() {
		sl.lastCleanup = now
		return
	}
	if now.Sub(sl.lastCleanup) < sl.cleanupEvery {
		return
	}

	for key, entry := range sl.limiters {
		if entry.refs == 0 && len(entry.sem) == 0 && !entry.idleSince.IsZero() && !entry.idleSince.After(sl.lastCleanup) {
			delete(sl.limiters, key)
		}
	}
	sl.lastCleanup = now
}

// subnetKey extracts the /24 prefix from an IP address.
func subnetKey(ip string) string {
	lastDot := strings.LastIndex(ip, ".")
	if lastDot == -1 {
		return ip
	}
	return ip[:lastDot]
}
