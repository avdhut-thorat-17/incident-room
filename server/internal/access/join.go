package access

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

type joinRequest struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	Org   string `json:"org"`
}

type joinResponse struct {
	Incident    incidentDTO    `json:"incident"`
	Participant participantDTO `json:"participant"`
	Rejoined    bool           `json:"rejoined"`
}

// Join handles POST /api/v1/join {token, name, org}.
// If the browser already presents a valid session cookie for the invite's incident,
// it restores the existing participant and callsign instead of creating a duplicate (§6.1).
func (h *Handler) Join(w http.ResponseWriter, r *http.Request) {
	var req joinRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	req.Token = strings.TrimSpace(req.Token)
	req.Name = strings.TrimSpace(req.Name)
	req.Org = strings.TrimSpace(req.Org)

	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "Invite token is required.")
		return
	}
	if req.Name == "" || req.Org == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name and org are required.")
		return
	}
	if len(req.Name) > 80 || len(req.Org) > 80 {
		writeError(w, http.StatusBadRequest, "validation_error", "name and org must be 80 characters or fewer.")
		return
	}

	ctx := r.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	tokenHash := HashToken(req.Token)
	q := db.New(h.pool)

	inv, err := q.GetInviteForJoin(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "invalid_invite", "Invite link is invalid.")
			return
		}
		h.logger.Error("invite lookup failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}

	incID := uuid.UUID(inv.IncidentID.Bytes)
	if inv.IncidentStatus == "closed" {
		writeError(w, http.StatusForbidden, "incident_closed", "This incident has closed.")
		return
	}
	if inv.RevokedAt.Valid {
		writeError(w, http.StatusUnauthorized, "invite_revoked", "This invite link has been revoked.")
		return
	}
	if !inv.ExpiresAt.Valid || !inv.ExpiresAt.Time.After(now) {
		writeError(w, http.StatusUnauthorized, "invite_expired", "This invite link has expired.")
		return
	}

	incDTO := incidentDTO{
		ID:        incID.String(),
		Title:     inv.IncidentTitle,
		Kind:      inv.IncidentKind,
		SiteID:    inv.IncidentSiteID,
		Status:    inv.IncidentStatus,
		StartedAt: inv.IncidentStartedAt.Time.UTC(),
		EndedAt:   timePtr(inv.IncidentEndedAt),
	}

	// Rejoin: if a valid session cookie exists for this invite's incident, restore that participant.
	if existingCookie, err := r.Cookie(CookieName(incID)); err == nil && existingCookie.Value != "" {
		sessRow, err := q.GetSessionWithParticipant(ctx, HashToken(existingCookie.Value))
		if err == nil &&
			uuid.UUID(sessRow.IncidentID.Bytes) == incID &&
			!sessRow.RevokedAt.Valid &&
			sessRow.ExpiresAt.Valid &&
			sessRow.ExpiresAt.Time.After(now) &&
			!sessRow.LeftAt.Valid &&
			!sessRow.RemovedAt.Valid {
			h.logger.Info("participant rejoined",
				"incident_id", incID.String(),
				"participant_id", uuid.UUID(sessRow.ParticipantID.Bytes).String(),
			)
			writeJSON(w, http.StatusOK, joinResponse{
				Incident: incDTO,
				Participant: participantDTO{
					ID:          uuid.UUID(sessRow.ParticipantID.Bytes).String(),
					DisplayName: sessRow.DisplayName,
					Org:         sessRow.Org,
					Role:        sessRow.Role,
					Callsign:    sessRow.Callsign,
					JoinedAt:    now,
				},
				Rejoined: true,
			})
			return
		}
	}

	// New participant path: consume one invite use atomically and create participant + session.
	prefix := callsignPrefix(req.Org)
	partID, err := NewUUIDv7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}
	sessID, err := NewUUIDv7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}
	rawSessToken, sessHash, err := GenerateToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}
	expiresAt := now.Add(h.sessionTTL)

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	tq := db.New(tx)
	if _, err := tq.ConsumeInviteUse(ctx, db.ConsumeInviteUseParams{
		ID:        inv.ID,
		ExpiresAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "invite_exhausted", "This invite link is no longer valid.")
			return
		}
		h.logger.Error("consume invite failed", "incident_id", incID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}

	baseCount, err := tq.CountParticipantsByOrgPrefix(ctx, db.CountParticipantsByOrgPrefixParams{
		IncidentID: inv.IncidentID,
		Callsign:   prefix + "%",
	})
	if err != nil {
		h.logger.Error("count callsigns failed", "incident_id", incID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}

	var participant db.Participant
	for attempt := 1; attempt <= 20; attempt++ {
		cs := fmt.Sprintf("%s%d", prefix, int(baseCount)+attempt)
		sp, spErr := tx.Begin(ctx)
		if spErr != nil {
			h.logger.Error("begin savepoint failed", "incident_id", incID.String(), "err", spErr)
			writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
			return
		}
		p, insertErr := db.New(sp).CreateParticipant(ctx, db.CreateParticipantParams{
			ID:          ToPGUUID(partID),
			IncidentID:  inv.IncidentID,
			DisplayName: req.Name,
			Org:         req.Org,
			Role:        inv.Role,
			Callsign:    cs,
			JoinedAt:    pgtype.Timestamptz{Time: now, Valid: true},
		})
		if insertErr == nil {
			if commitErr := sp.Commit(ctx); commitErr != nil {
				h.logger.Error("release savepoint failed", "incident_id", incID.String(), "err", commitErr)
				writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
				return
			}
			participant = p
			break
		}
		_ = sp.Rollback(ctx)
		var pgErr *pgconn.PgError
		if errors.As(insertErr, &pgErr) && pgErr.Code == "23505" {
			continue
		}
		h.logger.Error("insert participant failed", "incident_id", incID.String(), "err", insertErr)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}
	if participant.Callsign == "" {
		writeError(w, http.StatusConflict, "callsign_conflict", "Could not assign a callsign. Please retry.")
		return
	}

	if _, err := tq.CreateSession(ctx, db.CreateSessionParams{
		ID:            ToPGUUID(sessID),
		ParticipantID: ToPGUUID(partID),
		TokenHash:     sessHash,
		ExpiresAt:     pgtype.Timestamptz{Time: expiresAt, Valid: true},
	}); err != nil {
		h.logger.Error("insert join session failed", "incident_id", incID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}

	joinedBody, _ := eventlog.CanonicalJSON(map[string]string{
		"participantId": partID.String(),
		"displayName":   participant.DisplayName,
		"org":           participant.Org,
		"role":          participant.Role,
		"callsign":      participant.Callsign,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "participant.joined",
		ActorID:    &partID,
		RecordedAt: now,
		Body:       joinedBody,
	}); err != nil {
		h.logger.Error("append participant.joined failed", "incident_id", incID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		h.logger.Error("commit join failed", "incident_id", incID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to join incident.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(incID)
	}

	h.logger.Info("participant joined",
		"incident_id", incID.String(),
		"participant_id", partID.String(),
		"role", inv.Role,
	)

	SetSessionCookie(w, incID, rawSessToken, expiresAt, h.cookieSecure)
	writeJSON(w, http.StatusCreated, joinResponse{
		Incident:    incDTO,
		Participant: toParticipantDTO(participant),
		Rejoined:    false,
	})
}

func callsignPrefix(org string) string {
	for _, r := range org {
		if unicode.IsLetter(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "U"
}
