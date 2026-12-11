package api

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/ping"
)

// autoWireTraceMaxHops/autoWireTraceTimeoutPerHopMs mirror the on-demand,
// user-triggered traceroute getTargetRouteHandler (GET /targets/:id/route)
// already uses - this is the same "run it now, the user is waiting" cost,
// just fanned out across every node in the topology instead of one target.
const (
	autoWireTraceMaxHops         = 20
	autoWireTraceTimeoutPerHopMs = 600
	// autoWireConcurrency bounds how many traceroutes run at once, mirroring
	// sched.go's diagWorkers pool - large enough to keep a topology with
	// dozens of nodes from taking minutes wall-clock, small enough not to
	// flood the host with concurrent tracert/traceroute subprocesses.
	autoWireConcurrency = 6
)

// autoWireTopologyHandler backs the "auto-wire" button on a manually-built
// topology: for every node with a resolvable IP (either a linked device's
// own IP, or a standalone node's user-entered IP), it traces the route to
// that IP and, walking backward from the node itself, wires it to the
// nearest OTHER node in this same topology whose IP appears anywhere along
// that path. This is the same "shared traceroute hop is the only known
// relationship between devices" idea createTopologyFromOutageHandler uses,
// generalized from one hop-centered star to an arbitrary set of nodes: each
// node ends up connected to whichever of its topology-mates sits closest to
// it on its own route, rather than to a single synthetic hop.
//
// Not offered for auto_created topologies - those are already wired exactly
// as observed at the moment of the correlated-outage event; re-wiring them
// from a fresh traceroute would silently replace that historical snapshot
// with the network's current (possibly different) path.
func autoWireTopologyHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		topology, err := store.GetTopology(dbCtx, id)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "טופולוגיה לא נמצאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}
		if topology.UserID != auth.GetUserID(c) {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}
		if topology.AutoCreated {
			c.JSON(http.StatusBadRequest, gin.H{"error": "לא ניתן לחווט אוטומטית טופולוגיה שנוצרה אוטומטית מתוך אירוע תקלה"})
			return
		}

		dbCtx2, cancel2 := dbReadContext(c)
		full, err := store.GetTopologyWithNodesAndEdges(dbCtx2, id)
		cancel2()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}

		// First node registered under a given IP wins ties (e.g. two aliases
		// of the same physical box) - deterministic and good enough, since
		// which of several same-IP nodes gets the wire is cosmetic.
		ipToNodeID := make(map[string]int64, len(full.Nodes))
		for _, n := range full.Nodes {
			ip := autoWireNodeIP(n)
			if ip == "" {
				continue
			}
			if _, exists := ipToNodeID[ip]; !exists {
				ipToNodeID[ip] = n.ID
			}
		}

		var mu sync.Mutex
		existingPairs := make(map[[2]int64]bool, len(full.Edges))
		for _, e := range full.Edges {
			existingPairs[autoWirePairKey(e.NodeAID, e.NodeBID)] = true
		}

		traceCtx, traceCancel := autoWireContext(c)
		defer traceCancel()

		sem := make(chan struct{}, autoWireConcurrency)
		var wg sync.WaitGroup
		var created int32

		for _, n := range full.Nodes {
			ip := autoWireNodeIP(n)
			if ip == "" {
				continue
			}
			nodeID, nodeIP := n.ID, ip
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()

				hops, err := ping.TraceRoute(traceCtx, nodeIP, autoWireTraceMaxHops, autoWireTraceTimeoutPerHopMs)
				if err != nil || len(hops) == 0 {
					return
				}

				// Walk backward from the hop nearest this node (its own IP,
				// when reached, is last) toward the monitoring host, and
				// wire to the FIRST other topology node found along the
				// way - i.e. whichever known node sits closest to it.
				for i := len(hops) - 1; i >= 0; i-- {
					hopIP := strings.TrimSpace(hops[i])
					if hopIP == "" || hopIP == nodeIP {
						continue
					}

					mu.Lock()
					otherID, ok := ipToNodeID[hopIP]
					if !ok || otherID == nodeID {
						mu.Unlock()
						continue
					}
					key := autoWirePairKey(nodeID, otherID)
					if existingPairs[key] {
						mu.Unlock()
						break
					}
					existingPairs[key] = true
					mu.Unlock()

					if _, err := store.CreateTopologyEdge(traceCtx, id, otherID, nodeID, ""); err == nil {
						atomic.AddInt32(&created, 1)
					}
					break
				}
			}()
		}
		wg.Wait()

		writeAuditLog(c, store, "topology", id, "auto_wire", nil, map[string]interface{}{
			"created_edges": created,
		})

		c.JSON(http.StatusOK, gin.H{"created": created})
	}
}

// autoWireNodeIP resolves the address auto-wiring should trace for a node:
// a linked device's own (live) IP takes priority, falling back to a
// standalone node's user-entered one. Mirrors TopologyNode.IP's own
// doc comment - the two are mutually exclusive in practice.
func autoWireNodeIP(n domain.TopologyNode) string {
	if n.LinkedDevice != nil {
		return strings.TrimSpace(n.LinkedDevice.IP)
	}
	if n.IP != nil {
		return strings.TrimSpace(*n.IP)
	}
	return ""
}

func autoWirePairKey(a, b int64) [2]int64 {
	if a < b {
		return [2]int64{a, b}
	}
	return [2]int64{b, a}
}
