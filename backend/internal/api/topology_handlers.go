package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

func topologyNameConflictResponse(c *gin.Context) {
	c.JSON(http.StatusConflict, gin.H{"error": "טופולוגיה עם שם זה כבר קיימת"})
}

// resolveTopologyNodeDevice validates an optional device_id supplied for a
// topology node: the device must exist and be owned by the caller. Returns
// the resolved device (nil if deviceID is nil). Writes the HTTP response and
// returns ok=false on any failure.
func resolveTopologyNodeDevice(c *gin.Context, store *db.Store, userID int64, deviceID *int64) (dev *domain.Device, ok bool) {
	if deviceID == nil {
		return nil, true
	}
	dbCtx, cancel := dbReadContext(c)
	defer cancel()
	device, err := store.GetDevice(dbCtx, *deviceID)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusBadRequest, gin.H{"error": "התקן לא נמצא או אינו בבעלותך"})
			return nil, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת ההתקן"})
		return nil, false
	}
	if device.UserID != userID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "התקן לא נמצא או אינו בבעלותך"})
		return nil, false
	}
	return device, true
}

// resolveTopologyNodeIP validates the optional, user-entered target address for a
// standalone node. Linked nodes (deviceID set) always resolve to nil - their
// displayed IP comes from the linked device instead. Writes the HTTP
// response and returns ok=false on an invalid address.
func resolveTopologyNodeIP(c *gin.Context, raw string, deviceID *int64) (ip *string, ok bool) {
	if deviceID != nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, true
	}
	address, err := normalizeTargetAddress(trimmed)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "כתובת יעד לא תקינה"})
		return nil, false
	}
	return &address, true
}

// resolveTopologyNodeStatus validates the user-chosen status for a standalone
// node - required since it has no linked device to derive a live status
// from. Linked nodes (deviceID set) always resolve to "UP"; their displayed
// status comes from the linked device instead, so the stored value is never
// read for them. Writes the HTTP response and returns ok=false on a missing
// or invalid value.
func resolveTopologyNodeStatus(c *gin.Context, raw string, deviceID *int64) (status string, ok bool) {
	if deviceID != nil {
		return domain.StatusUp, true
	}
	if !isValidNodeStatus(raw) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "יש לבחור סטטוס עבור ההתקן"})
		return "", false
	}
	return raw, true
}

func isValidNodeStatus(status string) bool {
	switch status {
	case domain.StatusUp, domain.StatusFlickering, domain.StatusDown:
		return true
	default:
		return false
	}
}

// effectiveNodeIP returns the IP that should be compared for duplicate
// detection: a linked device's real IP takes precedence, otherwise the
// node's own (optional) standalone IP.
func effectiveNodeIP(device *domain.Device, ip *string) string {
	if device != nil {
		return device.IP
	}
	if ip != nil {
		return *ip
	}
	return ""
}

// checkTopologyNodeConflicts verifies no other node in the topology already
// has the given name or effective IP. Writes the HTTP response and returns
// ok=false on a conflict or lookup failure.
func checkTopologyNodeConflicts(c *gin.Context, store *db.Store, topologyID int64, name, effectiveIP string, excludeNodeID int64) bool {
	nameExists, err := store.TopologyNodeNameExistsInTopology(c.Request.Context(), topologyID, name, excludeNodeID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת שם ההתקן"})
		return false
	}
	if nameExists {
		c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים התקן בשם זה בטופולוגיה זו"})
		return false
	}

	if effectiveIP != "" {
		ipExists, err := store.TopologyNodeIPExistsInTopology(c.Request.Context(), topologyID, effectiveIP, excludeNodeID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בבדיקת כתובת ה-IP"})
			return false
		}
		if ipExists {
			c.JSON(http.StatusConflict, gin.H{"error": "כבר קיים התקן עם כתובת IP זו בטופולוגיה זו"})
			return false
		}
	}
	return true
}

// ── Topologies ──────────────────────────────────────────────────────────────

func listTopologiesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		topologies, err := store.ListTopologiesByUser(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיות"})
			return
		}
		c.JSON(http.StatusOK, topologies)
	}
}

func getTopologyHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		topology, err := store.GetTopologyWithNodesAndEdges(dbCtx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "טופולוגיה לא נמצאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		if topology.UserID != userID && role != "admin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		c.JSON(http.StatusOK, topology)
	}
}

type createTopologyRequest struct {
	Name string `json:"name" binding:"required"`
}

func createTopologyHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createTopologyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}

		userID := auth.GetUserID(c)

		if exists, err := store.TopologyNameExistsForUser(c.Request.Context(), userID, req.Name, 0); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הטופולוגיה"})
			return
		} else if exists {
			topologyNameConflictResponse(c)
			return
		}

		topology, err := store.CreateTopology(c.Request.Context(), userID, req.Name)
		if err != nil {
			if errors.Is(err, db.ErrTopologyNameConflict) {
				topologyNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת הטופולוגיה"})
			return
		}

		writeAuditLog(c, store, "topology", topology.ID, "create", nil, map[string]interface{}{
			"name":    topology.Name,
			"user_id": topology.UserID,
		})

		c.JSON(http.StatusCreated, topology)
	}
}

type updateTopologyRequest struct {
	Name string `json:"name" binding:"required"`
}

func updateTopologyHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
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

		userID := auth.GetUserID(c)
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if exists, err := store.TopologyNameExistsForUser(c.Request.Context(), userID, req.Name, id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון הטופולוגיה"})
			return
		} else if exists {
			topologyNameConflictResponse(c)
			return
		}

		if err := store.UpdateTopology(c.Request.Context(), id, req.Name); err != nil {
			if errors.Is(err, db.ErrTopologyNameConflict) {
				topologyNameConflictResponse(c)
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון הטופולוגיה"})
			return
		}

		writeAuditLog(c, store, "topology", id, "update",
			map[string]interface{}{"name": topology.Name, "user_id": topology.UserID},
			map[string]interface{}{"name": req.Name, "user_id": topology.UserID},
		)

		topology.Name = req.Name
		c.JSON(http.StatusOK, topology)
	}
}

func updateTopologyNoteHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateNoteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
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

		userID := auth.GetUserID(c)
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if err := store.SetTopologyNote(c.Request.Context(), id, req.Note); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההערה"})
			return
		}

		writeAuditLog(c, store, "topology", id, "update_note",
			map[string]interface{}{"note": derefNote(topology.Note)},
			map[string]interface{}{"note": req.Note},
		)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

type updateTopologySavedRequest struct {
	Saved bool `json:"saved"`
}

// updateTopologySavedHandler pins/unpins an auto-created topology against the
// retention worker's cleanup (mirrors the saved_summaries bookmark toggle).
// Manually created topologies are never purged regardless of this flag.
func updateTopologySavedHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologySavedRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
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

		userID := auth.GetUserID(c)
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if err := store.SetTopologySaved(c.Request.Context(), id, req.Saved); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון הטופולוגיה"})
			return
		}

		topology.Saved = req.Saved
		c.JSON(http.StatusOK, topology)
	}
}

func deleteTopologyHandler(store *db.Store) gin.HandlerFunc {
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

		userID := auth.GetUserID(c)
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		if err := store.DeleteTopology(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת הטופולוגיה"})
			return
		}

		writeAuditLog(c, store, "topology", id, "delete", map[string]interface{}{
			"name":    topology.Name,
			"user_id": topology.UserID,
		}, nil)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ── Topology nodes ──────────────────────────────────────────────────────────

type createTopologyNodeRequest struct {
	TopologyID int64   `json:"topology_id" binding:"required"`
	Name       string  `json:"name" binding:"required"`
	Type       string  `json:"type" binding:"required"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	DeviceID   *int64  `json:"device_id"`
	IP         string  `json:"ip"`
	Status     string  `json:"status"`
}

func createTopologyNodeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createTopologyNodeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}
		if !isValidDeviceType(req.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "סוג התקן לא תקין"})
			return
		}

		userID := auth.GetUserID(c)

		dbCtx, cancel := dbReadContext(c)
		topology, err := store.GetTopology(dbCtx, req.TopologyID)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "טופולוגיה לא נמצאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		device, ok := resolveTopologyNodeDevice(c, store, userID, req.DeviceID)
		if !ok {
			return
		}
		ip, ok := resolveTopologyNodeIP(c, req.IP, req.DeviceID)
		if !ok {
			return
		}
		status, ok := resolveTopologyNodeStatus(c, req.Status, req.DeviceID)
		if !ok {
			return
		}
		if !checkTopologyNodeConflicts(c, store, req.TopologyID, req.Name, effectiveNodeIP(device, ip), 0) {
			return
		}

		node, err := store.CreateTopologyNode(c.Request.Context(), req.TopologyID, req.Name, req.Type, req.X, req.Y, req.DeviceID, ip, status)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהוספת ההתקן"})
			return
		}
		if joined, err := store.GetTopologyNodeWithDevice(c.Request.Context(), node.ID); err == nil {
			node = joined
		}

		writeAuditLog(c, store, "topology_node", node.ID, "create", nil, map[string]interface{}{
			"topology_id": node.TopologyID,
			"name":        node.Name,
			"type":        node.Type,
			"device_id":   node.DeviceID,
		})

		c.JSON(http.StatusCreated, node)
	}
}

// loadTopologyNodeForWrite fetches the node and checks the caller owns its
// parent topology. Writes the HTTP response and returns ok=false on failure.
func loadTopologyNodeForWrite(c *gin.Context, store *db.Store, nodeID int64) (node *domain.TopologyNode, ok bool) {
	dbCtx, cancel := dbReadContext(c)
	defer cancel()

	node, err := store.GetTopologyNode(dbCtx, nodeID)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "התקן לא נמצא"})
			return nil, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת ההתקן"})
		return nil, false
	}

	ownerID, err := store.GetTopologyOwner(dbCtx, node.TopologyID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
		return nil, false
	}
	if ownerID != auth.GetUserID(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
		return nil, false
	}

	return node, true
}

type updateTopologyNodeRequest struct {
	Name     string `json:"name" binding:"required"`
	Type     string `json:"type" binding:"required"`
	DeviceID *int64 `json:"device_id"`
	IP       string `json:"ip"`
	Status   string `json:"status"`
}

func updateTopologyNodeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyNodeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם הוא שדה חובה"})
			return
		}
		if !isValidDeviceType(req.Type) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "סוג התקן לא תקין"})
			return
		}

		node, ok := loadTopologyNodeForWrite(c, store, id)
		if !ok {
			return
		}

		device, ok := resolveTopologyNodeDevice(c, store, auth.GetUserID(c), req.DeviceID)
		if !ok {
			return
		}
		ip, ok := resolveTopologyNodeIP(c, req.IP, req.DeviceID)
		if !ok {
			return
		}
		status, ok := resolveTopologyNodeStatus(c, req.Status, req.DeviceID)
		if !ok {
			return
		}
		if !checkTopologyNodeConflicts(c, store, node.TopologyID, req.Name, effectiveNodeIP(device, ip), id) {
			return
		}

		if err := store.UpdateTopologyNode(c.Request.Context(), id, req.Name, req.Type, req.DeviceID, ip, status); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון ההתקן"})
			return
		}

		writeAuditLog(c, store, "topology_node", id, "update",
			map[string]interface{}{"name": node.Name, "type": node.Type, "device_id": node.DeviceID},
			map[string]interface{}{"name": req.Name, "type": req.Type, "device_id": req.DeviceID},
		)

		result, err := store.GetTopologyNodeWithDevice(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת ההתקן המעודכן"})
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

type updateTopologyNodePositionRequest struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func updateTopologyNodePositionHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyNodePositionRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		if _, ok := loadTopologyNodeForWrite(c, store, id); !ok {
			return
		}

		if err := store.UpdateTopologyNodePosition(c.Request.Context(), id, req.X, req.Y); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון המיקום"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deleteTopologyNodeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		node, ok := loadTopologyNodeForWrite(c, store, id)
		if !ok {
			return
		}

		if err := store.DeleteTopologyNode(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת ההתקן"})
			return
		}

		writeAuditLog(c, store, "topology_node", id, "delete", map[string]interface{}{
			"topology_id": node.TopologyID,
			"name":        node.Name,
			"type":        node.Type,
		}, nil)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ── Topology edges (wires) ──────────────────────────────────────────────────

type createTopologyEdgeRequest struct {
	TopologyID int64  `json:"topology_id" binding:"required"`
	NodeAID    int64  `json:"node_a_id" binding:"required"`
	NodeBID    int64  `json:"node_b_id" binding:"required"`
	Label      string `json:"label"`
}

func createTopologyEdgeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createTopologyEdgeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		if req.NodeAID == req.NodeBID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "לא ניתן לחווט התקן לעצמו"})
			return
		}

		userID := auth.GetUserID(c)

		dbCtx, cancel := dbReadContext(c)
		topology, err := store.GetTopology(dbCtx, req.TopologyID)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "טופולוגיה לא נמצאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		dbCtx2, cancel2 := dbReadContext(c)
		nodeA, errA := store.GetTopologyNode(dbCtx2, req.NodeAID)
		nodeB, errB := store.GetTopologyNode(dbCtx2, req.NodeBID)
		cancel2()
		if errA != nil || errB != nil || nodeA.TopologyID != req.TopologyID || nodeB.TopologyID != req.TopologyID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "התקן לא שייך לטופולוגיה זו"})
			return
		}

		edge, err := store.CreateTopologyEdge(c.Request.Context(), req.TopologyID, req.NodeAID, req.NodeBID, strings.TrimSpace(req.Label))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהוספת החיווט"})
			return
		}

		writeAuditLog(c, store, "topology_edge", edge.ID, "create", nil, map[string]interface{}{
			"topology_id": edge.TopologyID,
			"node_a_id":   edge.NodeAID,
			"node_b_id":   edge.NodeBID,
		})

		c.JSON(http.StatusCreated, edge)
	}
}

// loadTopologyEdgeForWrite fetches the edge and checks the caller owns its
// parent topology. Writes the HTTP response and returns ok=false on failure.
func loadTopologyEdgeForWrite(c *gin.Context, store *db.Store, edgeID int64) (edge *domain.TopologyEdge, ok bool) {
	dbCtx, cancel := dbReadContext(c)
	defer cancel()

	edge, err := store.GetTopologyEdge(dbCtx, edgeID)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "חיווט לא נמצא"})
			return nil, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת החיווט"})
		return nil, false
	}

	ownerID, err := store.GetTopologyOwner(dbCtx, edge.TopologyID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
		return nil, false
	}
	if ownerID != auth.GetUserID(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
		return nil, false
	}

	return edge, true
}

type updateTopologyEdgeRequest struct {
	Label     *string `json:"label"`
	LabelSize *int    `json:"label_size"`
	NodeAID   *int64  `json:"node_a_id"`
	NodeBID   *int64  `json:"node_b_id"`
}

func updateTopologyEdgeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyEdgeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}

		edge, ok := loadTopologyEdgeForWrite(c, store, id)
		if !ok {
			return
		}

		if req.NodeAID != nil || req.NodeBID != nil {
			nodeAID := edge.NodeAID
			if req.NodeAID != nil {
				nodeAID = *req.NodeAID
			}
			nodeBID := edge.NodeBID
			if req.NodeBID != nil {
				nodeBID = *req.NodeBID
			}
			if nodeAID == nodeBID {
				c.JSON(http.StatusBadRequest, gin.H{"error": "לא ניתן לחווט התקן לעצמו"})
				return
			}

			dbCtx, cancel := dbReadContext(c)
			nodeA, errA := store.GetTopologyNode(dbCtx, nodeAID)
			nodeB, errB := store.GetTopologyNode(dbCtx, nodeBID)
			cancel()
			if errA != nil || errB != nil || nodeA.TopologyID != edge.TopologyID || nodeB.TopologyID != edge.TopologyID {
				c.JSON(http.StatusBadRequest, gin.H{"error": "התקן לא שייך לטופולוגיה זו"})
				return
			}

			if err := store.UpdateTopologyEdgeEndpoints(c.Request.Context(), id, nodeAID, nodeBID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון החיווט"})
				return
			}

			writeAuditLog(c, store, "topology_edge", id, "update",
				map[string]interface{}{"node_a_id": edge.NodeAID, "node_b_id": edge.NodeBID},
				map[string]interface{}{"node_a_id": nodeAID, "node_b_id": nodeBID},
			)
		}

		if req.Label != nil {
			label := strings.TrimSpace(*req.Label)
			if err := store.UpdateTopologyEdgeLabel(c.Request.Context(), id, label); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון החיווט"})
				return
			}
		}

		if req.LabelSize != nil {
			if !isValidBlockFontSize(*req.LabelSize) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "גודל תווית לא תקין"})
				return
			}
			if err := store.UpdateTopologyEdgeLabelSize(c.Request.Context(), id, *req.LabelSize); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון החיווט"})
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deleteTopologyEdgeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		edge, ok := loadTopologyEdgeForWrite(c, store, id)
		if !ok {
			return
		}

		if err := store.DeleteTopologyEdge(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת החיווט"})
			return
		}

		writeAuditLog(c, store, "topology_edge", id, "delete", map[string]interface{}{
			"topology_id": edge.TopologyID,
			"node_a_id":   edge.NodeAID,
			"node_b_id":   edge.NodeBID,
		}, nil)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ── Topology background blocks ──────────────────────────────────────────────

const (
	minTopologyBlockSize = 40
	maxTopologyBlockSize = 4000
	minBlockFontSize     = 10
	maxBlockFontSize     = 48
)

var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func isValidBlockColor(color string) bool {
	return hexColorPattern.MatchString(color)
}

func isValidBlockSize(width, height float64) bool {
	return width >= minTopologyBlockSize && width <= maxTopologyBlockSize &&
		height >= minTopologyBlockSize && height <= maxTopologyBlockSize
}

// isValidBlockFontSize validates both a block's title_size and note_size -
// they share the same allowed range.
func isValidBlockFontSize(size int) bool {
	return size >= minBlockFontSize && size <= maxBlockFontSize
}

// loadTopologyBlockForWrite fetches the block and checks the caller owns its
// parent topology. Writes the HTTP response and returns ok=false on failure.
func loadTopologyBlockForWrite(c *gin.Context, store *db.Store, blockID int64) (block *domain.TopologyBlock, ok bool) {
	dbCtx, cancel := dbReadContext(c)
	defer cancel()

	block, err := store.GetTopologyBlock(dbCtx, blockID)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "אזור רקע לא נמצא"})
			return nil, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת אזור הרקע"})
		return nil, false
	}

	ownerID, err := store.GetTopologyOwner(dbCtx, block.TopologyID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
		return nil, false
	}
	if ownerID != auth.GetUserID(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
		return nil, false
	}

	return block, true
}

type createTopologyBlockRequest struct {
	TopologyID int64   `json:"topology_id" binding:"required"`
	Title      string  `json:"title" binding:"required"`
	TitleSize  int     `json:"title_size"`
	Note       string  `json:"note"`
	NoteSize   int     `json:"note_size"`
	Color      string  `json:"color" binding:"required"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
}

func createTopologyBlockHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createTopologyBlockRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Title = strings.TrimSpace(req.Title)
		if req.Title == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "כותרת היא שדה חובה"})
			return
		}
		if !isValidBlockColor(req.Color) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "צבע לא תקין"})
			return
		}
		if !isValidBlockSize(req.Width, req.Height) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל אזור הרקע לא תקין"})
			return
		}
		if req.TitleSize == 0 {
			req.TitleSize = 14
		}
		if !isValidBlockFontSize(req.TitleSize) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל כותרת לא תקין"})
			return
		}
		if req.NoteSize == 0 {
			req.NoteSize = 11
		}
		if !isValidBlockFontSize(req.NoteSize) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל הערה לא תקין"})
			return
		}

		userID := auth.GetUserID(c)

		dbCtx, cancel := dbReadContext(c)
		topology, err := store.GetTopology(dbCtx, req.TopologyID)
		cancel()
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "טופולוגיה לא נמצאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הטופולוגיה"})
			return
		}
		if topology.UserID != userID {
			c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
			return
		}

		var note *string
		if trimmed := strings.TrimSpace(req.Note); trimmed != "" {
			note = &trimmed
		}

		block, err := store.CreateTopologyBlock(c.Request.Context(), req.TopologyID, req.Title, req.Color, req.TitleSize, note, req.NoteSize, req.X, req.Y, req.Width, req.Height)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהוספת אזור הרקע"})
			return
		}

		writeAuditLog(c, store, "topology_block", block.ID, "create", nil, map[string]interface{}{
			"topology_id": block.TopologyID,
			"title":       block.Title,
		})

		c.JSON(http.StatusCreated, block)
	}
}

type updateTopologyBlockRequest struct {
	Title     string `json:"title" binding:"required"`
	TitleSize int    `json:"title_size"`
	Note      string `json:"note"`
	NoteSize  int    `json:"note_size"`
	Color     string `json:"color" binding:"required"`
}

func updateTopologyBlockHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyBlockRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Title = strings.TrimSpace(req.Title)
		if req.Title == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "כותרת היא שדה חובה"})
			return
		}
		if !isValidBlockColor(req.Color) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "צבע לא תקין"})
			return
		}
		if req.TitleSize == 0 {
			req.TitleSize = 14
		}
		if !isValidBlockFontSize(req.TitleSize) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל כותרת לא תקין"})
			return
		}
		if req.NoteSize == 0 {
			req.NoteSize = 11
		}
		if !isValidBlockFontSize(req.NoteSize) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל הערה לא תקין"})
			return
		}

		block, ok := loadTopologyBlockForWrite(c, store, id)
		if !ok {
			return
		}

		var note *string
		if trimmed := strings.TrimSpace(req.Note); trimmed != "" {
			note = &trimmed
		}

		if err := store.UpdateTopologyBlock(c.Request.Context(), id, req.Title, req.Color, req.TitleSize, note, req.NoteSize); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון אזור הרקע"})
			return
		}

		writeAuditLog(c, store, "topology_block", id, "update",
			map[string]interface{}{"title": block.Title, "color": block.Color},
			map[string]interface{}{"title": req.Title, "color": req.Color},
		)

		block.Title = req.Title
		block.TitleSize = req.TitleSize
		block.Color = req.Color
		block.Note = note
		block.NoteSize = req.NoteSize
		c.JSON(http.StatusOK, block)
	}
}

type updateTopologyBlockGeometryRequest struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func updateTopologyBlockGeometryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		var req updateTopologyBlockGeometryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		if !isValidBlockSize(req.Width, req.Height) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "גודל אזור הרקע לא תקין"})
			return
		}

		if _, ok := loadTopologyBlockForWrite(c, store, id); !ok {
			return
		}

		if err := store.UpdateTopologyBlockGeometry(c.Request.Context(), id, req.X, req.Y, req.Width, req.Height); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בעדכון המיקום"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deleteTopologyBlockHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}

		block, ok := loadTopologyBlockForWrite(c, store, id)
		if !ok {
			return
		}

		if err := store.DeleteTopologyBlock(c.Request.Context(), id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת אזור הרקע"})
			return
		}

		writeAuditLog(c, store, "topology_block", id, "delete", map[string]interface{}{
			"topology_id": block.TopologyID,
			"title":       block.Title,
		}, nil)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}
