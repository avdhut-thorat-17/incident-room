package review

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// CatchUpSummary is the rule-based (no LLM) summary shown to late joiners (§6.15).
type CatchUpSummary struct {
	IncidentID      string                   `json:"incidentId"`
	Title           string                   `json:"title"`
	Status          string                   `json:"status"`
	StartedAt       time.Time                `json:"startedAt"`
	DurationSeconds int64                    `json:"durationSeconds"`
	ActiveFeatures  []map[string]any         `json:"activeFeatures"`
	OpenOrders      []TimelineEvent          `json:"openOrders"`
	OpenRequests    []map[string]any         `json:"openRequests"`
	LastKeyEvents   []TimelineEvent          `json:"lastKeyEvents"`
	Participants    []map[string]any         `json:"participants"`
}

var keyEventTypes = map[string]bool{
	"incident.started":        true,
	"incident.status_changed": true,
	"incident.handover":       true,
	"incident.closed":         true,
	"feature.created":         true,
	"feature.updated":         true,
	"feature.removed":         true,
	"alert.raised":            true,
	"drone.warning":           true,
	"rollcall.started":        true,
	"sim.event":               true,
}

// BuildCatchUp derives a deterministic catch-up brief for participantID using eventlog.CanSee.
func BuildCatchUp(
	inc db.Incident,
	now time.Time,
	participantID uuid.UUID,
	events []eventlog.Event,
	pRows []db.Participant,
	features []db.ListActiveFeaturesByIncidentRow,
	requests []db.ListRequestsByIncidentRow,
) CatchUpSummary {
	pMap := make(map[uuid.UUID]db.Participant, len(pRows))
	activeParticipants := make([]map[string]any, 0, len(pRows))
	for _, p := range pRows {
		pMap[uuid.UUID(p.ID.Bytes)] = p
		if !p.LeftAt.Valid && !p.RemovedAt.Valid {
			activeParticipants = append(activeParticipants, map[string]any{
				"id":          uuid.UUID(p.ID.Bytes).String(),
				"callsign":    p.Callsign,
				"displayName": p.DisplayName,
				"org":         p.Org,
				"role":        p.Role,
			})
		}
	}

	visible := make([]eventlog.Event, 0, len(events))
	openOrdersRaw := make([]eventlog.Event, 0)
	keyRaw := make([]eventlog.Event, 0)
	for _, ev := range events {
		if !eventlog.CanSee(ev, participantID) {
			continue
		}
		visible = append(visible, ev)
		if ev.Type == "message.sent" {
			var body map[string]any
			if json.Unmarshal([]byte(ev.Body), &body) == nil && body["priority"] == "order" {
				openOrdersRaw = append(openOrdersRaw, ev)
			}
		}
		if keyEventTypes[ev.Type] {
			keyRaw = append(keyRaw, ev)
		}
	}
	if len(keyRaw) > 10 {
		keyRaw = keyRaw[len(keyRaw)-10:]
	}

	activeFeats := make([]map[string]any, 0, len(features))
	for _, f := range features {
		activeFeats = append(activeFeats, map[string]any{
			"id":       uuid.UUID(f.ID.Bytes).String(),
			"callsign": f.Callsign,
			"kind":     f.Kind,
			"label":    f.Label,
			"version":  f.Version,
		})
	}

	openReqs := make([]map[string]any, 0)
	for _, req := range requests {
		if req.Status == "open" || req.Status == "accepted" {
			openReqs = append(openReqs, map[string]any{
				"id":     uuid.UUID(req.ID.Bytes).String(),
				"kind":   req.Kind,
				"status": req.Status,
			})
		}
	}

	ref := now.UTC()
	if inc.EndedAt.Valid {
		ref = inc.EndedAt.Time.UTC()
	}
	dur := int64(ref.Sub(inc.StartedAt.Time.UTC()).Seconds())
	if dur < 0 {
		dur = 0
	}

	return CatchUpSummary{
		IncidentID:      uuid.UUID(inc.ID.Bytes).String(),
		Title:           inc.Title,
		Status:          inc.Status,
		StartedAt:       inc.StartedAt.Time.UTC(),
		DurationSeconds: dur,
		ActiveFeatures:  activeFeats,
		OpenOrders:      FilterTimeline(openOrdersRaw, pMap, TimelineFilter{}),
		OpenRequests:    openReqs,
		LastKeyEvents:   FilterTimeline(keyRaw, pMap, TimelineFilter{}),
		Participants:    activeParticipants,
	}
}

// CatchUp handles GET /api/v1/incidents/{incidentId}/catchup (any active member).
func (h *Handler) CatchUp(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	q := db.New(h.pool)
	incPG := access.ToPGUUID(sess.IncidentID)

	inc, err := q.GetIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load incident.")
		return
	}
	evs, err := eventlog.ListAfterSeq(r.Context(), q, sess.IncidentID, 0, 2000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load events.")
		return
	}
	pRows, err := q.ListParticipantsByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load participants.")
		return
	}
	feats, err := q.ListActiveFeaturesByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load active features.")
		return
	}
	reqs, err := q.ListRequestsByIncident(r.Context(), incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load requests.")
		return
	}

	writeJSON(w, http.StatusOK, BuildCatchUp(inc, time.Now(), sess.ParticipantID, evs, pRows, feats, reqs))
}

// Handover handles POST /api/v1/incidents/{incidentId}/handover (owner only, §6.15).
// Records the handover note and optionally transfers command (owner role) to another active participant.
func (h *Handler) Handover(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	var req struct {
		Note            string `json:"note"`
		ToParticipantID string `json:"toParticipantId"`
		TransferCommand bool   `json:"transferCommand"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	req.Note = strings.TrimSpace(req.Note)
	if req.Note == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "note is required.")
		return
	}

	var toID uuid.UUID
	if req.ToParticipantID != "" {
		parsed, err := uuid.Parse(req.ToParticipantID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "Invalid toParticipantId.")
			return
		}
		toID = parsed
	}
	if req.TransferCommand && toID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "validation_error", "toParticipantId is required when transferCommand is true.")
		return
	}

	ctx := r.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)
	if req.TransferCommand {
		if _, err := q.UpdateParticipantRole(ctx, db.UpdateParticipantRoleParams{
			ID:         access.ToPGUUID(toID),
			IncidentID: access.ToPGUUID(sess.IncidentID),
			Role:       string(access.RoleOwner),
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "not_found", "Target participant not found or inactive.")
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error", "Failed to transfer command.")
			return
		}
	}

	bodyMap := map[string]any{
		"fromParticipantId": sess.ParticipantID.String(),
		"fromCallsign":      sess.Callsign,
		"note":              req.Note,
		"transferCommand":   req.TransferCommand,
	}
	if toID != uuid.Nil {
		bodyMap["toParticipantId"] = toID.String()
	}
	rawBody, _ := eventlog.CanonicalJSON(bodyMap)

	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "incident.handover",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       rawBody,
	})
	if err != nil {
		if errors.Is(err, eventlog.ErrIncidentClosed) {
			writeError(w, http.StatusForbidden, "incident_closed", "Incident is closed.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record handover.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit handover.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"seq":             ev.Seq,
		"eventId":         ev.ID.String(),
		"transferCommand": req.TransferCommand,
		"note":            req.Note,
	})
}
