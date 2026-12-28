package incident

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

type closeRequest struct {
	Confirm *bool  `json:"confirm"`
	Reason  string `json:"reason"`
}

const maxCloseRetries = 3

func (h *Handler) retryStep(ctx context.Context, name string, incidentID uuid.UUID, fn func() error) error {
	if fn == nil {
		return nil
	}
	var lastErr error
	for attempt := 1; attempt <= maxCloseRetries; attempt++ {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
			h.logger.Warn("close cleanup step failed; retrying",
				"step", name,
				"incident_id", incidentID.String(),
				"attempt", attempt,
				"err", err,
			)
		}
		if attempt < maxCloseRetries {
			select {
			case <-time.After(h.retryDelay * time.Duration(attempt)):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return lastErr
}

// Close handles POST /api/v1/incidents/{incidentId}/close (owner only, §6.14).
// Executes in exact order:
//  1. Count offline active participants and warn when confirm=false.
//  2. Transaction: append incident.closed -> revoke all sessions -> revoke all invites -> set status='closed'.
//  3. Retry sending bye closed and closing every WS socket.
//  4. Retry deleting the LiveKit room.
//  5. Retry disconnecting simulator drones.
func (h *Handler) Close(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req closeRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	ctx := r.Context()
	incPG := access.ToPGUUID(sess.IncidentID)
	activeCount, err := db.New(h.pool).CountActiveParticipantsForIncident(ctx, incPG)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to count participants.")
		return
	}
	onlineCount := int64(0)
	if h.onlineList != nil {
		onlineCount = int64(len(h.onlineList(sess.IncidentID)))
	}
	offlineCount := activeCount - onlineCount
	if offlineCount < 0 {
		offlineCount = 0
	}

	// If caller asks for a dry-run warning first (confirm: false), return offline count before closing (§6.14 step 1).
	if req.Confirm != nil && !*req.Confirm {
		writeJSON(w, http.StatusOK, map[string]any{
			"confirmed":    false,
			"offlineCount": offlineCount,
			"activeCount":  activeCount,
			"warning":      "Offline participants may hold unsent items on their devices.",
		})
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	// Step 2a: append incident.closed BEFORE flipping status='closed' so immutability trigger accepts it.
	body, _ := eventlog.CanonicalJSON(map[string]any{
		"closedBy":     sess.ParticipantID.String(),
		"reason":       req.Reason,
		"offlineCount": offlineCount,
	})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "incident.closed",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		if errors.Is(err, eventlog.ErrIncidentClosed) {
			writeError(w, http.StatusConflict, "already_closed", "Incident is already closed.")
			return
		}
		h.logger.Error("append incident.closed failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record incident close.")
		return
	}

	nowPG := pgtype.Timestamptz{Time: now, Valid: true}

	// Step 2b: revoke all sessions and invites.
	if err := q.RevokeAllSessionsForIncident(ctx, db.RevokeAllSessionsForIncidentParams{
		IncidentID: incPG,
		RevokedAt:  nowPG,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to revoke sessions.")
		return
	}
	if err := q.RevokeAllInvitesForIncident(ctx, db.RevokeAllInvitesForIncidentParams{
		IncidentID: incPG,
		RevokedAt:  nowPG,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to revoke invites.")
		return
	}

	// Step 2c: set incidents.status = 'closed', ended_at = now.
	inc, err := q.CloseIncident(ctx, db.CloseIncidentParams{
		ID:      incPG,
		EndedAt: nowPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_closed", "Incident is already closed.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to close incident.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit close.")
		return
	}

	// Steps 3-5: best-effort bounded retries; DB state is already sealed and authoritative.
	warnings := make([]string, 0)
	if err := h.retryStep(ctx, "close_ws", sess.IncidentID, func() error {
		if h.onCloseWS == nil {
			return nil
		}
		return h.onCloseWS(sess.IncidentID)
	}); err != nil {
		warnings = append(warnings, "ws_close_pending")
	}

	if err := h.retryStep(ctx, "delete_room", sess.IncidentID, func() error {
		if h.onDeleteRoom == nil {
			return nil
		}
		return h.onDeleteRoom(ctx, sess.IncidentID)
	}); err != nil {
		warnings = append(warnings, "livekit_delete_pending")
	}

	if err := h.retryStep(ctx, "detach_drones", sess.IncidentID, func() error {
		if h.onDetachDrones == nil {
			return nil
		}
		return h.onDetachDrones(ctx, sess.IncidentID)
	}); err != nil {
		warnings = append(warnings, "sim_detach_pending")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"closed":       true,
		"seq":          ev.Seq,
		"offlineCount": offlineCount,
		"endedAt":      inc.EndedAt.Time.UTC(),
		"status":       inc.Status,
		"warnings":     warnings,
	})
}
