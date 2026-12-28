package eventlog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
)

var (
	// ErrIncidentClosed is returned when appending to a closed incident.
	ErrIncidentClosed = errors.New("incident is closed")
	// ErrIncidentNotFound is returned when the incident ID does not exist.
	ErrIncidentNotFound = errors.New("incident not found")
)

// Event represents a single immutable entry in an incident's ordered event log.
type Event struct {
	IncidentID  uuid.UUID   `json:"incidentId"`
	Seq         int64       `json:"seq"`
	ID          uuid.UUID   `json:"id"`
	Type        string      `json:"type"`
	ActorID     *uuid.UUID  `json:"actorId,omitempty"`
	Audience    []uuid.UUID `json:"audience,omitempty"`
	OccurredAt  time.Time   `json:"occurredAt"`
	RecordedAt  time.Time   `json:"recordedAt"`
	ClientMsgID *string     `json:"clientMsgId,omitempty"`
	Body        string      `json:"body"`
	PrevHash    []byte      `json:"-"`
	Hash        []byte      `json:"-"`
}

// AppendParams describes a durable event to append within an existing transaction.
type AppendParams struct {
	IncidentID  uuid.UUID
	ID          uuid.UUID // optional; UUIDv7 generated if uuid.Nil
	Type        string
	ActorID     *uuid.UUID
	Audience    []uuid.UUID // nil = everyone; sorted and deduplicated before hashing
	OccurredAt  time.Time   // optional; defaults to RecordedAt
	RecordedAt  time.Time   // optional; defaults to time.Now().UTC()
	ClientMsgID *string
	Body        string // canonical JSON
}

// CanSee is the single visibility predicate used by dispatcher, snapshot, replay, and media download (§6.6).
// An event with nil Audience is visible to everyone in the incident.
// Direct/group events are visible only to the sender (ActorID) and members of Audience during live operation.
func CanSee(ev Event, participantID uuid.UUID) bool {
	if ev.Audience == nil {
		return true
	}
	if ev.ActorID != nil && *ev.ActorID == participantID {
		return true
	}
	return slices.Contains(ev.Audience, participantID)
}

// NormalizeAudience returns a sorted, deduplicated copy of audience.
// Preserves nil (meaning "everyone") distinctly from a non-nil empty slice.
func NormalizeAudience(aud []uuid.UUID) []uuid.UUID {
	if aud == nil {
		return nil
	}
	out := slices.Clone(aud)
	slices.SortFunc(out, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})
	return slices.Compact(out)
}

// CanonicalJSON re-encodes a JSON value deterministically (sorted object keys, compact).
func CanonicalJSON(v any) (string, error) {
	if s, ok := v.(string); ok {
		var parsed any
		if err := json.Unmarshal([]byte(s), &parsed); err != nil {
			return "", fmt.Errorf("parse body json: %w", err)
		}
		v = parsed
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal canonical json: %w", err)
	}
	return string(raw), nil
}

// ComputeHash calculates SHA256(prev_hash || length-prefixed canonical fields) per §6.2.
func ComputeHash(ev Event) []byte {
	h := sha256.New()
	writeBytes(h, ev.PrevHash)
	writeString(h, ev.IncidentID.String())

	var seqBuf [8]byte
	binary.BigEndian.PutUint64(seqBuf[:], uint64(ev.Seq))
	writeBytes(h, seqBuf[:])

	writeString(h, ev.ID.String())
	writeString(h, ev.Type)

	if ev.ActorID == nil {
		writeBytes(h, []byte{0})
	} else {
		writeBytes(h, []byte{1})
		writeString(h, ev.ActorID.String())
	}

	aud := NormalizeAudience(ev.Audience)
	var audLen [4]byte
	if aud == nil {
		binary.BigEndian.PutUint32(audLen[:], 0xFFFFFFFF)
		h.Write(audLen[:])
	} else {
		binary.BigEndian.PutUint32(audLen[:], uint32(len(aud)))
		h.Write(audLen[:])
		for _, id := range aud {
			writeString(h, id.String())
		}
	}

	writeString(h, ev.OccurredAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano))
	writeString(h, ev.RecordedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano))
	writeString(h, ev.Body)
	return h.Sum(nil)
}

func writeBytes(w interface{ Write([]byte) (int, error) }, b []byte) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(b)))
	_, _ = w.Write(n[:])
	_, _ = w.Write(b)
}

func writeString(w interface{ Write([]byte) (int, error) }, s string) {
	writeBytes(w, []byte(s))
}

// Append writes a single durable event inside tx, serialising per incident via the row lock on incidents.
// Returns (event, duplicate=true, nil) when a matching (incident_id, actor_id, client_msg_id) already exists.
func Append(ctx context.Context, tx pgx.Tx, p AppendParams) (Event, bool, error) {
	if p.Type == "" {
		return Event{}, false, errors.New("event type is required")
	}
	if p.Body == "" {
		p.Body = "{}"
	}
	canonicalBody, err := CanonicalJSON(p.Body)
	if err != nil {
		return Event{}, false, err
	}

	evID := p.ID
	if evID == uuid.Nil {
		evID, err = uuid.NewV7()
		if err != nil {
			return Event{}, false, fmt.Errorf("generate event uuidv7: %w", err)
		}
	}

	recordedAt := p.RecordedAt.UTC().Truncate(time.Microsecond)
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC().Truncate(time.Microsecond)
	}
	occurredAt := p.OccurredAt.UTC().Truncate(time.Microsecond)
	if occurredAt.IsZero() {
		occurredAt = recordedAt
	}

	var clientMsgID pgtype.Text
	if p.ClientMsgID != nil && *p.ClientMsgID != "" {
		clientMsgID = pgtype.Text{String: *p.ClientMsgID, Valid: true}
	}
	var actorPG pgtype.UUID
	if p.ActorID != nil {
		actorPG = pgtype.UUID{Bytes: *p.ActorID, Valid: true}
	}

	q := db.New(tx)
	incPG := pgtype.UUID{Bytes: p.IncidentID, Valid: true}

	// Serialise writers for this incident without bumping last_seq yet.
	locked, err := q.LockIncidentForAppend(ctx, incPG)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Event{}, false, ErrIncidentNotFound
		}
		return Event{}, false, fmt.Errorf("lock incident: %w", err)
	}
	if locked.Status == "closed" {
		return Event{}, false, ErrIncidentClosed
	}

	// Idempotency check under the incident row lock (race-free; never skips a seq).
	if actorPG.Valid && clientMsgID.Valid {
		existing, err := q.GetEventByClientMsgID(ctx, db.GetEventByClientMsgIDParams{
			IncidentID:  incPG,
			ActorID:     actorPG,
			ClientMsgID: clientMsgID,
		})
		if err == nil {
			return fromDBEvent(existing), true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Event{}, false, fmt.Errorf("check idempotency: %w", err)
		}
	}

	aud := NormalizeAudience(p.Audience)
	ev := Event{
		IncidentID:  p.IncidentID,
		Seq:         locked.LastSeq + 1,
		ID:          evID,
		Type:        p.Type,
		ActorID:     p.ActorID,
		Audience:    aud,
		OccurredAt:  occurredAt,
		RecordedAt:  recordedAt,
		ClientMsgID: p.ClientMsgID,
		Body:        canonicalBody,
		PrevHash:    bytes.Clone(locked.LastHash),
	}
	ev.Hash = ComputeHash(ev)

	var audPG []pgtype.UUID
	if aud != nil {
		audPG = make([]pgtype.UUID, len(aud))
		for i, id := range aud {
			audPG[i] = pgtype.UUID{Bytes: id, Valid: true}
		}
	}

	inserted, err := q.InsertEvent(ctx, db.InsertEventParams{
		IncidentID:  incPG,
		Seq:         ev.Seq,
		ID:          pgtype.UUID{Bytes: ev.ID, Valid: true},
		Type:        ev.Type,
		ActorID:     actorPG,
		Audience:    audPG,
		OccurredAt:  pgtype.Timestamptz{Time: ev.OccurredAt, Valid: true},
		RecordedAt:  pgtype.Timestamptz{Time: ev.RecordedAt, Valid: true},
		ClientMsgID: clientMsgID,
		Body:        ev.Body,
		PrevHash:    ev.PrevHash,
		Hash:        ev.Hash,
	})
	if err != nil {
		return Event{}, false, fmt.Errorf("insert event: %w", err)
	}

	if err := q.UpdateIncidentSequenceAndHash(ctx, db.UpdateIncidentSequenceAndHashParams{
		ID:       incPG,
		LastSeq:  ev.Seq,
		LastHash: ev.Hash,
	}); err != nil {
		return Event{}, false, fmt.Errorf("update incident head: %w", err)
	}

	return fromDBEvent(inserted), false, nil
}

// ListAfterSeq returns events with seq > afterSeq ordered by seq ascending.
func ListAfterSeq(ctx context.Context, q *db.Queries, incidentID uuid.UUID, afterSeq int64, limit int32) ([]Event, error) {
	rows, err := q.ListEventsAfterSeq(ctx, db.ListEventsAfterSeqParams{
		IncidentID: pgtype.UUID{Bytes: incidentID, Valid: true},
		Seq:        afterSeq,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Event, len(rows))
	for i, row := range rows {
		out[i] = fromDBEvent(row)
	}
	return out, nil
}

// VerifyResult reports the outcome of verifying an incident's hash chain.
type VerifyResult struct {
	Valid    bool   `json:"valid"`
	Count    int    `json:"count"`
	LastSeq  int64  `json:"lastSeq"`
	LastHash []byte `json:"lastHash"`
	Error    string `json:"error,omitempty"`
}

// Verify recomputes the full hash chain for incidentID and confirms it is gapless and untampered.
func Verify(ctx context.Context, q *db.Queries, incidentID uuid.UUID) (VerifyResult, error) {
	incPG := pgtype.UUID{Bytes: incidentID, Valid: true}
	inc, err := q.GetIncident(ctx, incPG)
	if err != nil {
		return VerifyResult{}, err
	}
	rows, err := q.ListAllEventsForIncident(ctx, incPG)
	if err != nil {
		return VerifyResult{}, err
	}

	prevHash := []byte{}
	var expectedSeq int64 = 1
	for _, row := range rows {
		ev := fromDBEvent(row)
		if ev.Seq != expectedSeq {
			return VerifyResult{
				Valid: false,
				Count: len(rows),
				Error: fmt.Sprintf("sequence gap: got %d, want %d", ev.Seq, expectedSeq),
			}, nil
		}
		if !bytes.Equal(ev.PrevHash, prevHash) {
			return VerifyResult{
				Valid: false,
				Count: len(rows),
				Error: fmt.Sprintf("prev_hash mismatch at seq %d", ev.Seq),
			}, nil
		}
		wantHash := ComputeHash(ev)
		if !bytes.Equal(ev.Hash, wantHash) {
			return VerifyResult{
				Valid: false,
				Count: len(rows),
				Error: fmt.Sprintf("hash mismatch at seq %d", ev.Seq),
			}, nil
		}
		prevHash = ev.Hash
		expectedSeq++
	}

	lastSeq := expectedSeq - 1
	if lastSeq != inc.LastSeq {
		return VerifyResult{
			Valid: false,
			Count: len(rows),
			Error: fmt.Sprintf("incident last_seq mismatch: table=%d events=%d", inc.LastSeq, lastSeq),
		}, nil
	}
	if !bytes.Equal(prevHash, inc.LastHash) {
		return VerifyResult{
			Valid: false,
			Count: len(rows),
			Error: "incident last_hash mismatch",
		}, nil
	}

	return VerifyResult{
		Valid:    true,
		Count:    len(rows),
		LastSeq:  lastSeq,
		LastHash: prevHash,
	}, nil
}

func fromDBEvent(row db.Event) Event {
	ev := Event{
		IncidentID: uuid.UUID(row.IncidentID.Bytes),
		Seq:        row.Seq,
		ID:         uuid.UUID(row.ID.Bytes),
		Type:       row.Type,
		OccurredAt: row.OccurredAt.Time.UTC(),
		RecordedAt: row.RecordedAt.Time.UTC(),
		Body:       row.Body,
		PrevHash:   bytes.Clone(row.PrevHash),
		Hash:       bytes.Clone(row.Hash),
	}
	if row.ActorID.Valid {
		id := uuid.UUID(row.ActorID.Bytes)
		ev.ActorID = &id
	}
	if row.Audience != nil {
		ev.Audience = make([]uuid.UUID, len(row.Audience))
		for i, a := range row.Audience {
			ev.Audience[i] = uuid.UUID(a.Bytes)
		}
	}
	if row.ClientMsgID.Valid {
		s := row.ClientMsgID.String
		ev.ClientMsgID = &s
	}
	return ev
}
