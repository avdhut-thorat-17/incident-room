package access

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// ListParticipants handles GET /api/v1/incidents/{incidentId}/participants (any member).
func (h *Handler) ListParticipants(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	q := db.New(h.pool)
	rows, err := q.ListParticipantsByIncident(r.Context(), ToPGUUID(sess.IncidentID))
	if err != nil {
		h.logger.Error("list participants failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list participants.")
		return
	}

	onlineSet := make(map[string]bool)
	if h.onlineList != nil {
		for _, id := range h.onlineList(sess.IncidentID) {
			onlineSet[id.String()] = true
		}
	}

	out := make([]participantDTO, 0, len(rows))
	for _, row := range rows {
		dto := toParticipantDTO(row)
		isOnline := onlineSet[dto.ID]
		dto.Online = &isOnline
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{"participants": out})
}

// Leave handles POST /api/v1/incidents/{incidentId}/leave (any member).
// Marks left_at, revokes all of the participant's sessions, and clears the session cookie.
func (h *Handler) Leave(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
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

	tq := db.New(tx)
	row, err := tq.MarkParticipantLeft(ctx, db.MarkParticipantLeftParams{
		ID:         ToPGUUID(sess.ParticipantID),
		IncidentID: ToPGUUID(sess.IncidentID),
		LeftAt:     pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_left", "Participant has already left.")
			return
		}
		h.logger.Error("mark participant left failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to leave incident.")
		return
	}
	if err := tq.RevokeParticipantSessions(ctx, db.RevokeParticipantSessionsParams{
		ParticipantID: ToPGUUID(sess.ParticipantID),
		RevokedAt:     pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		h.logger.Error("revoke sessions on leave failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to leave incident.")
		return
	}
	leftBody, _ := eventlog.CanonicalJSON(map[string]string{
		"participantId": sess.ParticipantID.String(),
		"callsign":      row.Callsign,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "participant.left",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       leftBody,
	}); err != nil {
		h.logger.Error("append participant.left failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to leave incident.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to leave incident.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	if h.onDisconnect != nil {
		h.onDisconnect(sess.IncidentID, sess.ParticipantID, "left")
	}

	h.logger.Info("participant left",
		"incident_id", sess.IncidentID.String(),
		"participant_id", sess.ParticipantID.String(),
	)

	ClearSessionCookie(w, sess.IncidentID, h.cookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{"participant": toParticipantDTO(row)})
}

// RemoveParticipant handles DELETE /api/v1/incidents/{incidentId}/participants/{pid} (owner only).
func (h *Handler) RemoveParticipant(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	targetID, err := uuid.Parse(chi.URLParam(r, "pid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Participant not found.")
		return
	}
	if targetID == sess.ParticipantID {
		writeError(w, http.StatusBadRequest, "validation_error", "Use /leave to leave the incident yourself.")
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

	tq := db.New(tx)
	row, err := tq.MarkParticipantRemoved(ctx, db.MarkParticipantRemovedParams{
		ID:         ToPGUUID(targetID),
		IncidentID: ToPGUUID(sess.IncidentID),
		RemovedAt:  pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Participant not found or already removed.")
			return
		}
		h.logger.Error("remove participant failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to remove participant.")
		return
	}
	if err := tq.RevokeParticipantSessions(ctx, db.RevokeParticipantSessionsParams{
		ParticipantID: ToPGUUID(targetID),
		RevokedAt:     pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		h.logger.Error("revoke sessions on remove failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to remove participant.")
		return
	}
	removedBody, _ := eventlog.CanonicalJSON(map[string]string{
		"participantId": targetID.String(),
		"callsign":      row.Callsign,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "participant.removed",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       removedBody,
	}); err != nil {
		h.logger.Error("append participant.removed failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to remove participant.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to remove participant.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	if !config.BugActive("h01") && h.onDisconnect != nil {
		h.onDisconnect(sess.IncidentID, targetID, "removed")
	}

	h.logger.Info("participant removed",
		"incident_id", sess.IncidentID.String(),
		"participant_id", targetID.String(),
	)

	writeJSON(w, http.StatusOK, map[string]any{"participant": toParticipantDTO(row)})
}

type updateRoleRequest struct {
	Role string `json:"role"`
}

// UpdateParticipantRole handles PATCH /api/v1/incidents/{incidentId}/participants/{pid}/role (owner only).
// Supports sharing command by granting owner role or adjusting member roles (§6.1).
func (h *Handler) UpdateParticipantRole(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	targetID, err := uuid.Parse(chi.URLParam(r, "pid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Participant not found.")
		return
	}

	var req updateRoleRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	newRole := Role(req.Role)
	switch newRole {
	case RoleOwner, RoleOperator, RoleResponder, RoleObserver:
	default:
		writeError(w, http.StatusBadRequest, "validation_error", "role must be owner, operator, responder, or observer.")
		return
	}
	if targetID == sess.ParticipantID && newRole != RoleOwner {
		writeError(w, http.StatusBadRequest, "validation_error", "Owners cannot remove their own owner role directly.")
		return
	}

	q := db.New(h.pool)
	row, err := q.UpdateParticipantRole(r.Context(), db.UpdateParticipantRoleParams{
		ID:         ToPGUUID(targetID),
		IncidentID: ToPGUUID(sess.IncidentID),
		Role:       string(newRole),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Active participant not found.")
			return
		}
		h.logger.Error("update role failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to update role.")
		return
	}

	h.logger.Info("participant role updated",
		"incident_id", sess.IncidentID.String(),
		"participant_id", targetID.String(),
		"role", string(newRole),
	)

	writeJSON(w, http.StatusOK, map[string]any{"participant": toParticipantDTO(row)})
}
