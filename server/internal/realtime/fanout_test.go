package realtime

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestFanOut100SubscribersUnder500ms(t *testing.T) {
	incID := uuid.New()
	const numSubs = 100
	var published atomic.Bool

	hub := NewHub(HubOptions{
		ReadEvents: func(_ context.Context, _ uuid.UUID, afterSeq int64, _ int32) ([]eventlog.Event, error) {
			if !published.Load() || afterSeq >= 2 {
				return nil, nil
			}
			return []eventlog.Event{{
				ID:         uuid.New(),
				IncidentID: incID,
				Seq:        2,
				Type:       "message.sent",
				RecordedAt: time.Now().UTC(),
				Body:       `{"text":"urgent order"}`,
			}}, nil
		},
	})
	defer hub.Close()

	d := hub.getOrCreateDispatcher(incID)
	subs := make([]*subscriber, numSubs)
	for i := range numSubs {
		sub := newSubscriber(uuid.New(), 1, 16)
		subs[i] = sub
		jr := joinReq{sub: sub, afterSeq: 1, done: make(chan struct{})}
		d.join <- jr
		<-jr.done
	}

	published.Store(true)
	start := time.Now()
	hub.Notify(incID)
	for i, sub := range subs {
		select {
		case frame := <-sub.durable:
			if frame.Event == nil || frame.Event.Seq != 2 {
				t.Fatalf("sub %d received wrong frame: %+v", i, frame)
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("sub %d did not receive event within 500ms", i)
		}
	}
	elapsed := time.Since(start)
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("100-subscriber fan-out exceeded 500ms target: %v", elapsed)
	}
	t.Logf("100-subscriber in-process fan-out completed in %v", elapsed)
}
