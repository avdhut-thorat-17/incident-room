package access

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
)

const (
	defaultInviteTTL = 2 * time.Hour
	maxInviteTTL     = 7 * 24 * time.Hour
)

type createInviteRequest struct {
	Role             string `json:"role"`
	ExpiresInMinutes *int   `json:"expiresInMinutes"`
	MaxUses          *int32 `json:"maxUses"`
}

type inviteDTO struct {
	ID        string     `json:"id"`
	Role      string     `json:"role"`
	ExpiresAt time.Time  `json:"expiresAt"`
	MaxUses   *int32     `json:"maxUses,omitempty"`
	Uses      int32      `json:"uses"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

type createInviteResponse struct {
	Invite inviteDTO `json:"invite"`
	// Link places the raw token in the URL fragment (#) so it never reaches server logs or Referer headers (§6.1).
	Link string `json:"link"`
}

// CreateInvite handles POST /api/v1/incidents/{incidentId}/invites (owner only).
func (h *Handler) CreateInvite(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req createInviteRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	role := Role(req.Role)
	if !IsValidInviteRole(role) {
		writeError(w, http.StatusBadRequest, "validation_error", "role must be one of operator, responder, observer.")
		return
	}

	ttl := defaultInviteTTL
	if req.ExpiresInMinutes != nil {
		if *req.ExpiresInMinutes <= 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "expiresInMinutes must be positive.")
			return
		}
		ttl = time.Duration(*req.ExpiresInMinutes) * time.Minute
		if ttl > maxInviteTTL {
			writeError(w, http.StatusBadRequest, "validation_error", "expiresInMinutes exceeds maximum of 7 days.")
			return
		}
	}

	var maxUses pgtype.Int4
	if req.MaxUses != nil {
		if *req.MaxUses <= 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "maxUses must be positive.")
			return
		}
		maxUses = pgtype.Int4{Int32: *req.MaxUses, Valid: true}
	}

	inviteID, err := NewUUIDv7()
	if err != nil {
		h.logger.Error("generate invite id failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create invite.")
		return
	}
	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		h.logger.Error("generate invite token failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create invite.")
		return
	}

	expiresAt := time.Now().UTC().Truncate(time.Microsecond).Add(ttl)
	q := db.New(h.pool)
	row, err := q.CreateInvite(r.Context(), db.CreateInviteParams{
		ID:         ToPGUUID(inviteID),
		IncidentID: ToPGUUID(sess.IncidentID),
		Role:       string(role),
		TokenHash:  tokenHash,
		ExpiresAt:  pgtype.Timestamptz{Time: expiresAt, Valid: true},
		MaxUses:    maxUses,
	})
	if err != nil {
		h.logger.Error("insert invite failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create invite.")
		return
	}

	h.logger.Info("invite created",
		"incident_id", sess.IncidentID.String(),
		"invite_id", inviteID.String(),
		"role", string(role),
	)

	writeJSON(w, http.StatusCreated, createInviteResponse{
		Invite: inviteDTO{
			ID:        uuid.UUID(row.ID.Bytes).String(),
			Role:      row.Role,
			ExpiresAt: row.ExpiresAt.Time.UTC(),
			MaxUses:   int4Ptr(row.MaxUses),
			Uses:      row.Uses,
			RevokedAt: timePtr(row.RevokedAt),
		},
		Link: h.publicBaseURL + "/j#" + rawToken,
	})
}

// ListInvites handles GET /api/v1/incidents/{incidentId}/invites (owner only).
// Never returns raw tokens or hashes.
func (h *Handler) ListInvites(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	q := db.New(h.pool)
	rows, err := q.ListInvitesByIncident(r.Context(), ToPGUUID(sess.IncidentID))
	if err != nil {
		h.logger.Error("list invites failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list invites.")
		return
	}

	out := make([]inviteDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, inviteDTO{
			ID:        uuid.UUID(row.ID.Bytes).String(),
			Role:      row.Role,
			ExpiresAt: row.ExpiresAt.Time.UTC(),
			MaxUses:   int4Ptr(row.MaxUses),
			Uses:      row.Uses,
			RevokedAt: timePtr(row.RevokedAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": out})
}

// RevokeInvite handles DELETE /api/v1/incidents/{incidentId}/invites/{inviteId} (owner only).
func (h *Handler) RevokeInvite(w http.ResponseWriter, r *http.Request) {
	sess, ok := SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	inviteID, err := uuid.Parse(chi.URLParam(r, "inviteId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Invite not found.")
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	q := db.New(h.pool)
	row, err := q.RevokeInvite(r.Context(), db.RevokeInviteParams{
		ID:         ToPGUUID(inviteID),
		IncidentID: ToPGUUID(sess.IncidentID),
		RevokedAt:  pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Invite not found or already revoked.")
			return
		}
		h.logger.Error("revoke invite failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to revoke invite.")
		return
	}

	h.logger.Info("invite revoked",
		"incident_id", sess.IncidentID.String(),
		"invite_id", inviteID.String(),
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"invite": inviteDTO{
			ID:        uuid.UUID(row.ID.Bytes).String(),
			Role:      row.Role,
			ExpiresAt: row.ExpiresAt.Time.UTC(),
			MaxUses:   int4Ptr(row.MaxUses),
			Uses:      row.Uses,
			RevokedAt: timePtr(row.RevokedAt),
		},
	})
}

func int4Ptr(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	n := v.Int32
	return &n
}

func timePtr(v pgtype.Timestamptz) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time.UTC()
	return &t
}
