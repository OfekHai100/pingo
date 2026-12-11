package ws

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

const (
	clientSendBufferSize        = 1024
	wsDropReasonClientQueueFull = "client_queue_full"
	wsDropReasonLatestMessage   = "latest_message"
)

// hubStore is satisfied by *db.Store and by test stubs.
type hubStore interface {
	GetDashboardOwner(ctx context.Context, id int64) (int64, error)
	GetUserDashboardAccessLevel(ctx context.Context, dashboardID, userID int64) (string, []int64, error)
	DevicesForTarget(ctx context.Context, targetID int64) ([]domain.Device, error)
	// Available reports whether the store has a live database connection.
	// BroadcastStateChange uses it to skip the DevicesForTarget lookup (and
	// the dashboard/panel/device names it needs) while degraded, and send a
	// leaner target-only broadcast instead of dropping the update.
	Available() bool
}

// Message is the JSON envelope sent to clients.
type Message struct {
	Type                  string             `json:"type"`
	DashboardID           int64              `json:"dashboard_id,omitempty"`
	DashboardName         string             `json:"dashboard_name,omitempty"`
	PanelID               int64              `json:"panel_id,omitempty"`
	PanelName             string             `json:"panel_name,omitempty"`
	DeviceID              int64              `json:"device_id,omitempty"`
	DeviceName            string             `json:"device_name,omitempty"`
	NewStatus             string             `json:"new_status,omitempty"`
	PrevStatus            string             `json:"prev_status,omitempty"`
	Quality               string             `json:"quality,omitempty"`
	QualityPrev           string             `json:"quality_prev,omitempty"`
	IsCritical            bool               `json:"isCritical,omitempty"`
	NotificationsMuted    bool               `json:"notifications_muted,omitempty"`
	MessageText           string             `json:"message,omitempty"`
	Timestamp             string             `json:"timestamp,omitempty"`
	ID                    int64              `json:"id,omitempty"`
	IP                    string             `json:"ip,omitempty"`
	TargetID              int64              `json:"target_id,omitempty"`
	Note                  *string            `json:"note,omitempty"`
	Hop                   string             `json:"hop,omitempty"`
	HopDevices            []CorrelatedDevice `json:"hop_devices,omitempty"`
	AffectedTargets       []CorrelatedTarget `json:"affected_targets,omitempty"`
	HostNetworkReason     string             `json:"host_network_reason,omitempty"`
	HostNetworkGatewayIP  string             `json:"host_network_gateway_ip,omitempty"`
	HostNetworkDomainName string             `json:"host_network_domain_name,omitempty"`
	AffectedDeviceCount   int                `json:"affected_device_count,omitempty"`
	TotalDeviceCount      int                `json:"total_device_count,omitempty"`
	// HostNetworkGatewayStatus/HostNetworkDomainStatus mirror new_status's
	// vocabulary (UP/FLICKERING/DOWN/UNKNOWN) — the gateway and domain
	// controller are monitored through the exact same sched.TargetState
	// state machine as any device (see internal/hostnet), so they get the
	// same status values.
	HostNetworkGatewayStatus string `json:"host_network_gateway_status,omitempty"`
	// HostNetworkDomainJoined/HostNetworkDomainChecked deliberately have no
	// `omitempty`: unlike the other fields on this shared envelope, false is
	// a meaningful, common value here (e.g. "not domain-joined") that must
	// never be silently dropped from the wire message the way omitempty
	// would drop it.
	HostNetworkDomainJoined  bool   `json:"host_network_domain_joined"`
	HostNetworkDomainChecked bool   `json:"host_network_domain_checked"`
	HostNetworkDomainStatus  string `json:"host_network_domain_status,omitempty"`
}

// CorrelatedTarget describes one target (IP) in a correlated_outage message
// that just transitioned from UP to DOWN/FLICKERING and shares its
// last-reachable-before-failure traceroute hop with other affected targets.
// A single IP can be monitored under several device names across dashboards,
// so Devices lists every alias.
type CorrelatedTarget struct {
	IP        string             `json:"ip"`
	NewStatus string             `json:"new_status,omitempty"`
	Devices   []CorrelatedDevice `json:"devices"`
}

// CorrelatedDevice names one device alias of a CorrelatedTarget.
type CorrelatedDevice struct {
	DeviceID      int64  `json:"device_id"`
	DeviceName    string `json:"device_name"`
	DashboardID   int64  `json:"dashboard_id,omitempty"`
	DashboardName string `json:"dashboard_name,omitempty"`
}

// clientMessage is the JSON envelope received from clients.
type clientMessage struct {
	Type        string `json:"type"`
	DashboardID int64  `json:"dashboard_id"`
}

type Client struct {
	hub           *Hub
	conn          *websocket.Conn
	send          chan []byte
	subscriptions map[int64]map[int64]bool // dashboardID → allowed panelIDs (nil = all panels)
	userID        int64
	role          string
	mu            sync.Mutex
	writeMu       sync.Mutex
	closeOnce     sync.Once
}

type Hub struct {
	clients      map[*Client]bool
	register     chan *Client
	unregister   chan *Client
	broadcast    chan *broadcastMsg
	store        hubStore
	ctx          context.Context
	done         chan struct{}
	doneOnce     sync.Once
	shutdownOnce sync.Once
	mu           sync.RWMutex
	running      atomic.Bool
	upgrader     websocket.Upgrader
}

type HealthStatus struct {
	Healthy     bool
	Running     bool
	ClientCount int
	Reason      string
}

type broadcastMsg struct {
	dashboardID int64 // 0 = send to all clients (global broadcast)
	panelID     int64 // 0 = no panel restriction; >0 = only clients with access to this panel
	data        []byte
}

// NewHub constructs a Hub. writeBufferSize/readBufferSize configure the
// upgrader (server.ws_write_buffer / server.ws_read_buffer); 0 falls back to
// gorilla's own defaults (4096 for both). writeBufferSize is only the
// *initial* per-connection buffer size handed to WriteBufferPool — with the
// pool, buffers are shared and returned after each write instead of held for
// the life of an idle connection (see the pool field below).
func NewHub(ctx context.Context, store hubStore, writeBufferSize, readBufferSize int) *Hub {
	if ctx == nil {
		ctx = context.Background()
	}

	return &Hub{
		clients:    make(map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan *broadcastMsg, 256),
		store:      store,
		ctx:        ctx,
		done:       make(chan struct{}),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  readBufferSize,
			WriteBufferSize: writeBufferSize,
			// mem-reduction-plan.md Step 5: without a pool, gorilla allocates
			// (and permanently holds) a WriteBufferSize buffer per connection
			// for its entire lifetime — the persistent-buffer RAM this step
			// removes. With a pool, a buffer is checked out only for the
			// duration of an active write and shared across connections.
			WriteBufferPool: &sync.Pool{},
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
}

func (h *Hub) Run() {
	h.running.Store(true)
	defer h.running.Store(false)
	for {
		select {
		case <-h.ctx.Done():
			h.Shutdown(context.Background())
			return

		case <-h.done:
			h.Shutdown(context.Background())
			return

		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			h.mu.Unlock()

		case client := <-h.unregister:
			h.disconnectClients(client)

		case msg := <-h.broadcast:
			h.mu.RLock()
			for client := range h.clients {
				if shouldSend(client, msg) {
					enqueueClientMessage(client, msg.data)
				}
			}
			h.mu.RUnlock()
		}
	}
}

func enqueueClientMessage(client *Client, data []byte) {
	select {
	case client.send <- data:
		return
	default:
	}

	select {
	case <-client.send:
		metrics.WebSocketDroppedMessagesTotal.WithLabelValues(wsDropReasonClientQueueFull).Inc()
	default:
		metrics.WebSocketDroppedMessagesTotal.WithLabelValues(wsDropReasonLatestMessage).Inc()
		return
	}

	select {
	case client.send <- data:
	default:
		metrics.WebSocketDroppedMessagesTotal.WithLabelValues(wsDropReasonLatestMessage).Inc()
	}
}

func (h *Hub) Health() HealthStatus {
	status := HealthStatus{
		Running: h.running.Load(),
	}

	h.mu.RLock()
	status.ClientCount = len(h.clients)
	h.mu.RUnlock()

	if !status.Running {
		status.Healthy = false
		status.Reason = "websocket hub not running"
		return status
	}
	if h.ctx.Err() != nil {
		status.Healthy = false
		status.Reason = h.ctx.Err().Error()
		return status
	}

	status.Healthy = true
	return status
}

func (h *Hub) closeDone() {
	h.doneOnce.Do(func() {
		close(h.done)
	})
}

func (h *Hub) Shutdown(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	h.shutdownOnce.Do(func() {
		h.closeDone()

		clients := h.takeClients()
		for _, client := range clients {
			if ctx.Err() != nil {
				break
			}
			client.writeCloseFrame(ctx)
		}
		for _, client := range clients {
			client.closeSend()
		}
	})
}

func (h *Hub) takeClients() []*Client {
	h.mu.Lock()
	defer h.mu.Unlock()

	clients := make([]*Client, 0, len(h.clients))
	for client := range h.clients {
		clients = append(clients, client)
		delete(h.clients, client)
	}
	return clients
}

func (h *Hub) disconnectClients(clients ...*Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, client := range clients {
		h.removeClientLocked(client)
	}
}

func (h *Hub) removeClientLocked(client *Client) {
	if _, ok := h.clients[client]; !ok {
		return
	}
	delete(h.clients, client)
	client.closeSend()
}

func (h *Hub) enqueueBroadcast(msg *broadcastMsg) {
	select {
	case <-h.done:
		return
	case h.broadcast <- msg:
	}
}

func shouldSend(c *Client, msg *broadcastMsg) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if msg.dashboardID == 0 {
		return true // global broadcast — no dashboard filter
	}
	allowedPanels, subscribed := c.subscriptions[msg.dashboardID]
	if !subscribed {
		return false
	}
	if allowedPanels == nil {
		return true // nil = full dashboard access (owner / admin / full share)
	}
	if msg.panelID == 0 {
		return false // panel-level client; message carries no panel ID to match against
	}
	return allowedPanels[msg.panelID]
}

func statusHebrew(s string) string {
	switch s {
	case domain.StatusUp:
		return "פעיל"
	case domain.StatusDown:
		return "לא פעיל"
	case domain.StatusFlickering:
		return "לא יציב"
	default:
		return s
	}
}

// BroadcastStateChange sends a device_status_change message to all clients
// subscribed to dashboards that contain devices pointing at the given target.
func (h *Hub) BroadcastStateChange(ctx context.Context, targetID int64, ip string, prevStatus, newStatus string, prevQuality, newQuality domain.QualityLevel, t time.Time) {
	if h.store == nil {
		return
	}
	if ctx == nil {
		ctx = h.ctx
	}

	select {
	case <-h.done:
		return
	default:
	}

	if !h.store.Available() {
		// No DB means no device/dashboard/panel names to resolve (they only
		// exist in Postgres) — send a leaner, target-only update to every
		// client instead of silently dropping it. dashboardID/panelID left
		// at zero, matching the existing "0 = send to all" convention.
		h.broadcastDegradedStateChange(targetID, ip, prevStatus, newStatus, prevQuality, newQuality, t)
		return
	}

	// Find all devices for this target to send per-device messages
	devices, err := h.store.DevicesForTarget(ctx, targetID)
	if err != nil {
		log.Printf("ws: failed to lookup devices for target %d: %v", targetID, err)
		return
	}

	for _, dev := range devices {
		msg := Message{
			Type:               "device_status_change",
			DashboardID:        dev.DashboardID,
			DashboardName:      dev.DashboardName,
			PanelID:            dev.PanelID,
			PanelName:          dev.PanelName,
			DeviceID:           dev.ID,
			DeviceName:         dev.Name,
			NewStatus:          newStatus,
			PrevStatus:         prevStatus,
			Quality:            string(domain.NormalizeQuality(newQuality)),
			QualityPrev:        string(domain.NormalizeQuality(prevQuality)),
			IP:                 ip,
			TargetID:           targetID,
			Timestamp:          t.Format(time.RFC3339),
			NotificationsMuted: dev.NotificationsMuted,
			IsCritical:         dev.IsCritical,
			Note:               dev.Note,
		}
		data, err := json.Marshal(msg)
		if err != nil {
			continue
		}
		h.enqueueBroadcast(&broadcastMsg{dashboardID: dev.DashboardID, panelID: dev.PanelID, data: data})

		// Also send alerts for critical devices (suppressed when notifications are muted):
		// - degradation (DOWN/FLICKERING)
		// - recovery (FLICKERING -> UP)
		// All of these are surfaced as critical popups per product expectation.
		if !dev.NotificationsMuted && dev.IsCritical && prevStatus != newStatus && (newStatus == domain.StatusDown || newStatus == domain.StatusFlickering || (prevStatus == domain.StatusFlickering && newStatus == domain.StatusUp)) {
			alertMsg := Message{
				Type:          "alert",
				DeviceID:      dev.ID,
				DeviceName:    dev.Name,
				DashboardID:   dev.DashboardID,
				DashboardName: dev.DashboardName,
				PanelID:       dev.PanelID,
				PanelName:     dev.PanelName,
				NewStatus:     newStatus,
				PrevStatus:    prevStatus,
				MessageText:   dev.Name + " שינה סטטוס מ-" + statusHebrew(prevStatus) + " ל-" + statusHebrew(newStatus),
				IsCritical:    true,
				Timestamp:     t.Format(time.RFC3339),
				IP:            ip,
				Note:          dev.Note,
			}
			alertData, err := json.Marshal(alertMsg)
			if err != nil {
				continue
			}
			h.enqueueBroadcast(&broadcastMsg{dashboardID: dev.DashboardID, panelID: dev.PanelID, data: alertData})
		}
	}
}

// broadcastDegradedStateChange sends a target_status_change message to every
// connected client (dashboardID/panelID left at zero — the existing "send to
// all" convention) when the store has no live DB connection to resolve
// device/dashboard/panel names from. Raw target ID/IP only; no device name,
// no per-dashboard alert popups (those need dev.IsCritical/NotificationsMuted,
// which are device-table data unavailable without a DB).
func (h *Hub) broadcastDegradedStateChange(targetID int64, ip, prevStatus, newStatus string, prevQuality, newQuality domain.QualityLevel, t time.Time) {
	msg := Message{
		Type:        "target_status_change",
		NewStatus:   newStatus,
		PrevStatus:  prevStatus,
		Quality:     string(domain.NormalizeQuality(newQuality)),
		QualityPrev: string(domain.NormalizeQuality(prevQuality)),
		IP:          ip,
		TargetID:    targetID,
		Timestamp:   t.Format(time.RFC3339),
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.enqueueBroadcast(&broadcastMsg{data: data})
}

// BroadcastCorrelatedOutage sends a global correlated_outage notification when
// two or more targets that just transitioned from UP to DOWN/FLICKERING share
// the same last-reachable-before-failure traceroute hop. It is not scoped to a
// dashboard since the affected devices may span several dashboards. hopDevices
// is empty unless the hop address itself belongs to a monitored target, in
// which case it lists every device alias monitoring that IP.
func (h *Hub) BroadcastCorrelatedOutage(hop string, hopDevices []CorrelatedDevice, targets []CorrelatedTarget, t time.Time) {
	select {
	case <-h.done:
		return
	default:
	}

	msg := Message{
		Type:            "correlated_outage",
		Hop:             hop,
		HopDevices:      hopDevices,
		AffectedTargets: targets,
		Timestamp:       t.Format(time.RFC3339),
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.enqueueBroadcast(&broadcastMsg{data: data})
}

// BroadcastHostNetworkStatus sends a global host_network_status notification
// — see internal/hostnet. Sent every monitor tick (not just on a Reason
// transition): the banner-driving Reason is hysteresis-debounced, but
// gatewayStatus/domainStatus power always-live per-check indicators that
// must reflect the latest tick, not just committed transitions. Not scoped
// to a dashboard: the monitoring host's own connectivity, or a genuine
// all-devices-down outage, is a system-wide fact, not a per-dashboard one.
func (h *Hub) BroadcastHostNetworkStatus(
	reason, gatewayIP, gatewayStatus string,
	domainJoined bool, domainName string, domainChecked bool, domainStatus string,
	affected, total int, t time.Time,
) {
	select {
	case <-h.done:
		return
	default:
	}

	msg := Message{
		Type:                     "host_network_status",
		HostNetworkReason:        reason,
		HostNetworkGatewayIP:     gatewayIP,
		HostNetworkGatewayStatus: gatewayStatus,
		HostNetworkDomainJoined:  domainJoined,
		HostNetworkDomainName:    domainName,
		HostNetworkDomainChecked: domainChecked,
		HostNetworkDomainStatus:  domainStatus,
		AffectedDeviceCount:      affected,
		TotalDeviceCount:         total,
		Timestamp:                t.Format(time.RFC3339),
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.enqueueBroadcast(&broadcastMsg{data: data})
}

// BroadcastPasswordResetRequest notifies all connected clients that a password reset was requested.
func (h *Hub) BroadcastPasswordResetRequest(username string) {
	msg := &Message{
		Type:        "password_reset_request",
		MessageText: username,
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.enqueueBroadcast(&broadcastMsg{data: data})
}

// BroadcastAlert sends an alert message to all connected clients.
func (h *Hub) BroadcastAlert(msg *Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	h.enqueueBroadcast(&broadcastMsg{data: data})
}

// ServeWS handles WebSocket upgrade and client lifecycle.
func ServeWS(hub *Hub, secret []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Authenticate via query param token (required)
		tokenStr := c.Query("token")
		if tokenStr == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
			return
		}
		claims, err := auth.ParseJWT(tokenStr, secret)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		userID := claims.UserID
		role := claims.Role

		conn, err := hub.upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			log.Printf("ws: upgrade failed: %v", err)
			return
		}

		client := &Client{
			hub:           hub,
			conn:          conn,
			send:          make(chan []byte, clientSendBufferSize),
			subscriptions: make(map[int64]map[int64]bool),
			userID:        userID,
			role:          role,
		}
		select {
		case <-hub.done:
			conn.Close()
			return
		case hub.register <- client:
		}

		go client.writePump()
		go client.readPump()
	}
}

func (c *Client) readPump() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("ws: recovered panic in readPump for user %d: %v", c.userID, r)
		}
		select {
		case <-c.hub.done:
		case c.hub.unregister <- c:
		}
		c.conn.Close()
	}()

	c.conn.SetReadLimit(65536)
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			break
		}

		var msg clientMessage
		if err := json.Unmarshal(message, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "subscribe":
			if msg.DashboardID <= 0 || c.hub.store == nil {
				continue
			}
			subCtx, cancel := context.WithTimeout(c.hub.ctx, 5*time.Second)
			ownerID, err := c.hub.store.GetDashboardOwner(subCtx, msg.DashboardID)
			cancel()
			if err != nil {
				continue
			}
			if ownerID != c.userID && c.role != "admin" {
				// Not the owner or admin — check share access (mirrors REST handler logic).
				shareCtx, shareCancel := context.WithTimeout(c.hub.ctx, 5*time.Second)
				accessLevel, allowedPanelIDs, shareErr := c.hub.store.GetUserDashboardAccessLevel(shareCtx, msg.DashboardID, c.userID)
				shareCancel()
				if shareErr != nil || accessLevel == "none" || accessLevel == "" {
					continue
				}
				if accessLevel == "panel" {
					panelSet := make(map[int64]bool, len(allowedPanelIDs))
					for _, pid := range allowedPanelIDs {
						panelSet[pid] = true
					}
					c.mu.Lock()
					c.subscriptions[msg.DashboardID] = panelSet
					c.mu.Unlock()
					continue
				}
				// "full" access — fall through to full (nil) subscription below
			}
			c.mu.Lock()
			c.subscriptions[msg.DashboardID] = nil // nil = full dashboard access
			c.mu.Unlock()
		case "unsubscribe":
			c.mu.Lock()
			delete(c.subscriptions, msg.DashboardID)
			c.mu.Unlock()
		}
	}
}

func (c *Client) closeSend() {
	c.closeOnce.Do(func() {
		close(c.send)
	})
}

func (c *Client) writeMessage(messageType int, payload []byte, deadline time.Time) error {
	if c.conn == nil {
		return nil
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	return c.conn.WriteMessage(messageType, payload)
}

func (c *Client) writeCloseFrame(ctx context.Context) {
	if c.conn == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	select {
	case <-ctx.Done():
		return
	default:
	}

	deadline := time.Now().Add(2 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok {
		deadline = ctxDeadline
	}
	payload := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "server shutting down")
	_ = c.writeMessage(websocket.CloseMessage, payload, deadline)
}

func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("ws: recovered panic in writePump for user %d: %v", c.userID, r)
		}
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case <-c.hub.done:
			c.writeCloseFrame(context.Background())
			return

		case message, ok := <-c.send:
			if !ok {
				c.writeCloseFrame(context.Background())
				return
			}
			if err := c.writeMessage(websocket.TextMessage, message, time.Now().Add(10*time.Second)); err != nil {
				return
			}

		case <-ticker.C:
			if err := c.writeMessage(websocket.PingMessage, nil, time.Now().Add(10*time.Second)); err != nil {
				return
			}
		}
	}
}
