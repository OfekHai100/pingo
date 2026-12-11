package api

import (
	"context"
	"math"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/ping"
)

// outageChainTraceMaxHops and outageChainTraceTimeoutPerHopMs mirror the
// parameters getTargetRouteHandler (GET /targets/:id/route) uses for its own
// on-demand traceroute - same tool, same cost, just a different destination.
const (
	outageChainTraceMaxHops         = 20
	outageChainTraceTimeoutPerHopMs = 600
)

// createTopologyFromOutageHandler backs the "show topology" button on a
// correlated-outage card (both the historical list and the live bottom-right
// notification): it auto-generates and persists a real Topology - the shared
// hop device(s) in the center, wired out to every device affected by that
// same event - reusing the existing topology editor/store to view it. There
// is no real network-adjacency model anywhere else in this app; the shared
// traceroute hop *is* the only known relationship between these devices, so
// that's exactly what gets drawn.
type outageTopologyDeviceRef struct {
	DeviceID int64 `json:"device_id"`
}

type outageTopologyTargetRef struct {
	IP        string                    `json:"ip"`
	NewStatus string                    `json:"new_status"`
	Devices   []outageTopologyDeviceRef `json:"devices"`
}

type createOutageTopologyRequest struct {
	Hop        string                    `json:"hop" binding:"required"`
	HopDevices []outageTopologyDeviceRef `json:"hop_devices"`
	Targets    []outageTopologyTargetRef `json:"targets" binding:"required"`
	Timestamp  string                    `json:"timestamp"`
}

type outageNodeSpec struct {
	name     string
	ip       string
	nodeType string
	status   string
}

// outageTopologyName is deterministic per (hop, timestamp) so a repeat click
// on the same event - e.g. a double-click, or the same historical event
// viewed again later - finds and reuses the topology already generated for
// it instead of piling up duplicates.
func outageTopologyName(hop, rawTimestamp string) string {
	label := rawTimestamp
	if t, err := time.Parse(time.RFC3339, rawTimestamp); err == nil {
		label = t.Format("02/01/2006 15:04:05")
	}
	return "תקלה משותפת – " + hop + " – " + label
}

// resolveOutageDeviceSpecs looks up each referenced device, keeping only
// ones the caller actually owns and skipping ones already used elsewhere in
// this event (e.g. a device referenced both as the hop and as an affected
// target, or the same device aliased under two targets). Devices that no
// longer exist or aren't owned by the caller are silently dropped rather
// than failing the whole request - the topology is still useful with
// whatever subset resolves.
//
// Several devices can alias the same physical IP across dashboards (the same
// box monitored under two different names/panels); seenIPs collapses those
// down to one node per IP, named after whichever alias is encountered first,
// instead of drawing a duplicate node per alias.
//
// Nodes are built standalone (never linked via device_id) on purpose: this
// diagram illustrates one frozen moment - what failed together during THIS
// event - not the device's live status. A linked node's displayed status
// always tracks the real device going forward, which would make an old
// event's topology silently relabel itself "UP" once the device recovers.
// status is what every device built from refs should be shown as (the
// event's outcome for it - e.g. the hop's own UP, or a target's DOWN).
func resolveOutageDeviceSpecs(ctx context.Context, store *db.Store, userID int64, refs []outageTopologyDeviceRef, status string, seenDeviceIDs map[int64]bool, seenIPs map[string]bool) []outageNodeSpec {
	specs := make([]outageNodeSpec, 0, len(refs))
	for _, ref := range refs {
		if ref.DeviceID == 0 || seenDeviceIDs[ref.DeviceID] {
			continue
		}
		device, err := store.GetDevice(ctx, ref.DeviceID)
		if err != nil || device.UserID != userID {
			continue
		}
		seenDeviceIDs[ref.DeviceID] = true
		if device.IP != "" {
			if seenIPs[device.IP] {
				continue
			}
			seenIPs[device.IP] = true
		}
		specs = append(specs, outageNodeSpec{name: device.Name, ip: device.IP, nodeType: device.Type, status: status})
	}
	return specs
}

// outageCenterPositions lays out n nodes in a horizontal row centered on the
// origin - used for the (almost always singular) hop node(s).
func outageCenterPositions(n int) [][2]float64 {
	const span = 190.0 // topology node box (150px) plus a comfortable gap
	positions := make([][2]float64, n)
	start := -float64(n-1) * span / 2
	for i := 0; i < n; i++ {
		positions[i] = [2]float64{start + float64(i)*span, 0}
	}
	return positions
}

// outageRingPositions lays out n nodes evenly around a circle centered on
// the hop node(s) - used for the affected devices, so the diagram reads as a
// star radiating out from the shared point of failure.
func outageRingPositions(n int) [][2]float64 {
	const radius = 380.0
	positions := make([][2]float64, n)
	for i := 0; i < n; i++ {
		angle := 2*math.Pi*float64(i)/float64(n) - math.Pi/2
		positions[i] = [2]float64{radius * math.Cos(angle), radius * math.Sin(angle)}
	}
	return positions
}

// outageChainPositions lays out n nodes in a horizontal line to the right of
// the hop row, ending just beside it - used for the intermediate hops on the
// way to the shared hop, so the diagram reads right-to-left as a real
// traceroute (matching this app's Hebrew RTL layout): monitoring host
// (implicit) -> ... -> chain[0] -> ... -> chain[n-1] -> hop. specs[i] must
// already be ordered nearest-the-monitoring-host-first (index 0) to
// nearest-the-shared-hop-last (index n-1), so index n-1 sits closest to the
// hop row and index 0 is furthest away (rightmost).
//
// yOffset keeps every chain node off y=0 on purpose: outageRingPositions can
// place a node at exactly (radius, 0) - directly right of the hop - when n
// is a multiple of 4 (angle 0 falls at i = n/4), and radius (380) is an
// exact multiple of this function's own step (190) - so a centered chain
// would land one of its own nodes on that exact same point, stacking two
// unrelated nodes on top of each other.
func outageChainPositions(n int) [][2]float64 {
	const step = 190.0 // matches outageCenterPositions' span
	const yOffset = -190.0
	positions := make([][2]float64, n)
	for i := 0; i < n; i++ {
		positions[i] = [2]float64{step * float64(n-i), yOffset}
	}
	return positions
}

// resolveOutageHopChainSpecs re-traces the route to the shared hop's own IP
// to recover the intermediate hops between the monitoring host and it. This
// can never be read back from stored data: the correlation detector only
// ever records OneBefore.Address, the single last-reachable hop, never the
// full path (see internal/sched/correlation.go) - so the only way to draw
// "the hops on the way to the mutual hop, as in tracert" is to run a fresh
// traceroute here, exactly like GET /targets/:id/route does for one target.
// Best-effort: any failure (invalid IP, trace timeout, host unreachable)
// silently yields no chain, falling back to today's plain hop-centered star,
// the same graceful-degradation philosophy resolveOutageDeviceSpecs uses.
func resolveOutageHopChainSpecs(ctx context.Context, store *db.Store, userID int64, hopIP string, seenIPs map[string]bool) []outageNodeSpec {
	hopIP = strings.TrimSpace(hopIP)
	if net.ParseIP(hopIP) == nil {
		return nil
	}

	hops, err := ping.TraceRoute(ctx, hopIP, outageChainTraceMaxHops, outageChainTraceTimeoutPerHopMs)
	if err != nil || len(hops) == 0 {
		return nil
	}
	// The trace's own last hop is the shared hop itself when reached - already
	// drawn as the hop node(s), so only the hops strictly before it are new.
	if strings.EqualFold(strings.TrimSpace(hops[len(hops)-1]), hopIP) {
		hops = hops[:len(hops)-1]
	}

	ips := make([]string, 0, len(hops))
	for _, hop := range hops {
		trimmed := strings.TrimSpace(hop)
		if trimmed == "" || seenIPs[trimmed] {
			continue
		}
		ips = append(ips, trimmed)
	}
	if len(ips) == 0 {
		return nil
	}

	// isAdmin=false: this diagram only ever shows the caller's own devices,
	// mirroring resolveOutageDeviceSpecs' explicit per-device ownership check
	// rather than an admin's wider visibility.
	monitoredByIP, err := store.MonitoredHopMetaForUser(ctx, userID, false, ips)
	if err != nil {
		monitoredByIP = map[string]domain.OneBefore{}
	}

	specs := make([]outageNodeSpec, 0, len(ips))
	for _, ip := range ips {
		seenIPs[ip] = true
		spec := outageNodeSpec{name: ip, ip: ip, nodeType: "Router", status: domain.StatusUp}
		// MonitoredHopMetaForUser already picks one arbitrary owned device when
		// several alias the same IP (first match wins) and hands back its name
		// directly - no need for a separate per-hop GetDevice round trip just to
		// label the node.
		if meta, ok := monitoredByIP[ip]; ok && meta.IsMonitored && meta.DeviceName != "" {
			spec.name = meta.DeviceName
		}
		specs = append(specs, spec)
	}
	return specs
}

func createTopologyFromOutageHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createOutageTopologyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Hop = strings.TrimSpace(req.Hop)
		if req.Hop == "" || len(req.Targets) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "אין מספיק מידע ליצירת טופולוגיה"})
			return
		}

		userID := auth.GetUserID(c)
		ctx := c.Request.Context()
		name := outageTopologyName(req.Hop, req.Timestamp)

		if exists, err := store.TopologyNameExistsForUser(ctx, userID, name, 0); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הטופולוגיה"})
			return
		} else if exists {
			topologies, err := store.ListTopologiesByUser(ctx, userID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה הקיימת"})
				return
			}
			for _, t := range topologies {
				if strings.EqualFold(t.Name, name) {
					c.JSON(http.StatusOK, gin.H{"id": t.ID})
					return
				}
			}
		}

		seenDeviceIDs := map[int64]bool{}
		seenIPs := map[string]bool{}
		// The hop is, by definition, the last point that was still reachable
		// when the affected targets went down - so it's drawn as UP.
		hopSpecs := resolveOutageDeviceSpecs(ctx, store, userID, req.HopDevices, domain.StatusUp, seenDeviceIDs, seenIPs)
		if len(hopSpecs) == 0 {
			// No monitored device sits at the hop's IP - draw it as a
			// standalone node anyway, since it's still the shared point the
			// outage fanned out from.
			hopSpecs = []outageNodeSpec{{name: req.Hop, ip: req.Hop, nodeType: "Router", status: domain.StatusUp}}
			seenIPs[req.Hop] = true
		}

		var targetSpecs []outageNodeSpec
		for _, target := range req.Targets {
			status := domain.StatusDown
			if strings.EqualFold(target.NewStatus, domain.StatusFlickering) {
				status = domain.StatusFlickering
			}
			deviceSpecs := resolveOutageDeviceSpecs(ctx, store, userID, target.Devices, status, seenDeviceIDs, seenIPs)
			if len(deviceSpecs) > 0 {
				targetSpecs = append(targetSpecs, deviceSpecs...)
				continue
			}
			ip := strings.TrimSpace(target.IP)
			if ip == "" || seenIPs[ip] {
				continue
			}
			seenIPs[ip] = true
			targetSpecs = append(targetSpecs, outageNodeSpec{name: ip, ip: ip, nodeType: "End Device", status: status})
		}

		chainSpecs := resolveOutageHopChainSpecs(ctx, store, userID, req.Hop, seenIPs)

		topology, err := store.CreateAutoTopology(ctx, userID, name)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הטופולוגיה"})
			return
		}

		createNodes := func(specs []outageNodeSpec, positions [][2]float64) []int64 {
			ids := make([]int64, 0, len(specs))
			for i, spec := range specs {
				var ipPtr *string
				if spec.ip != "" {
					ip := spec.ip
					ipPtr = &ip
				}
				node, err := store.CreateTopologyNode(ctx, topology.ID, spec.name, spec.nodeType, positions[i][0], positions[i][1], nil, ipPtr, spec.status)
				if err != nil {
					continue
				}
				ids = append(ids, node.ID)
			}
			return ids
		}

		hopNodeIDs := createNodes(hopSpecs, outageCenterPositions(len(hopSpecs)))
		targetNodeIDs := createNodes(targetSpecs, outageRingPositions(len(targetSpecs)))
		chainNodeIDs := createNodes(chainSpecs, outageChainPositions(len(chainSpecs)))

		for _, hopID := range hopNodeIDs {
			for _, targetID := range targetNodeIDs {
				_, _ = store.CreateTopologyEdge(ctx, topology.ID, hopID, targetID, "")
			}
		}

		// Chain the intermediate hops in sequence (monitoring host -> ... ->
		// hop), then wire the hop-adjacent end of that chain into every hop
		// node, same fan-out style as the hop -> target edges above.
		for i := 0; i+1 < len(chainNodeIDs); i++ {
			_, _ = store.CreateTopologyEdge(ctx, topology.ID, chainNodeIDs[i], chainNodeIDs[i+1], "")
		}
		if len(chainNodeIDs) > 0 {
			lastChainID := chainNodeIDs[len(chainNodeIDs)-1]
			for _, hopID := range hopNodeIDs {
				_, _ = store.CreateTopologyEdge(ctx, topology.ID, lastChainID, hopID, "")
			}
		}

		writeAuditLog(c, store, "topology", topology.ID, "create", nil, map[string]interface{}{
			"name":    topology.Name,
			"user_id": topology.UserID,
			"source":  "correlated_outage",
		})

		c.JSON(http.StatusCreated, gin.H{"id": topology.ID})
	}
}
