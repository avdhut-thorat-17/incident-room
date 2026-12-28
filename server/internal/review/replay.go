package review

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// CursorSample represents a participant delivery cursor at a point in time.
type CursorSample struct {
	ParticipantID uuid.UUID
	UpToSeq       int64
	At            time.Time
}

// ReplayState is the reconstructed state at timestamp At (optionally filtered to ViewAs).
type ReplayState struct {
	At              time.Time       `json:"at"`
	ViewAs          string          `json:"viewAs,omitempty"`
	CursorUpToSeq   *int64          `json:"cursorUpToSeq,omitempty"`
	Events          []TimelineEvent `json:"events"`
	PositionsAtTime []PositionPoint `json:"positions"`
}

// PositionPoint is a participant's latest recorded position at or before replay time.
type PositionPoint struct {
	ParticipantID string    `json:"participantId"`
	Lat           float64   `json:"lat"`
	Lon           float64   `json:"lon"`
	ObservedAt    time.Time `json:"observedAt"`
	Source        string    `json:"source"`
	AccuracyM     *float32  `json:"accuracyM,omitempty"`
	HeadingDeg    *float32  `json:"headingDeg,omitempty"`
}

// BuildReplayState applies §6.15 replay rules using the single eventlog.CanSee predicate.
// When viewAs is non-nil, only events passing CanSee AND with seq <= participant's cursor at/before `at` are included.
func BuildReplayState(
	events []eventlog.Event,
	participants map[uuid.UUID]db.Participant,
	cursors []CursorSample,
	positions []PositionPoint,
	at time.Time,
	viewAs *uuid.UUID,
) ReplayState {
	var cursorLimit *int64
	filtered := make([]eventlog.Event, 0, len(events))

	if viewAs != nil {
		var maxSeq int64
		for _, c := range cursors {
			if c.ParticipantID == *viewAs && !c.At.After(at) && c.UpToSeq > maxSeq {
				maxSeq = c.UpToSeq
			}
		}
		cursorLimit = &maxSeq
	}

	for _, ev := range events {
		if ev.RecordedAt.After(at) {
			continue
		}
		if viewAs != nil {
			if !eventlog.CanSee(ev, *viewAs) {
				continue
			}
			if cursorLimit != nil && ev.Seq > *cursorLimit {
				continue
			}
		}
		filtered = append(filtered, ev)
	}

	state := ReplayState{
		At:              at.UTC(),
		CursorUpToSeq:   cursorLimit,
		Events:          FilterTimeline(filtered, participants, TimelineFilter{}),
		PositionsAtTime: positions,
	}
	if viewAs != nil {
		state.ViewAs = viewAs.String()
	}
	return state
}

// Replay handles GET /api/v1/incidents/{incidentId}/review/replay?at=<RFC3339>&viewAs=<participantId> (operator key, closed only).
func (h *Handler) Replay(w http.ResponseWriter, r *http.Request) {
	inc, incID, ok := h.loadClosedIncident(r.Context(), w, r)
	if !ok {
		return
	}

	at := inc.StartedAt.Time.UTC()
	if inc.EndedAt.Valid {
		at = inc.EndedAt.Time.UTC()
	}
	if rawAt := strings.TrimSpace(r.URL.Query().Get("at")); rawAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, rawAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "at must be a valid RFC3339 timestamp.")
			return
		}
		at = parsed.UTC()
	}

	var viewAs *uuid.UUID
	if rawViewAs := strings.TrimSpace(r.URL.Query().Get("viewAs")); rawViewAs != "" {
		parsed, err := uuid.Parse(rawViewAs)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "viewAs must be a valid participant UUID.")
			return
		}
		viewAs = &parsed
	}

	q := db.New(h.pool)
	incPG := access.ToPGUUID(incID)

	evs, err := eventlog.ListAfterSeq(r.Context(), q, incID, 0, 5000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load events.")
		return
	}
	pRows, err := q.ListParticipantsByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load participants.")
		return
	}
	pMap := make(map[uuid.UUID]db.Participant, len(pRows))
	for _, p := range pRows {
		pMap[uuid.UUID(p.ID.Bytes)] = p
	}

	cRows, err := q.ListDeliveryCursorsByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load delivery cursors.")
		return
	}
	cursors := make([]CursorSample, len(cRows))
	for i, c := range cRows {
		cursors[i] = CursorSample{
			ParticipantID: uuid.UUID(c.ParticipantID.Bytes),
			UpToSeq:       c.UpToSeq,
			At:            c.At.Time.UTC(),
		}
	}

	posRows, err := q.LatestPositionsAtTime(r.Context(), db.LatestPositionsAtTimeParams{
		IncidentID: incPG,
		ObservedAt: toPGTimestamptz(at),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load positions.")
		return
	}
	positions := make([]PositionPoint, len(posRows))
	for i, pos := range posRows {
		pt := PositionPoint{
			ParticipantID: uuid.UUID(pos.ParticipantID.Bytes).String(),
			Lat:           pos.Lat,
			Lon:           pos.Lon,
			ObservedAt:    pos.ObservedAt.Time.UTC(),
			Source:        pos.Source,
		}
		if pos.AccuracyM.Valid {
			v := pos.AccuracyM.Float32
			pt.AccuracyM = &v
		}
		if pos.HeadingDeg.Valid {
			v := pos.HeadingDeg.Float32
			pt.HeadingDeg = &v
		}
		positions[i] = pt
	}

	state := BuildReplayState(evs, pMap, cursors, positions, at, viewAs)
	writeJSON(w, http.StatusOK, state)
}
