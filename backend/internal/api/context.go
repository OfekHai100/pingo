package api

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

const dbReadTimeout = 5 * time.Second

// reportAnalysisTimeout is used for the preview endpoint, which runs a full
// RunAnalysis across all targets — far heavier than a simple DB read.
const reportAnalysisTimeout = 120 * time.Second

// autoWireTimeout bounds the topology auto-wire endpoint, which runs one
// traceroute per node (each itself capped by autoWireTraceMaxHops *
// autoWireTraceTimeoutPerHopMs, see topology_autowire_handler.go) - a
// topology with many nodes needs real headroom beyond a simple DB read.
const autoWireTimeout = 90 * time.Second

func dbReadContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), dbReadTimeout)
}

func reportAnalysisContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), reportAnalysisTimeout)
}

func autoWireContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), autoWireTimeout)
}
