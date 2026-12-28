package eventlog

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCanSee(t *testing.T) {
	actor := uuid.New()
	recipient := uuid.New()
	outsider := uuid.New()

	broadcast := Event{ActorID: &actor, Audience: nil}
	if !CanSee(broadcast, outsider) {
		t.Fatal("broadcast event (nil audience) should be visible to everyone")
	}

	direct := Event{ActorID: &actor, Audience: []uuid.UUID{recipient}}
	if !CanSee(direct, actor) {
		t.Fatal("sender must see their own direct event")
	}
	if !CanSee(direct, recipient) {
		t.Fatal("recipient must see direct event")
	}
	if CanSee(direct, outsider) {
		t.Fatal("outsider must not see direct event")
	}
}

func TestComputeHashDeterministicAndSensitive(t *testing.T) {
	incID := uuid.MustParse("01950000-0000-7000-8000-000000000001")
	evID := uuid.MustParse("01950000-0000-7000-8000-000000000002")
	u1 := uuid.MustParse("01950000-0000-7000-8000-000000000010")
	u2 := uuid.MustParse("01950000-0000-7000-8000-000000000020")
	ts := time.Date(2026, 12, 28, 12, 0, 0, 123456000, time.UTC)

	ev1 := Event{
		IncidentID: incID,
		Seq:        1,
		ID:         evID,
		Type:       "message.sent",
		ActorID:    &u1,
		Audience:   []uuid.UUID{u2, u1},
		OccurredAt: ts,
		RecordedAt: ts,
		Body:       `{"text":"hi"}`,
		PrevHash:   []byte{},
	}
	ev2 := ev1
	ev2.Audience = []uuid.UUID{u1, u2} // different order -> identical hash

	h1 := ComputeHash(ev1)
	h2 := ComputeHash(ev2)
	if !bytes.Equal(h1, h2) {
		t.Fatal("hash must be independent of input audience order")
	}

	ev3 := ev1
	ev3.Body = `{"text":"tampered"}`
	if bytes.Equal(h1, ComputeHash(ev3)) {
		t.Fatal("hash must change when body changes")
	}

	ev4 := ev1
	ev4.Audience = nil
	ev5 := ev1
	ev5.Audience = []uuid.UUID{}
	if bytes.Equal(ComputeHash(ev4), ComputeHash(ev5)) {
		t.Fatal("nil audience (everyone) and empty audience must hash differently")
	}
}
