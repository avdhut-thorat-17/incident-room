package review

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestBuildReplayStateViewAsUsesCanSeeAndCursor(t *testing.T) {
	sender := uuid.New()
	recipient := uuid.New()
	bystander := uuid.New()
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	participants := map[uuid.UUID]db.Participant{
		sender:    {Callsign: "IC1", Org: "Fire"},
		recipient: {Callsign: "F1", Org: "Fire"},
		bystander: {Callsign: "O1", Org: "Utility"},
	}

	events := []eventlog.Event{
		{Seq: 1, ID: uuid.New(), Type: "incident.started", RecordedAt: t0, OccurredAt: t0, Body: `{}`},
		{Seq: 2, ID: uuid.New(), Type: "message.sent", ActorID: &sender, Audience: []uuid.UUID{recipient}, RecordedAt: t0.Add(10 * time.Second), OccurredAt: t0.Add(10 * time.Second), Body: `{"text":"private order"}`},
		{Seq: 3, ID: uuid.New(), Type: "message.sent", ActorID: &sender, RecordedAt: t0.Add(20 * time.Second), OccurredAt: t0.Add(20 * time.Second), Body: `{"text":"public update"}`},
	}

	cursors := []CursorSample{
		// Bystander was only synced up to seq 2 at t0+25s (and seq 2 is private anyway).
		{ParticipantID: bystander, UpToSeq: 2, At: t0.Add(15 * time.Second)},
		{ParticipantID: bystander, UpToSeq: 3, At: t0.Add(60 * time.Second)},
		// Recipient was synced up to seq 3 at t0+25s.
		{ParticipantID: recipient, UpToSeq: 3, At: t0.Add(25 * time.Second)},
	}

	at := t0.Add(30 * time.Second)

	asBystander := BuildReplayState(events, participants, cursors, nil, at, &bystander)
	if len(asBystander.Events) != 1 || asBystander.Events[0].Seq != 1 {
		t.Fatalf("bystander should only see seq 1 at t+30s, got %+v", asBystander.Events)
	}

	asRecipient := BuildReplayState(events, participants, cursors, nil, at, &recipient)
	if len(asRecipient.Events) != 3 {
		t.Fatalf("recipient should see all 3 events at t+30s, got %d", len(asRecipient.Events))
	}

	// Operator global replay (viewAs nil) sees everything recorded up to t+30s.
	global := BuildReplayState(events, participants, cursors, nil, at, nil)
	if len(global.Events) != 3 {
		t.Fatalf("global replay should see 3 events, got %d", len(global.Events))
	}
}
