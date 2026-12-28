package realtime

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSubscriberLowBandwidthThrottlesEphemeralButNeverDurable(t *testing.T) {
	sub := newSubscriber(uuid.New(), 0, 8)
	sub.setNetProfile("low")

	t0 := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	frame := ServerFrame{T: "state", Kind: "telemetry", Key: "drone-1"}

	// First ephemeral frame is sent immediately; updates inside 5s window are throttled.
	sub.setEphemeralAt("telemetry:drone-1", frame, t0)
	sub.setEphemeralAt("telemetry:drone-1", frame, t0.Add(2*time.Second))
	sub.setEphemeralAt("telemetry:drone-1", frame, t0.Add(4*time.Second))
	if got := len(sub.drainEphemeral()); got != 1 {
		t.Fatalf("expected 1 frame after initial send, got %d", got)
	}
	sub.setEphemeralAt("telemetry:drone-1", frame, t0.Add(4500*time.Millisecond))
	if got := len(sub.drainEphemeral()); got != 0 {
		t.Fatalf("expected frame within 5s window to be throttled, got %d", got)
	}

	// After 5s, the next telemetry frame passes through (0.2 Hz).
	sub.setEphemeralAt("telemetry:drone-1", frame, t0.Add(5*time.Second))
	if got := len(sub.drainEphemeral()); got != 1 {
		t.Fatalf("expected frame at 5s to pass, got %d", got)
	}

	// Durable events (orders, alerts, status, zones, messages) are never shed.
	for i := int64(1); i <= 3; i++ {
		ok := sub.enqueueDurable(ServerFrame{
			T:     "event",
			Event: &EventPayload{Seq: i, ID: uuid.NewString(), Type: "message.sent"},
		})
		if !ok {
			t.Fatalf("durable event %d unexpectedly dropped in low mode", i)
		}
	}
	if len(sub.durable) != 3 {
		t.Fatalf("expected 3 durable events queued, got %d", len(sub.durable))
	}
}
