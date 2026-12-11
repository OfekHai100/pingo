package main

import (
	"sync/atomic"

	"pinger/backend/internal/rollup"
)

// retentionHolder is a stable stand-in for a *rollup.PingHistoryRetentionController
// that may not exist yet at boot (created only once Postgres is reachable —
// see main.go's startDBDependentWorkers). Passed into api.Register2 and
// scheduler.SetHistoryWriteGate unconditionally at startup; every method
// forwards to the real controller once set() is called, and returns a safe
// zero value before that, so degraded-mode boot and a later live promotion
// both just work without re-registering routes or re-wiring the scheduler.
type retentionHolder struct {
	controller atomic.Pointer[rollup.PingHistoryRetentionController]
}

func (h *retentionHolder) set(c *rollup.PingHistoryRetentionController) {
	h.controller.Store(c)
}

func (h *retentionHolder) RetentionStatus() rollup.RetentionStatus {
	if c := h.controller.Load(); c != nil {
		return c.RetentionStatus()
	}
	return rollup.RetentionStatus{}
}

func (h *retentionHolder) HistoryWritePaused() bool {
	if c := h.controller.Load(); c != nil {
		return c.HistoryWritePaused()
	}
	return false
}

func (h *retentionHolder) SetAppDataBudgetBytes(b int64) {
	if c := h.controller.Load(); c != nil {
		c.SetAppDataBudgetBytes(b)
	}
}
