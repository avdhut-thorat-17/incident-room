package review

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// TimelineFilter selects events in the post-incident review timeline (§6.15).
type TimelineFilter struct {
	ActorID   string
	Org       string
	Type      string
	FeatureID string
	From      *time.Time
	To        *time.Time
}

// TimelineEvent enriches an event with dual-timestamp visibility and participant metadata.
type TimelineEvent struct {
	Seq           int64     `json:"seq"`
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	ActorID       string    `json:"actorId,omitempty"`
	ActorCallsign string    `json:"actorCallsign,omitempty"`
	ActorOrg      string    `json:"actorOrg,omitempty"`
	OccurredAt    time.Time `json:"occurredAt"`
	RecordedAt    time.Time `json:"recordedAt"`
	DualTimestamp bool      `json:"dualTimestamp"`
	DelaySeconds  int64     `json:"delaySeconds"`
	Body          string    `json:"body"`
}

// FilterTimeline applies person, org, type, map object, and time filters.
// Marks DualTimestamp true whenever recordedAt - occurredAt > 5s (§6.15).
func FilterTimeline(events []eventlog.Event, participants map[uuid.UUID]db.Participant, f TimelineFilter) []TimelineEvent {
	out := make([]TimelineEvent, 0, len(events))
	for _, ev := range events {
		if f.Type != "" && ev.Type != f.Type {
			continue
		}
		if f.From != nil && ev.OccurredAt.Before(*f.From) {
			continue
		}
		if f.To != nil && ev.OccurredAt.After(*f.To) {
			continue
		}

		var actorID, callsign, org string
		if ev.ActorID != nil {
			actorID = ev.ActorID.String()
			if p, ok := participants[*ev.ActorID]; ok {
				callsign = p.Callsign
				org = p.Org
			}
		}
		if f.ActorID != "" && actorID != f.ActorID {
			continue
		}
		if f.Org != "" && !strings.EqualFold(org, f.Org) {
			continue
		}
		if f.FeatureID != "" && !matchesFeature(ev.Body, f.FeatureID) {
			continue
		}

		diff := ev.RecordedAt.Sub(ev.OccurredAt)
		delaySec := int64(0)
		if diff > 0 {
			delaySec = int64(diff.Seconds())
		}
		out = append(out, TimelineEvent{
			Seq:           ev.Seq,
			ID:            ev.ID.String(),
			Type:          ev.Type,
			ActorID:       actorID,
			ActorCallsign: callsign,
			ActorOrg:      org,
			OccurredAt:    ev.OccurredAt.UTC(),
			RecordedAt:    ev.RecordedAt.UTC(),
			DualTimestamp: diff > 5*time.Second,
			DelaySeconds:  delaySec,
			Body:          ev.Body,
		})
	}
	return out
}

func matchesFeature(bodyJSON, featureID string) bool {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(bodyJSON), &parsed); err != nil {
		return false
	}
	for _, key := range []string{"featureId", "featureRefId", "targetFeatureId", "callsign", "featureRefCallsign"} {
		if v, ok := parsed[key].(string); ok && strings.EqualFold(v, featureID) {
			return true
		}
	}
	return false
}

// Timeline handles GET /api/v1/incidents/{incidentId}/review/timeline (operator key, closed only).
func (h *Handler) Timeline(w http.ResponseWriter, r *http.Request) {
	_, incID, ok := h.loadClosedIncident(r.Context(), w, r)
	if !ok {
		return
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

	qs := r.URL.Query()
	filter := TimelineFilter{
		ActorID:   strings.TrimSpace(qs.Get("actorId")),
		Org:       strings.TrimSpace(qs.Get("org")),
		Type:      strings.TrimSpace(qs.Get("type")),
		FeatureID: strings.TrimSpace(qs.Get("featureId")),
	}
	if fromRaw := qs.Get("from"); fromRaw != "" {
		if t, err := time.Parse(time.RFC3339, fromRaw); err == nil {
			filter.From = &t
		}
	}
	if toRaw := qs.Get("to"); toRaw != "" {
		if t, err := time.Parse(time.RFC3339, toRaw); err == nil {
			filter.To = &t
		}
	}

	timeline := FilterTimeline(evs, pMap, filter)
	resp := map[string]any{
		"incidentId": incID.String(),
		"count":      len(timeline),
		"events":     timeline,
	}

	if filter.FeatureID != "" {
		receiptRows, err := q.ListReceiptsByIncident(r.Context(), incPG)
		if err == nil {
			evSet := make(map[string]bool, len(timeline))
			for _, te := range timeline {
				evSet[te.ID] = true
			}
			receipts := make([]map[string]any, 0)
			for _, rr := range receiptRows {
				eid := uuid.UUID(rr.EventID.Bytes).String()
				if !evSet[eid] {
					continue
				}
				item := map[string]any{
					"eventId":       eid,
					"participantId": uuid.UUID(rr.ParticipantID.Bytes).String(),
				}
				if rr.DeliveredAt.Valid {
					item["deliveredAt"] = rr.DeliveredAt.Time.UTC()
				}
				if rr.SeenAt.Valid {
					item["seenAt"] = rr.SeenAt.Time.UTC()
				}
				if rr.AckedAt.Valid {
					item["ackedAt"] = rr.AckedAt.Time.UTC()
				}
				if rr.AckResponse.Valid {
					item["ackResponse"] = rr.AckResponse.String
				}
				receipts = append(receipts, item)
			}
			resp["objectReceipts"] = receipts
		}
	}

	writeJSON(w, http.StatusOK, resp)
}
