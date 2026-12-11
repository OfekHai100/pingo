package ws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	dto "github.com/prometheus/client_model/go"

	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

// TestNewHubConfiguresUpgraderBuffersAndPool verifies mem-reduction-plan.md
// Step 5's wiring: the upgrader is built from the passed buffer sizes (not
// hardcoded) and uses a WriteBufferPool so idle connections do not each hold
// a permanent write buffer.
func TestNewHubConfiguresUpgraderBuffersAndPool(t *testing.T) {
	t.Parallel()

	hub := NewHub(context.Background(), nil, 32768, 4096)
	if hub.upgrader.WriteBufferSize != 32768 {
		t.Errorf("upgrader.WriteBufferSize = %d, want 32768", hub.upgrader.WriteBufferSize)
	}
	if hub.upgrader.ReadBufferSize != 4096 {
		t.Errorf("upgrader.ReadBufferSize = %d, want 4096", hub.upgrader.ReadBufferSize)
	}
	if hub.upgrader.WriteBufferPool == nil {
		t.Error("upgrader.WriteBufferPool is nil, want a shared *sync.Pool so idle connections don't each hold a permanent write buffer")
	}
}

func TestEnqueueClientMessageDropsOldestWhenQueueFull(t *testing.T) {
	client := &Client{send: make(chan []byte, 1)}
	client.send <- []byte("old")

	before := websocketDroppedMessages(wsDropReasonClientQueueFull)
	enqueueClientMessage(client, []byte("new"))

	select {
	case got := <-client.send:
		if string(got) != "new" {
			t.Fatalf("queued message = %q, want newest message", got)
		}
	default:
		t.Fatal("expected newest message to be queued")
	}

	if got := websocketDroppedMessages(wsDropReasonClientQueueFull) - before; got != 1 {
		t.Fatalf("dropped message counter delta = %v, want 1", got)
	}
}

func TestHubBroadcastKeepsClientsWithFullSendBuffer(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub(ctx, nil, 0, 0)
	go hub.Run()

	slowClient := &Client{
		hub:           hub,
		send:          make(chan []byte, 1),
		subscriptions: make(map[int64]map[int64]bool),
	}
	slowClient.send <- []byte("old")
	fastClient := &Client{
		hub:           hub,
		send:          make(chan []byte, 1),
		subscriptions: make(map[int64]map[int64]bool),
	}

	hub.register <- slowClient
	hub.register <- fastClient
	waitForClientCount(t, hub, 2)

	payload := []byte(`{"type":"test"}`)
	hub.broadcast <- &broadcastMsg{data: payload}

	select {
	case got, ok := <-fastClient.send:
		if !ok {
			t.Fatal("fast client send channel closed unexpectedly")
		}
		if string(got) != string(payload) {
			t.Fatalf("fast client received %q, want %q", got, payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fast client message")
	}

	waitForClientCount(t, hub, 2)

	hub.mu.RLock()
	_, slowConnected := hub.clients[slowClient]
	_, fastConnected := hub.clients[fastClient]
	hub.mu.RUnlock()

	if !slowConnected {
		t.Fatal("slow client disconnected after full-buffer broadcast")
	}
	if !fastConnected {
		t.Fatal("fast client disconnected unexpectedly")
	}

	cancel()

	select {
	case <-hub.done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hub shutdown")
	}
}

func TestHubShutdownSendsCloseFrameToClients(t *testing.T) {
	t.Parallel()

	serverConnCh := make(chan *websocket.Conn, 1)
	localUpgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := localUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade failed: %v", err)
			return
		}
		serverConnCh <- conn
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer clientConn.Close()

	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for server websocket connection")
	}
	defer serverConn.Close()

	hub := NewHub(context.Background(), nil, 0, 0)
	client := &Client{
		hub:           hub,
		conn:          serverConn,
		send:          make(chan []byte, 1),
		subscriptions: make(map[int64]map[int64]bool),
	}
	hub.clients[client] = true

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	hub.Shutdown(shutdownCtx)

	clientConn.SetReadDeadline(time.Now().Add(time.Second))
	_, _, err = clientConn.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) {
		t.Fatalf("ReadMessage error = %v, want websocket close error", err)
	}
	if closeErr.Code != websocket.CloseNormalClosure {
		t.Fatalf("close code = %d, want %d", closeErr.Code, websocket.CloseNormalClosure)
	}

	hub.mu.RLock()
	_, stillRegistered := hub.clients[client]
	hub.mu.RUnlock()
	if stillRegistered {
		t.Fatal("client still registered after hub shutdown")
	}
}

// ── fakeStore ────────────────────────────────────────────────────────────────

type fakeStore struct {
	ownerID          int64
	ownerErr         error
	accessLevel      string
	panelIDs         []int64
	accessErr        error
	devicesForTarget []domain.Device
}

func (f *fakeStore) GetDashboardOwner(_ context.Context, _ int64) (int64, error) {
	return f.ownerID, f.ownerErr
}

func (f *fakeStore) GetUserDashboardAccessLevel(_ context.Context, _, _ int64) (string, []int64, error) {
	return f.accessLevel, f.panelIDs, f.accessErr
}

func (f *fakeStore) DevicesForTarget(_ context.Context, _ int64) ([]domain.Device, error) {
	return f.devicesForTarget, nil
}

func (f *fakeStore) Available() bool {
	return true
}

// subscribeClientForTest creates a WebSocket pair, builds a Client with the
// given userID/role, registers it directly with hub, starts readPump, and
// sends a subscribe message for dashID.  The caller must start hub.Run()
// before calling this helper.
func subscribeClientForTest(t *testing.T, hub *Hub, userID int64, role string, dashID int64) *Client {
	t.Helper()

	testUpgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	serverConnCh := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("ws upgrade: %v", err)
			return
		}
		serverConnCh <- conn
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { clientConn.Close() })

	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for server WebSocket conn")
	}

	client := &Client{
		hub:           hub,
		conn:          serverConn,
		send:          make(chan []byte, clientSendBufferSize),
		subscriptions: make(map[int64]map[int64]bool),
		userID:        userID,
		role:          role,
	}
	hub.mu.Lock()
	hub.clients[client] = true
	hub.mu.Unlock()

	go client.readPump()

	msg, _ := json.Marshal(clientMessage{Type: "subscribe", DashboardID: dashID})
	if err := clientConn.WriteMessage(websocket.TextMessage, msg); err != nil {
		t.Fatalf("send subscribe: %v", err)
	}

	return client
}

// ── TestSubscriptionAuthorization ────────────────────────────────────────────

func TestSubscriptionAuthorization(t *testing.T) {
	t.Parallel()

	const (
		ownerID  int64 = 1
		nonOwner int64 = 2
		dashID   int64 = 10
		panel1   int64 = 100
		panel2   int64 = 101
	)

	type shouldSendCheck struct {
		panelID int64
		want    bool
	}

	cases := []struct {
		name           string
		clientID       int64
		clientRole     string
		store          *fakeStore
		wantSubscribed bool
		checks         []shouldSendCheck
	}{
		{
			name:           "owner gets full access",
			clientID:       ownerID,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID},
			wantSubscribed: true,
			checks: []shouldSendCheck{
				{panelID: 0, want: true},
				{panelID: panel1, want: true},
				{panelID: panel2, want: true},
			},
		},
		{
			name:           "admin gets full access",
			clientID:       nonOwner,
			clientRole:     "admin",
			store:          &fakeStore{ownerID: ownerID},
			wantSubscribed: true,
			checks: []shouldSendCheck{
				{panelID: 0, want: true},
				{panelID: panel1, want: true},
				{panelID: panel2, want: true},
			},
		},
		{
			name:           "full dashboard share",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID, accessLevel: "full"},
			wantSubscribed: true,
			checks: []shouldSendCheck{
				{panelID: 0, want: true},
				{panelID: panel1, want: true},
				{panelID: panel2, want: true},
			},
		},
		{
			name:           "allowed panel share",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID, accessLevel: "panel", panelIDs: []int64{panel1}},
			wantSubscribed: true,
			checks: []shouldSendCheck{
				{panelID: panel1, want: true},
				{panelID: 0, want: false}, // panel-level client blocks messages with no panel ID
			},
		},
		{
			name:           "disallowed panel share",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID, accessLevel: "panel", panelIDs: []int64{panel1}},
			wantSubscribed: true,
			checks: []shouldSendCheck{
				{panelID: panel2, want: false}, // panel2 not in share
			},
		},
		{
			name:           "no share denied",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID, accessLevel: "none"},
			wantSubscribed: false,
		},
		{
			name:           "revoked share denied",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerID: ownerID, accessErr: errors.New("share revoked")},
			wantSubscribed: false,
		},
		{
			name:           "missing dashboard denied",
			clientID:       nonOwner,
			clientRole:     "user",
			store:          &fakeStore{ownerErr: errors.New("not found")},
			wantSubscribed: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			hub := NewHub(t.Context(), tc.store, 0, 0)
			go hub.Run()

			client := subscribeClientForTest(t, hub, tc.clientID, tc.clientRole, dashID)

			if tc.wantSubscribed {
				// Poll until the subscription map entry appears.
				deadline := time.Now().Add(2 * time.Second)
				for time.Now().Before(deadline) {
					client.mu.Lock()
					_, ok := client.subscriptions[dashID]
					client.mu.Unlock()
					if ok {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			} else {
				// Give readPump time to process and (correctly) not subscribe.
				time.Sleep(100 * time.Millisecond)
			}

			client.mu.Lock()
			panelMap, subscribed := client.subscriptions[dashID]
			client.mu.Unlock()

			if subscribed != tc.wantSubscribed {
				t.Fatalf("subscribed = %v, want %v (panelMap=%v)", subscribed, tc.wantSubscribed, panelMap)
			}
			if !subscribed {
				return
			}

			for _, chk := range tc.checks {
				got := shouldSend(client, &broadcastMsg{dashboardID: dashID, panelID: chk.panelID, data: []byte(`{}`)})
				if got != chk.want {
					t.Errorf("shouldSend(panelID=%d) = %v, want %v (panelMap=%v)", chk.panelID, got, chk.want, panelMap)
				}
			}
		})
	}
}

// ── TestBroadcastStateChangeFanoutMultiDashboard ─────────────────────────────
//
// Regression guard: one target is referenced by device aliases in two
// dashboards and three panels.  BroadcastStateChange must deliver exactly the
// correct alias to each subscribing client and must not leak device IDs from
// other dashboards or from panels excluded by a panel-level share.
//
// Fixture
//
//	Target 1  ──► device alpha  (dashA / panelA1)
//	          ──► device beta   (dashA / panelA2)
//	          ──► device gamma  (dashB / panelB1)
//
// Clients
//
//	clientFull    – full access to dashA   → sees alpha + beta
//	clientPanelA1 – panel share panelA1    → sees alpha only, not beta
//	clientB       – full access to dashB   → sees gamma only
func TestBroadcastStateChangeFanoutMultiDashboard(t *testing.T) {
	t.Parallel()

	const (
		targetID int64 = 1

		dashA int64 = 10
		dashB int64 = 20

		panelA1 int64 = 100
		panelA2 int64 = 101
		panelB1 int64 = 200

		devAlpha int64 = 1 // dashA / panelA1
		devBeta  int64 = 2 // dashA / panelA2
		devGamma int64 = 3 // dashB / panelB1
	)

	store := &fakeStore{
		devicesForTarget: []domain.Device{
			{ID: devAlpha, PanelID: panelA1, DashboardID: dashA, Name: "alpha"},
			{ID: devBeta, PanelID: panelA2, DashboardID: dashA, Name: "beta"},
			{ID: devGamma, PanelID: panelB1, DashboardID: dashB, Name: "gamma"},
		},
	}

	hub := NewHub(t.Context(), store, 0, 0)
	go hub.Run()

	// Full access to dashA (owner).
	clientFull := &Client{
		hub:           hub,
		send:          make(chan []byte, clientSendBufferSize),
		subscriptions: map[int64]map[int64]bool{dashA: nil},
	}
	// Panel-level share: dashA restricted to panelA1 only.
	clientPanelA1 := &Client{
		hub:           hub,
		send:          make(chan []byte, clientSendBufferSize),
		subscriptions: map[int64]map[int64]bool{dashA: {panelA1: true}},
	}
	// Full access to dashB.
	clientB := &Client{
		hub:           hub,
		send:          make(chan []byte, clientSendBufferSize),
		subscriptions: map[int64]map[int64]bool{dashB: nil},
	}

	hub.mu.Lock()
	hub.clients[clientFull] = true
	hub.clients[clientPanelA1] = true
	hub.clients[clientB] = true
	hub.mu.Unlock()

	hub.BroadcastStateChange(
		t.Context(),
		targetID, "10.0.0.1",
		domain.StatusUp, domain.StatusDown,
		domain.QualityGood, domain.QualityBad,
		time.Now(),
	)

	// ── positive assertions ───────────────────────────────────────────────────
	fullMsgs := collectMessages(t, "clientFull", clientFull.send, 2, 2*time.Second)
	panelMsgs := collectMessages(t, "clientPanelA1", clientPanelA1.send, 1, 2*time.Second)
	bMsgs := collectMessages(t, "clientB", clientB.send, 1, 2*time.Second)

	assertExactDeviceIDs(t, "clientFull", fullMsgs, devAlpha, devBeta)
	assertExactDeviceIDs(t, "clientPanelA1", panelMsgs, devAlpha)
	assertExactDeviceIDs(t, "clientB", bMsgs, devGamma)

	// ── negative assertions ───────────────────────────────────────────────────
	// clientFull must not receive gamma (dashB device).
	// clientPanelA1 must not receive beta (panelA2 excluded) or gamma (dashB).
	// clientB must not receive alpha or beta (dashA devices).
	assertNoPending(t, "clientFull must not see dashB device", clientFull.send)
	assertNoPending(t, "clientPanelA1 must not see panelA2 or dashB devices", clientPanelA1.send)
	assertNoPending(t, "clientB must not see dashA devices", clientB.send)
}

// collectMessages reads exactly wantCount messages from ch within timeout and
// returns them as decoded Message values.
func collectMessages(t *testing.T, label string, ch chan []byte, wantCount int, timeout time.Duration) []Message {
	t.Helper()
	msgs := make([]Message, 0, wantCount)
	deadline := time.Now().Add(timeout)
	for len(msgs) < wantCount {
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		select {
		case raw, ok := <-ch:
			if !ok {
				t.Fatalf("%s: channel closed before receiving all expected messages", label)
			}
			var m Message
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("%s: unmarshal: %v", label, err)
			}
			msgs = append(msgs, m)
		case <-time.After(rem):
		}
	}
	if len(msgs) != wantCount {
		t.Fatalf("%s: collected %d messages, want %d", label, len(msgs), wantCount)
	}
	return msgs
}

// assertExactDeviceIDs verifies that msgs contains exactly the given device IDs
// — no more, no fewer.
func assertExactDeviceIDs(t *testing.T, label string, msgs []Message, wantIDs ...int64) {
	t.Helper()
	want := make(map[int64]bool, len(wantIDs))
	for _, id := range wantIDs {
		want[id] = true
	}
	got := make(map[int64]bool, len(msgs))
	for _, m := range msgs {
		got[m.DeviceID] = true
	}
	for id := range want {
		if !got[id] {
			t.Errorf("%s: missing expected device_id %d; got %v", label, id, extractDeviceIDs(msgs))
		}
	}
	for id := range got {
		if !want[id] {
			t.Errorf("%s: received unexpected device_id %d (wrong dashboard or excluded panel); got %v",
				label, id, extractDeviceIDs(msgs))
		}
	}
}

// assertNoPending fails the test if any message is available on ch within 100 ms.
func assertNoPending(t *testing.T, label string, ch chan []byte) {
	t.Helper()
	select {
	case raw := <-ch:
		var m Message
		_ = json.Unmarshal(raw, &m)
		t.Errorf("%s: got unexpected device_id %d", label, m.DeviceID)
	case <-time.After(100 * time.Millisecond):
	}
}

func extractDeviceIDs(msgs []Message) []int64 {
	ids := make([]int64, len(msgs))
	for i, m := range msgs {
		ids[i] = m.DeviceID
	}
	return ids
}

func websocketDroppedMessages(reason string) float64 {
	metric := &dto.Metric{}
	_ = metrics.WebSocketDroppedMessagesTotal.WithLabelValues(reason).Write(metric)
	return metric.GetCounter().GetValue()
}

func waitForClientCount(t *testing.T, hub *Hub, want int) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hub.mu.RLock()
		got := len(hub.clients)
		hub.mu.RUnlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	hub.mu.RLock()
	got := len(hub.clients)
	hub.mu.RUnlock()
	t.Fatalf("client count = %d, want %d", got, want)
}
