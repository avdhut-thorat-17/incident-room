package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/obs"
)

// ServeWS upgrades GET /api/v1/incidents/{incidentId}/ws for an authenticated session.
// Origin validation is expected via the upstream OriginChecker middleware.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Origin already verified by access.OriginChecker middleware.
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	conn.SetReadLimit(16 * 1024)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Step 1: send welcome immediately.
	if err := writeFrame(ctx, conn, ServerFrame{
		T:             "welcome",
		ServerTime:    time.Now().UTC().UnixMilli(),
		ParticipantID: sess.ParticipantID.String(),
	}); err != nil {
		return
	}

	// Step 2: expect hello {v, lastSeq} as the first client frame (10s timeout).
	helloCtx, helloCancel := context.WithTimeout(ctx, 10*time.Second)
	var hello ClientFrame
	err = readFrame(helloCtx, conn, &hello)
	helloCancel()
	if err != nil || hello.T != "hello" {
		_ = conn.Close(websocket.StatusPolicyViolation, "expected hello frame")
		return
	}

	d := h.getOrCreateDispatcher(sess.IncidentID)
	if d == nil {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}

	// Optional initial snapshot when starting fresh (lastSeq == 0).
	afterSeq := hello.LastSeq
	if afterSeq == 0 && h.loadSnapshot != nil {
		snapSeq, snapState, snapErr := h.loadSnapshot(ctx, sess.IncidentID, sess.ParticipantID)
		if snapErr == nil {
			afterSeq = snapSeq
			_ = writeFrame(ctx, conn, ServerFrame{
				T:     "snapshot",
				Seq:   snapSeq,
				State: snapState,
			})
		}
	}

	sub := newSubscriber(sess.ParticipantID, afterSeq, h.durableCap)
	jr := joinReq{sub: sub, afterSeq: afterSeq, done: make(chan struct{})}
	select {
	case d.join <- jr:
	case <-d.stop:
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	case <-ctx.Done():
		return
	}
	<-jr.done

	obs.Default.OpenSockets.Add(1)
	defer func() {
		obs.Default.OpenSockets.Add(-1)
		select {
		case d.leave <- sub:
		case <-d.stop:
		}
		if h.hooks.OnDisconnect != nil {
			h.hooks.OnDisconnect(context.Background(), sess.IncidentID, sess.ParticipantID, "connection_lost")
		}
	}()

	if h.hooks.OnConnect != nil {
		h.hooks.OnConnect(ctx, sess.IncidentID, sess.ParticipantID)
	}

	writeErr := make(chan error, 1)
	go func() {
		writeErr <- h.writeLoop(ctx, conn, sub)
	}()

	// Read loop enforces server-side liveness timeout (§6.3).
	for {
		readCtx, readCancel := context.WithTimeout(ctx, h.disconnectIdle)
		var frame ClientFrame
		err := readFrame(readCtx, conn, &frame)
		readCancel()
		if err != nil {
			cancel()
			<-writeErr
			return
		}

		switch frame.T {
		case "ping":
			_ = sub.enqueueDurable(ServerFrame{
				T:          "pong",
				T0:         frame.T0,
				ServerTime: time.Now().UTC().UnixMilli(),
			})
		case "cursor":
			if h.hooks.OnCursor != nil && frame.Seq > 0 {
				h.hooks.OnCursor(ctx, sess.IncidentID, sess.ParticipantID, frame.Seq)
			}
		case "visibility":
			if h.hooks.OnVisibility != nil && frame.Hidden != nil {
				h.hooks.OnVisibility(ctx, sess.IncidentID, sess.ParticipantID, *frame.Hidden)
			}
		case "position":
			if h.hooks.OnPosition != nil {
				if pos, ok := parsePosition(frame); ok {
					h.hooks.OnPosition(ctx, sess.IncidentID, sess.ParticipantID, pos)
				}
			}
		case "netprofile":
			sub.setNetProfile(frame.Mode)
		}
	}
}

func parsePosition(frame ClientFrame) (PositionInput, bool) {
	if frame.Lat == nil || frame.Lon == nil || frame.FixAgeMs == nil {
		return PositionInput{}, false
	}
	lat, lon := *frame.Lat, *frame.Lon
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return PositionInput{}, false
	}
	source := frame.Source
	if source != "gps" && source != "manual" {
		return PositionInput{}, false
	}
	age := *frame.FixAgeMs
	if age < 0 {
		age = 0
	}
	if age > 24*60*60*1000 {
		age = 24 * 60 * 60 * 1000
	}
	out := PositionInput{
		Lat:      lat,
		Lon:      lon,
		FixAgeMs: age,
		Source:   source,
	}
	if frame.AccuracyM != nil && *frame.AccuracyM >= 0 {
		v := float32(*frame.AccuracyM)
		out.AccuracyM = &v
	}
	if frame.HeadingDeg != nil && *frame.HeadingDeg >= 0 && *frame.HeadingDeg <= 360 {
		v := float32(*frame.HeadingDeg)
		out.HeadingDeg = &v
	}
	return out, true
}

func (h *Hub) writeLoop(ctx context.Context, conn *websocket.Conn, sub *subscriber) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()

		case cmd := <-sub.closeCh:
			if cmd.bye != "" {
				_ = writeFrame(context.Background(), conn, ServerFrame{T: "bye", Reason: cmd.bye})
			}
			_ = conn.Close(cmd.code, cmd.reason)
			return nil

		case frame := <-sub.durable:
			if err := writeFrame(ctx, conn, frame); err != nil {
				return err
			}

		case <-sub.ephSignal:
			for _, frame := range sub.drainEphemeral() {
				if err := writeFrame(ctx, conn, frame); err != nil {
					return err
				}
			}
		}
	}
}

func readFrame(ctx context.Context, conn *websocket.Conn, out *ClientFrame) error {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return err
	}
	out.Raw = data
	return nil
}

func writeFrame(ctx context.Context, conn *websocket.Conn, frame ServerFrame) error {
	wCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return conn.Write(wCtx, websocket.MessageText, data)
}
