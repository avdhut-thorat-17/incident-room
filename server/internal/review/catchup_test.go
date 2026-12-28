package review

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

func TestBuildCatchUpRespectsCanSeeAndLimitsLastKeyEvents(t *testing.T) {
	p1 := uuid.New()
	p2 := uuid.New()
	lateJoiner := uuid.New()
	t0 := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

	inc := db.Incident{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Title:     "Tank fire",
		Status:    "active",
		StartedAt: pgtype.Timestamptz{Time: t0, Valid: true},
	}

	pRows := []db.Participant{
		{ID: pgtype.UUID{Bytes: p1, Valid: true}, Callsign: "IC1", DisplayName: "Asha", Org: "Fire", Role: "owner"},
		{ID: pgtype.UUID{Bytes: lateJoiner, Valid: true}, Callsign: "H1", DisplayName: "Ravi", Org: "Hazmat", Role: "responder"},
	}

	events := []eventlog.Event{
		// Private order not visible to lateJoiner
		{Seq: 1, ID: uuid.New(), Type: "message.sent", ActorID: &p1, Audience: []uuid.UUID{p2}, OccurredAt: t0, RecordedAt: t0, Body: `{"priority":"order","text":"secret"}`},
		// Broadcast order visible to lateJoiner
		{Seq: 2, ID: uuid.New(), Type: "message.sent", ActorID: &p1, OccurredAt: t0, RecordedAt: t0, Body: `{"priority":"order","text":"hold north"}`},
	}
	for i := 3; i <= 15; i++ {
		events = append(events, eventlog.Event{
			Seq: int64(i), ID: uuid.New(), Type: "feature.created", ActorID: &p1,
			OccurredAt: t0.Add(time.Duration(i) * time.Second), RecordedAt: t0.Add(time.Duration(i) * time.Second),
			Body: `{"callsign":"Z1"}`,
		})
	}

	summary := BuildCatchUp(inc, t0.Add(300*time.Second), lateJoiner, events, pRows, nil, []db.ListRequestsByIncidentRow{
		{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, Kind: "look_here", Status: "open"},
		{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, Kind: "stay_on_me", Status: "done"},
	})

	if summary.DurationSeconds != 300 {
		t.Fatalf("expected 300s duration, got %d", summary.DurationSeconds)
	}
	if len(summary.OpenOrders) != 1 {
		t.Fatalf("expected 1 visible open order, got %d", len(summary.OpenOrders))
	}
	if len(summary.LastKeyEvents) != 10 {
		t.Fatalf("expected last 10 key events, got %d", len(summary.LastKeyEvents))
	}
	if len(summary.OpenRequests) != 1 {
		t.Fatalf("expected 1 open request, got %d", len(summary.OpenRequests))
	}
}
