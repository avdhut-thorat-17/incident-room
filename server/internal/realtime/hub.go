package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/obs"
)

// EventReader loads durable events after a given sequence number.
type EventReader func(ctx context.Context, incidentID uuid.UUID, afterSeq int64, limit int32) ([]eventlog.Event, error)

// SnapshotLoader produces an optional snapshot payload for joining clients.
type SnapshotLoader func(ctx context.Context, incidentID, participantID uuid.UUID) (int64, json.RawMessage, error)

// Hooks allows other modules (presence, delivery cursors, positions) to observe socket lifecycle
// without realtime writing domain data directly (§3.2).
type Hooks struct {
	OnConnect    func(ctx context.Context, incidentID, participantID uuid.UUID)
	OnDisconnect func(ctx context.Context, incidentID, participantID uuid.UUID, reason string)
	OnCursor     func(ctx context.Context, incidentID, participantID uuid.UUID, seq int64)
	OnVisibility func(ctx context.Context, incidentID, participantID uuid.UUID, hidden bool)
	OnPosition   func(ctx context.Context, incidentID, participantID uuid.UUID, pos PositionInput)
}

// HubOptions configures a Hub.
type HubOptions struct {
	Logger         *slog.Logger
	ReadEvents     EventReader
	LoadSnapshot   SnapshotLoader
	Hooks          Hooks
	DurableCap     int
	DisconnectIdle time.Duration
}

// Hub manages one dispatcher goroutine per active incident.
type Hub struct {
	logger         *slog.Logger
	readEvents     EventReader
	loadSnapshot   SnapshotLoader
	hooks          Hooks
	durableCap     int
	disconnectIdle time.Duration

	mu          sync.Mutex
	dispatchers map[uuid.UUID]*dispatcher
	closed      bool
	wg          sync.WaitGroup

	connMu sync.Mutex
	conns  map[participantKey]*participantState
}

type participantKey struct {
	incidentID    uuid.UUID
	participantID uuid.UUID
}

type participantState struct {
	mu    sync.Mutex
	count int
	refs  int
}

func (h *Hub) acquireParticipant(k participantKey) *participantState {
	h.connMu.Lock()
	defer h.connMu.Unlock()
	ps, ok := h.conns[k]
	if !ok {
		ps = &participantState{}
		h.conns[k] = ps
	}
	ps.refs++
	return ps
}

func (h *Hub) releaseParticipant(k participantKey, ps *participantState) {
	h.connMu.Lock()
	ps.refs--
	if ps.refs == 0 && ps.count == 0 {
		delete(h.conns, k)
	}
	h.connMu.Unlock()
}

// markSocketConnected increments a participant's active socket count and invokes OnConnect
// only on the 0 -> 1 transition, serialized per participant against overlapping disconnects.
func (h *Hub) markSocketConnected(ctx context.Context, incidentID, participantID uuid.UUID) {
	k := participantKey{incidentID: incidentID, participantID: participantID}
	ps := h.acquireParticipant(k)
	ps.mu.Lock()
	ps.count++
	first := ps.count == 1
	if first && h.hooks.OnConnect != nil {
		h.hooks.OnConnect(ctx, incidentID, participantID)
	}
	ps.mu.Unlock()
	h.releaseParticipant(k, ps)
}

// markSocketDisconnected decrements a participant's active socket count and invokes OnDisconnect
// only when that participant's last socket closes (1 -> 0 transition), serialized per participant.
func (h *Hub) markSocketDisconnected(ctx context.Context, incidentID, participantID uuid.UUID, reason string) {
	k := participantKey{incidentID: incidentID, participantID: participantID}
	ps := h.acquireParticipant(k)
	ps.mu.Lock()
	if ps.count > 0 {
		ps.count--
	}
	last := ps.count == 0
	if last && h.hooks.OnDisconnect != nil {
		h.hooks.OnDisconnect(ctx, incidentID, participantID, reason)
	}
	ps.mu.Unlock()
	h.releaseParticipant(k, ps)
}

// NewHub constructs an in-memory realtime Hub.
func NewHub(opts HubOptions) *Hub {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	durableCap := opts.DurableCap
	if durableCap <= 0 {
		durableCap = DurableQueueCap
	}
	idle := opts.DisconnectIdle
	if idle <= 0 {
		idle = ServerDisconnectAfter
	}
	return &Hub{
		logger:         logger,
		readEvents:     opts.ReadEvents,
		loadSnapshot:   opts.LoadSnapshot,
		hooks:          opts.Hooks,
		durableCap:     durableCap,
		disconnectIdle: idle,
		dispatchers:    make(map[uuid.UUID]*dispatcher),
		conns:          make(map[participantKey]*participantState),
	}
}

// Close shuts down all active incident dispatchers gracefully.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	ds := make([]*dispatcher, 0, len(h.dispatchers))
	for id, d := range h.dispatchers {
		ds = append(ds, d)
		delete(h.dispatchers, id)
	}
	h.mu.Unlock()

	for _, d := range ds {
		close(d.stop)
	}
	h.wg.Wait()
}

// Notify asks the incident's dispatcher to read and broadcast new durable events.
func (h *Hub) Notify(incidentID uuid.UUID) {
	h.mu.Lock()
	d, ok := h.dispatchers[incidentID]
	h.mu.Unlock()
	if !ok {
		return
	}
	select {
	case d.notify <- struct{}{}:
	default:
	}
}

// PublishEphemeral pushes a latest-wins state update to all subscribers of an incident.
func (h *Hub) PublishEphemeral(incidentID uuid.UUID, st EphemeralState) {
	h.mu.Lock()
	d, ok := h.dispatchers[incidentID]
	h.mu.Unlock()
	if !ok {
		return
	}
	select {
	case d.ephemeral <- st:
	default:
		// Safe to drop ephemeral frame when dispatcher mailbox is momentarily full.
	}
}

// DisconnectParticipant sends bye and closes all active sockets for participantID.
func (h *Hub) DisconnectParticipant(incidentID, participantID uuid.UUID, reason string, code websocket.StatusCode) {
	h.mu.Lock()
	d, ok := h.dispatchers[incidentID]
	h.mu.Unlock()
	if !ok {
		return
	}
	select {
	case d.kick <- kickMsg{participantID: participantID, reason: reason, code: code}:
	case <-d.stop:
	}
}

// CloseIncident sends bye "closed" and closes every socket in the incident.
func (h *Hub) CloseIncident(incidentID uuid.UUID) {
	h.mu.Lock()
	d, ok := h.dispatchers[incidentID]
	h.mu.Unlock()
	if !ok {
		return
	}
	select {
	case d.closeAll <- struct{}{}:
	case <-d.stop:
	}
}

// OnlineParticipants returns participant IDs with at least one active socket in the incident.
func (h *Hub) OnlineParticipants(incidentID uuid.UUID) []uuid.UUID {
	h.mu.Lock()
	d, ok := h.dispatchers[incidentID]
	h.mu.Unlock()
	if !ok {
		return nil
	}
	reply := make(chan []uuid.UUID, 1)
	select {
	case d.onlineReq <- reply:
		return <-reply
	case <-d.stop:
		return nil
	}
}

func (h *Hub) getOrCreateDispatcher(incidentID uuid.UUID) *dispatcher {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	if d, ok := h.dispatchers[incidentID]; ok {
		return d
	}
	d := &dispatcher{
		hub:        h,
		incidentID: incidentID,
		subs:       make(map[*subscriber]struct{}),
		join:       make(chan joinReq),
		leave:      make(chan *subscriber, 64),
		notify:     make(chan struct{}, 1),
		ephemeral:  make(chan EphemeralState, 256),
		kick:       make(chan kickMsg, 16),
		closeAll:   make(chan struct{}, 1),
		onlineReq:  make(chan chan []uuid.UUID, 8),
		stop:       make(chan struct{}),
	}
	h.dispatchers[incidentID] = d
	h.wg.Add(1)
	go d.run()
	return d
}

type subscriber struct {
	participantID uuid.UUID
	lastSeq       int64
	durable       chan ServerFrame

	ephMu       sync.Mutex
	ephemeral   map[string]ServerFrame
	lastEphSent map[string]time.Time
	ephSignal   chan struct{}
	lowBW       atomic.Bool

	closeOnce sync.Once
	closeCh   chan closeCmd
}

type closeCmd struct {
	code   websocket.StatusCode
	reason string
	bye    string
}

func newSubscriber(participantID uuid.UUID, lastSeq int64, durableCap int) *subscriber {
	return &subscriber{
		participantID: participantID,
		lastSeq:       lastSeq,
		durable:       make(chan ServerFrame, durableCap),
		ephemeral:     make(map[string]ServerFrame),
		lastEphSent:   make(map[string]time.Time),
		ephSignal:     make(chan struct{}, 1),
		closeCh:       make(chan closeCmd, 1),
	}
}

// LowBandwidthMinInterval throttles ephemeral telemetry/position frames to 0.2 Hz in low mode (§6.8).
const LowBandwidthMinInterval = 5 * time.Second

func (s *subscriber) setNetProfile(mode string) {
	s.lowBW.Store(mode == "low")
}

func (s *subscriber) enqueueDurable(frame ServerFrame) bool {
	if frame.Event != nil {
		if frame.Event.Seq <= s.lastSeq {
			return true
		}
		s.lastSeq = frame.Event.Seq
	}
	select {
	case s.durable <- frame:
		return true
	default:
		// Never silently drop a durable event: close with 4008 so the client resumes (§6.3).
		obs.Default.SlowConsumerDisconnects.Add(1)
		s.requestClose(CloseSlowConsumer, "durable queue overflow", "")
		return false
	}
}

func (s *subscriber) setEphemeralAt(key string, frame ServerFrame, now time.Time) {
	s.ephMu.Lock()
	if s.lowBW.Load() && (frame.Kind == "telemetry" || frame.Kind == "position") {
		if last, ok := s.lastEphSent[key]; ok && now.Sub(last) < LowBandwidthMinInterval {
			s.ephMu.Unlock()
			return
		}
		s.lastEphSent[key] = now
	}
	s.ephemeral[key] = frame
	s.ephMu.Unlock()
	select {
	case s.ephSignal <- struct{}{}:
	default:
	}
}

func (s *subscriber) setEphemeral(key string, frame ServerFrame) {
	s.setEphemeralAt(key, frame, time.Now())
}

func (s *subscriber) drainEphemeral() []ServerFrame {
	s.ephMu.Lock()
	if len(s.ephemeral) == 0 {
		s.ephMu.Unlock()
		return nil
	}
	out := make([]ServerFrame, 0, len(s.ephemeral))
	for k, v := range s.ephemeral {
		out = append(out, v)
		delete(s.ephemeral, k)
	}
	s.ephMu.Unlock()
	return out
}

func (s *subscriber) requestClose(code websocket.StatusCode, reason, bye string) {
	s.closeOnce.Do(func() {
		s.closeCh <- closeCmd{code: code, reason: reason, bye: bye}
	})
}

type joinReq struct {
	sub      *subscriber
	afterSeq int64
	done     chan struct{}
}

type kickMsg struct {
	participantID uuid.UUID
	reason        string
	code          websocket.StatusCode
}

type dispatcher struct {
	hub        *Hub
	incidentID uuid.UUID
	subs       map[*subscriber]struct{}
	highSeq    int64

	join      chan joinReq
	leave     chan *subscriber
	notify    chan struct{}
	ephemeral chan EphemeralState
	kick      chan kickMsg
	closeAll  chan struct{}
	onlineReq chan chan []uuid.UUID
	stop      chan struct{}
}

func (d *dispatcher) run() {
	defer d.hub.wg.Done()
	for {
		select {
		case <-d.stop:
			for sub := range d.subs {
				sub.requestClose(websocket.StatusGoingAway, "server shutting down", "")
			}
			return

		case req := <-d.join:
			d.handleJoin(req)

		case sub := <-d.leave:
			delete(d.subs, sub)

		case <-d.notify:
			d.drainNewEvents()

		case st := <-d.ephemeral:
			frame := ServerFrame{
				T:     "state",
				Kind:  st.Kind,
				Key:   st.Key,
				AgeMs: st.AgeMs,
				Data:  st.Data,
			}
			key := st.mapKey()
			for sub := range d.subs {
				sub.setEphemeral(key, frame)
			}

		case km := <-d.kick:
			for sub := range d.subs {
				if sub.participantID == km.participantID {
					sub.requestClose(km.code, km.reason, km.reason)
					delete(d.subs, sub)
				}
			}

		case <-d.closeAll:
			for sub := range d.subs {
				sub.requestClose(CloseIncidentClosed, "incident closed", "closed")
				delete(d.subs, sub)
			}

		case reply := <-d.onlineReq:
			seen := make(map[uuid.UUID]struct{}, len(d.subs))
			out := make([]uuid.UUID, 0, len(d.subs))
			for sub := range d.subs {
				if _, ok := seen[sub.participantID]; !ok {
					seen[sub.participantID] = struct{}{}
					out = append(out, sub.participantID)
				}
			}
			reply <- out
		}
	}
}

func (d *dispatcher) handleJoin(req joinReq) {
	defer close(req.done)

	// Replay missed durable events serially inside the dispatcher before adding the subscriber.
	// This eliminates the snapshot-versus-stream race (§6.3).
	if d.hub.readEvents != nil {
		cursor := req.afterSeq
		for {
			evs, err := d.hub.readEvents(context.Background(), d.incidentID, cursor, 500)
			if err != nil {
				d.hub.logger.Error("replay events failed", "incident_id", d.incidentID.String(), "err", err)
				req.sub.requestClose(websocket.StatusInternalError, "replay failed", "")
				return
			}
			if len(evs) == 0 {
				break
			}
			for _, ev := range evs {
				cursor = ev.Seq
				if ev.Seq > d.highSeq {
					d.highSeq = ev.Seq
				}
				if eventlog.CanSee(ev, req.sub.participantID) {
					if !req.sub.enqueueDurable(ServerFrame{T: "event", Event: toEventPayload(ev)}) {
						return
					}
				}
			}
			if len(evs) < 500 {
				break
			}
		}
	}

	d.subs[req.sub] = struct{}{}
}

func (d *dispatcher) drainNewEvents() {
	if d.hub.readEvents == nil {
		return
	}
	for {
		evs, err := d.hub.readEvents(context.Background(), d.incidentID, d.highSeq, 500)
		if err != nil {
			d.hub.logger.Error("read new events failed", "incident_id", d.incidentID.String(), "err", err)
			return
		}
		if len(evs) == 0 {
			return
		}
		for _, ev := range evs {
			d.highSeq = ev.Seq
			frame := ServerFrame{T: "event", Event: toEventPayload(ev)}
			for sub := range d.subs {
				if eventlog.CanSee(ev, sub.participantID) {
					if !sub.enqueueDurable(frame) {
						delete(d.subs, sub)
					}
				}
			}
		}
		if len(evs) < 500 {
			return
		}
	}
}
