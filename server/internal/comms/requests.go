package comms

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// CreateRollCall handles POST /api/v1/incidents/{incidentId}/rollcalls (owner or operator).
func (h *Handler) CreateRollCall(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	var req struct {
		Message   string   `json:"message"`
		TargetIDs []string `json:"targetIds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "Roll call: tap OK to confirm status."
	}

	rid, err := uuid.NewV7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create roll call.")
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(r.Context())

	body, _ := eventlog.CanonicalJSON(map[string]any{
		"rollcallId": rid.String(),
		"message":    msg,
		"targetIds":  req.TargetIDs,
	})
	ev, _, err := eventlog.Append(r.Context(), tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "rollcall.started",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to start roll call.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit roll call.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"seq":        ev.Seq,
		"rollcallId": rid.String(),
		"message":    msg,
	})
}

// AnswerRollCall handles POST /api/v1/incidents/{incidentId}/rollcalls/{rid}/answer.
func (h *Handler) AnswerRollCall(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	rid, err := uuid.Parse(chi.URLParam(r, "rid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Roll call not found.")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = "OK"
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(r.Context())

	body, _ := eventlog.CanonicalJSON(map[string]any{
		"rollcallId":    rid.String(),
		"participantId": sess.ParticipantID.String(),
		"callsign":      sess.Callsign,
		"status":        status,
	})
	ev, _, err := eventlog.Append(r.Context(), tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "rollcall.answered",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to answer roll call.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit answer.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": ev.Seq, "status": status})
}

var validRequestKinds = map[string]bool{
	"look_here":  true,
	"stay_on_me": true,
	"show_again": true,
}

var validRequestStatuses = map[string]bool{
	"open":      true,
	"accepted":  true,
	"done":      true,
	"declined":  true,
	"cancelled": true,
}

// CreateDroneRequest handles POST /api/v1/incidents/{incidentId}/requests (any member, §6.12).
func (h *Handler) CreateDroneRequest(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	var req struct {
		Kind            string   `json:"kind"`
		Lat             *float64 `json:"lat"`
		Lon             *float64 `json:"lon"`
		TargetFeatureID string   `json:"targetFeatureId"`
		DroneID         string   `json:"droneId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	if !validRequestKinds[req.Kind] {
		writeError(w, http.StatusBadRequest, "validation_error", "kind must be look_here, stay_on_me, or show_again.")
		return
	}

	reqID, err := uuid.NewV7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create request id.")
		return
	}
	var latVal, lonVal float64
	if req.Lat != nil && req.Lon != nil {
		latVal, lonVal = *req.Lat, *req.Lon
	}
	var targetFeatPG, dronePG pgtype.UUID
	if req.TargetFeatureID != "" {
		if u, e := uuid.Parse(req.TargetFeatureID); e == nil {
			targetFeatPG = access.ToPGUUID(u)
		}
	}
	if req.DroneID != "" {
		if u, e := uuid.Parse(req.DroneID); e == nil {
			dronePG = access.ToPGUUID(u)
		}
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(r.Context())

	row, err := db.New(tx).CreateRequest(r.Context(), db.CreateRequestParams{
		ID:              access.ToPGUUID(reqID),
		IncidentID:      access.ToPGUUID(sess.IncidentID),
		RequesterID:     access.ToPGUUID(sess.ParticipantID),
		Kind:            req.Kind,
		Column5:         latVal,
		Column6:         lonVal,
		TargetFeatureID: targetFeatPG,
		DroneID:         dronePG,
		UpdatedAt:       pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create drone request.")
		return
	}

	body, _ := eventlog.CanonicalJSON(map[string]any{
		"requestId":   reqID.String(),
		"requesterId": sess.ParticipantID.String(),
		"kind":        req.Kind,
		"status":      "open",
		"lat":         req.Lat,
		"lon":         req.Lon,
	})
	ev, _, err := eventlog.Append(r.Context(), tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "request.created",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record request.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit request.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"seq": ev.Seq,
		"request": map[string]any{
			"id":        uuid.UUID(row.ID.Bytes).String(),
			"kind":      row.Kind,
			"status":    row.Status,
			"updatedAt": row.UpdatedAt.Time.UTC(),
		},
	})
}

// UpdateDroneRequest handles PATCH /api/v1/incidents/{incidentId}/requests/{requestId} (owner or operator).
func (h *Handler) UpdateDroneRequest(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	reqID, err := uuid.Parse(chi.URLParam(r, "requestId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Request not found.")
		return
	}
	var req struct {
		Status  string `json:"status"`
		DroneID string `json:"droneId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	if !validRequestStatuses[req.Status] {
		writeError(w, http.StatusBadRequest, "validation_error", "Invalid request status.")
		return
	}
	var dronePG pgtype.UUID
	if req.DroneID != "" {
		if u, e := uuid.Parse(req.DroneID); e == nil {
			dronePG = access.ToPGUUID(u)
		}
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(r.Context())

	row, err := db.New(tx).UpdateRequestStatus(r.Context(), db.UpdateRequestStatusParams{
		ID:         access.ToPGUUID(reqID),
		IncidentID: access.ToPGUUID(sess.IncidentID),
		Status:     req.Status,
		DroneID:    dronePG,
		UpdatedAt:  pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Request not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to update request.")
		return
	}

	body, _ := eventlog.CanonicalJSON(map[string]any{
		"requestId": reqID.String(),
		"status":    row.Status,
		"droneId":   req.DroneID,
	})
	ev, _, err := eventlog.Append(r.Context(), tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "request.updated",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record request update.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit update.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"seq": ev.Seq,
		"request": map[string]any{
			"id":        uuid.UUID(row.ID.Bytes).String(),
			"kind":      row.Kind,
			"status":    row.Status,
			"updatedAt": row.UpdatedAt.Time.UTC(),
		},
	})
}
