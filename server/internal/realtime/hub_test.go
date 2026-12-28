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
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestHubReplayResumeAudienceAndCloseCodes(t *testing.T) {
	incID := uuid.New()
	p1 := uuid.New()
	p2 := uuid.New()

	var mu sync.Mutex
	var store []eventlog.Event
	addEv := func(evType string, actor *uuid.UUID, aud []uuid.UUID, body string) eventlog.Event {
		mu.Lock()
		defer mu.Unlock()
		ev := eventlog.Event{
			IncidentID: incID,
			Seq:        int64(len(store) + 1),
			ID:         uuid.New(),
			Type:       evType,
			ActorID:    actor,
			Audience:   aud,
			OccurredAt: time.Now().UTC(),
			RecordedAt: time.Now().UTC(),
			Body:       body,
		}
		store = append(store, ev)
		return ev
	}

	// Pre-seed: 1 broadcast event, 1 direct event for p1 only.
	addEv("incident.started", &p1, nil, `{}`)
	addEv("message.sent", &p1, []uuid.UUID{p1}, `{"secret":true}`)

	hub := NewHub(HubOptions{
		ReadEvents: func(_ context.Context, _ uuid.UUID, afterSeq int64, _ int32) ([]eventlog.Event, error) {
			mu.Lock()
			defer mu.Unlock()
			var out []eventlog.Event
			for _, ev := range store {
				if ev.Seq > afterSeq {
					out = append(out, ev)
				}
			}
			return out, nil
		},
		DurableCap:     4,
		DisconnectIdle: 5 * time.Second,
	})
	defer hub.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pid := uuid.MustParse(r.URL.Query().Get("pid"))
		ctx := access.WithSession(r.Context(), access.Session{
			IncidentID:    incID,
			ParticipantID: pid,
			Role:          access.RoleResponder,
		})
		hub.ServeWS(w, r.WithContext(ctx))
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "?pid=" + p2.String()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.CloseNow()

	readServer := func() ServerFrame {
		t.Helper()
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read frame: %v", err)
		}
		var f ServerFrame
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return f
	}

	if f := readServer(); f.T != "welcome" || f.ParticipantID != p2.String() {
		t.Fatalf("expected welcome, got %+v", f)
	}

	helloBytes, _ := json.Marshal(ClientFrame{T: "hello", V: 1, LastSeq: 0})
	if err := conn.Write(ctx, websocket.MessageText, helloBytes); err != nil {
		t.Fatalf("write hello: %v", err)
	}

	// p2 must see seq 1 (broadcast), NOT seq 2 (direct to p1).
	if f := readServer(); f.T != "event" || f.Event == nil || f.Event.Seq != 1 {
		t.Fatalf("expected broadcast seq 1, got %+v", f)
	}

	// Append seq 3 broadcast and notify -> p2 receives seq 3 directly (gap from 1->3 is expected!).
	addEv("alert.raised", nil, nil, `{"msg":"smoke"}`)
	hub.Notify(incID)
	if f := readServer(); f.T != "event" || f.Event == nil || f.Event.Seq != 3 {
		t.Fatalf("expected broadcast seq 3, got %+v", f)
	}

	// Ping -> Pong.
	pingBytes, _ := json.Marshal(ClientFrame{T: "ping", T0: 12345})
	if err := conn.Write(ctx, websocket.MessageText, pingBytes); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	if f := readServer(); f.T != "pong" || f.T0 != 12345 || f.ServerTime == 0 {
		t.Fatalf("expected pong, got %+v", f)
	}

	// Close incident -> bye "closed" + close code 4001.
	hub.CloseIncident(incID)
	if f := readServer(); f.T != "bye" || f.Reason != "closed" {
		t.Fatalf("expected bye closed, got %+v", f)
	}
	_, _, err = conn.Read(ctx)
	if code := websocket.CloseStatus(err); code != CloseIncidentClosed {
		t.Fatalf("close code = %d, want %d", code, CloseIncidentClosed)
	}
}

func TestSlowConsumerClosesWith4008(t *testing.T) {
	sub := newSubscriber(uuid.New(), 0, 2)
	for i := int64(1); i <= 2; i++ {
		if !sub.enqueueDurable(ServerFrame{T: "event", Event: &EventPayload{Seq: i}}) {
			t.Fatalf("unexpected overflow at %d", i)
		}
	}
	if sub.enqueueDurable(ServerFrame{T: "event", Event: &EventPayload{Seq: 3}}) {
		t.Fatal("expected durable overflow to return false")
	}
	select {
	case cmd := <-sub.closeCh:
		if cmd.code != CloseSlowConsumer {
			t.Fatalf("close code = %d, want %d", cmd.code, CloseSlowConsumer)
		}
	default:
		t.Fatal("expected close command on overflow")
	}
}

func TestParsePositionValidation(t *testing.T) {
	lat, lon := 18.52, 73.85
	age := int64(250)
	acc := 8.5
	hdg := 90.0

	p, ok := parsePosition(ClientFrame{
		T: "position", Lat: &lat, Lon: &lon, AccuracyM: &acc, HeadingDeg: &hdg, FixAgeMs: &age, Source: "gps",
	})
	if !ok || p.Source != "gps" || p.FixAgeMs != 250 || p.AccuracyM == nil || p.HeadingDeg == nil {
		t.Fatalf("expected valid position, got %+v ok=%v", p, ok)
	}

	badLat := 91.0
	if _, ok := parsePosition(ClientFrame{T: "position", Lat: &badLat, Lon: &lon, FixAgeMs: &age, Source: "gps"}); ok {
		t.Fatal("expected out-of-range lat to fail")
	}
	if _, ok := parsePosition(ClientFrame{T: "position", Lat: &lat, Lon: &lon, FixAgeMs: &age, Source: "wifi"}); ok {
		t.Fatal("expected invalid source to fail")
	}
}
