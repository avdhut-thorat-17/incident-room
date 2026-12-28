package realtime

import (
	"encoding/json"
	"time"

	"github.com/coder/websocket"

	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

const (
	// CloseIncidentClosed is sent when an incident closes (§6.3).
	CloseIncidentClosed websocket.StatusCode = 4001
	// CloseRemovedOrRevoked is sent when a participant is removed or session revoked (§6.3).
	CloseRemovedOrRevoked websocket.StatusCode = 4003
	// CloseSlowConsumer is sent when a subscriber's durable queue overflows (§6.3).
	CloseSlowConsumer websocket.StatusCode = 4008

	// DurableQueueCap is the bounded per-connection durable event buffer (§6.3).
	DurableQueueCap = 1024
	// ServerDisconnectAfter is the silence window before marking a participant disconnected (§6.3, §6.4).
	ServerDisconnectAfter = 12 * time.Second
)

// ClientFrame is the JSON envelope sent from client to server.
type ClientFrame struct {
	T          string          `json:"t"`
	V          int             `json:"v,omitempty"`
	LastSeq    int64           `json:"lastSeq,omitempty"`
	T0         int64           `json:"t0,omitempty"`
	Seq        int64           `json:"seq,omitempty"`
	EventIDs   []string        `json:"eventIds,omitempty"`
	Hidden     *bool           `json:"hidden,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	Lat        *float64        `json:"lat,omitempty"`
	Lon        *float64        `json:"lon,omitempty"`
	AccuracyM  *float64        `json:"accuracyM,omitempty"`
	HeadingDeg *float64        `json:"headingDeg,omitempty"`
	FixAgeMs   *int64          `json:"fixAgeMs,omitempty"`
	Source     string          `json:"source,omitempty"`
	Raw        json.RawMessage `json:"-"`
}

// PositionInput is a validated position update received on the ephemeral lane.
type PositionInput struct {
	Lat        float64
	Lon        float64
	AccuracyM  *float32
	HeadingDeg *float32
	FixAgeMs   int64
	Source     string
}

// ServerFrame is the JSON envelope sent from server to client.
type ServerFrame struct {
	T             string          `json:"t"`
	ServerTime    int64           `json:"serverTime,omitempty"`
	ParticipantID string          `json:"participantId,omitempty"`
	T0            int64           `json:"t0,omitempty"`
	Seq           int64           `json:"seq,omitempty"`
	State         json.RawMessage `json:"state,omitempty"`
	Event         *EventPayload   `json:"event,omitempty"`
	Kind          string          `json:"kind,omitempty"`
	Key           string          `json:"key,omitempty"`
	AgeMs         int64           `json:"ageMs,omitempty"`
	Data          json.RawMessage `json:"data,omitempty"`
	Reason        string          `json:"reason,omitempty"`
}

// EventPayload serialises an eventlog.Event on the durable WebSocket lane.
type EventPayload struct {
	Seq         int64    `json:"seq"`
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	ActorID     *string  `json:"actorId,omitempty"`
	Audience    []string `json:"audience,omitempty"`
	OccurredAt  string   `json:"occurredAt"`
	RecordedAt  string   `json:"recordedAt"`
	ClientMsgID *string  `json:"clientMsgId,omitempty"`
	Body        string   `json:"body"`
}

func toEventPayload(ev eventlog.Event) *EventPayload {
	var actor *string
	if ev.ActorID != nil {
		s := ev.ActorID.String()
		actor = &s
	}
	var aud []string
	if ev.Audience != nil {
		aud = make([]string, len(ev.Audience))
		for i, id := range ev.Audience {
			aud[i] = id.String()
		}
	}
	return &EventPayload{
		Seq:         ev.Seq,
		ID:          ev.ID.String(),
		Type:        ev.Type,
		ActorID:     actor,
		Audience:    aud,
		OccurredAt:  ev.OccurredAt.UTC().Format(time.RFC3339Nano),
		RecordedAt:  ev.RecordedAt.UTC().Format(time.RFC3339Nano),
		ClientMsgID: ev.ClientMsgID,
		Body:        ev.Body,
	}
}

// EphemeralState represents a single latest-wins value on the ephemeral lane.
type EphemeralState struct {
	Kind  string
	Key   string
	AgeMs int64
	Data  json.RawMessage
}

func (e EphemeralState) mapKey() string {
	return e.Kind + ":" + e.Key
}
