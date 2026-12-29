package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
)

func TestParticipantStaysConnectedUntilLastSocketCloses(t *testing.T) {
	incID := uuid.New()
	pid := uuid.New()

	var mu sync.Mutex
	connects := 0
	disconnects := 0
	online := false
	disconnectCh := make(chan struct{}, 4)
	connectCh := make(chan struct{}, 4)

	hub := NewHub(HubOptions{
		DisconnectIdle: 5 * time.Second,
		Hooks: Hooks{
			OnConnect: func(_ context.Context, _, p uuid.UUID) {
				if p != pid {
					return
				}
				mu.Lock()
				connects++
				online = true
				mu.Unlock()
				connectCh <- struct{}{}
			},
			OnDisconnect: func(_ context.Context, _, p uuid.UUID, _ string) {
				if p != pid {
					return
				}
				mu.Lock()
				disconnects++
				online = false
				mu.Unlock()
				disconnectCh <- struct{}{}
			},
		},
	})
	defer hub.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := access.WithSession(r.Context(), access.Session{
			IncidentID:    incID,
			ParticipantID: pid,
			Role:          access.RoleResponder,
		})
		hub.ServeWS(w, r.WithContext(ctx))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dialAndHello := func(expectConnectHook bool) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		// Read welcome.
		if _, _, err := c.Read(ctx); err != nil {
			t.Fatalf("read welcome: %v", err)
		}
		hello, _ := json.Marshal(ClientFrame{T: "hello", V: 1, LastSeq: 0})
		if err := c.Write(ctx, websocket.MessageText, hello); err != nil {
			t.Fatalf("write hello: %v", err)
		}
		if expectConnectHook {
			select {
			case <-connectCh:
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for connect hook")
			}
		}
		// Ping/pong guarantees the second socket's read loop (and markSocketConnected) completed.
		ping, _ := json.Marshal(ClientFrame{T: "ping", T0: time.Now().UnixMilli()})
		if err := c.Write(ctx, websocket.MessageText, ping); err != nil {
			t.Fatalf("write ping: %v", err)
		}
		if _, _, err := c.Read(ctx); err != nil {
			t.Fatalf("read pong: %v", err)
		}
		return c
	}

	// Open two sockets for the same participant (e.g. StrictMode, second tab, or overlapping reconnect).
	c1 := dialAndHello(true)
	c2 := dialAndHello(false)
	defer c2.CloseNow()

	// Close the first socket: participant must NOT be marked disconnected while c2 is still open.
	_ = c1.Close(websocket.StatusNormalClosure, "first closed")
	select {
	case <-disconnectCh:
		mu.Lock()
		dc := disconnects
		mu.Unlock()
		t.Fatalf("OnDisconnect fired while second socket was still open (disconnects=%d)", dc)
	case <-time.After(250 * time.Millisecond):
		// Good: still connected.
	}

	mu.Lock()
	stillOnline := online
	dcBefore := disconnects
	mu.Unlock()
	if !stillOnline || dcBefore != 0 {
		t.Fatalf("expected online=true disconnects=0 after closing 1 of 2 sockets, got online=%v disconnects=%d", stillOnline, dcBefore)
	}

	// Close the last socket: participant MUST now be marked disconnected exactly once.
	_ = c2.Close(websocket.StatusNormalClosure, "last closed")
	select {
	case <-disconnectCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnDisconnect once the last socket closed")
	}

	mu.Lock()
	finalOnline := online
	finalDisconnects := disconnects
	finalConnects := connects
	mu.Unlock()
	if finalOnline || finalDisconnects != 1 || finalConnects != 1 {
		t.Fatalf("expected connects=1 disconnects=1 online=false, got connects=%d disconnects=%d online=%v",
			finalConnects, finalDisconnects, finalOnline)
	}
}
