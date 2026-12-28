package realtime

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestResumeAfterNetworkFaultNoLossOrDuplicates(t *testing.T) {
	incID := uuid.New()
	partID := uuid.New()

	events := []eventlog.Event{
		{ID: uuid.New(), IncidentID: incID, Seq: 1, Type: "message.sent"},
		{ID: uuid.New(), IncidentID: incID, Seq: 2, Type: "message.sent"},
		{ID: uuid.New(), IncidentID: incID, Seq: 3, Type: "message.sent"},
		{ID: uuid.New(), IncidentID: incID, Seq: 4, Type: "message.sent"},
	}

	hub := NewHub(HubOptions{
		ReadEvents: func(_ context.Context, _ uuid.UUID, afterSeq int64, _ int32) ([]eventlog.Event, error) {
			var out []eventlog.Event
			for _, ev := range events {
				if ev.Seq > afterSeq {
					out = append(out, ev)
				}
			}
			return out, nil
		},
	})
	defer hub.Close()

	d := hub.getOrCreateDispatcher(incID)

	// Simulate reconnect after seeing seq 1 before TCP reset/stall.
	sub := newSubscriber(partID, 1, 16)
	jr := joinReq{sub: sub, afterSeq: 1, done: make(chan struct{})}
	d.join <- jr
	<-jr.done

	close(sub.durable)
	var got []int64
	for frame := range sub.durable {
		if frame.Event != nil {
			got = append(got, frame.Event.Seq)
		}
	}
	if len(got) != 3 || got[0] != 2 || got[1] != 3 || got[2] != 4 {
		t.Fatalf("expected resumed seqs [2 3 4], got %v", got)
	}
}
