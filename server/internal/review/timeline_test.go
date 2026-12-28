package review

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestFilterTimelineAndDualTimestamp(t *testing.T) {
	p1 := uuid.New()
	p2 := uuid.New()
	base := time.Date(2026, 12, 28, 2, 14, 10, 0, time.UTC)

	participants := map[uuid.UUID]db.Participant{
		p1: {Callsign: "F1", Org: "Fire"},
		p2: {Callsign: "G1", Org: "GasCo"},
	}

	events := []eventlog.Event{
		{
			Seq:        1,
			ID:         uuid.New(),
			Type:       "feature.created",
			ActorID:    &p1,
			OccurredAt: base,
			RecordedAt: base.Add(2 * time.Second),
			Body:       `{"featureId":"feat-p1","callsign":"P1"}`,
		},
		{
			Seq:        2,
			ID:         uuid.New(),
			Type:       "message.sent",
			ActorID:    &p2,
			OccurredAt: base,
			RecordedAt: base.Add(165 * time.Second), // sent offline, received later
			Body:       `{"text":"Shutting main valve","featureRefCallsign":"P1"}`,
		},
	}

	all := FilterTimeline(events, participants, TimelineFilter{})
	if len(all) != 2 {
		t.Fatalf("expected 2 events, got %d", len(all))
	}
	if all[0].DualTimestamp {
		t.Fatalf("expected 2s delay not to flag dualTimestamp")
	}
	if !all[1].DualTimestamp || all[1].DelaySeconds != 165 {
		t.Fatalf("expected 165s delay to flag dualTimestamp, got %+v", all[1])
	}

	byOrg := FilterTimeline(events, participants, TimelineFilter{Org: "gasco"})
	if len(byOrg) != 1 || byOrg[0].ActorCallsign != "G1" {
		t.Fatalf("org filter mismatch: %+v", byOrg)
	}

	byObj := FilterTimeline(events, participants, TimelineFilter{FeatureID: "P1"})
	if len(byObj) != 2 {
		t.Fatalf("object history filter expected 2 events for P1, got %d", len(byObj))
	}
}
