package access

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
)

type contextKey int

const sessionContextKey contextKey = iota

// Session holds the authenticated participant and incident ID derived strictly from the session cookie.
// Handlers must always scope queries by Session.IncidentID, never client-supplied IDs.
type Session struct {
	SessionID     uuid.UUID
	IncidentID    uuid.UUID
	ParticipantID uuid.UUID
	Role          Role
	Callsign      string
	DisplayName   string
	Org           string
}

// SessionFromContext returns the validated Session injected by RequireSession.
func SessionFromContext(ctx context.Context) (Session, bool) {
	s, ok := ctx.Value(sessionContextKey).(Session)
	return s, ok
}

// WithSession returns a child context carrying s (exported for unit tests).
func WithSession(ctx context.Context, s Session) context.Context {
	return context.WithValue(ctx, sessionContextKey, s)
}

// RequireSession validates the per-incident opaque session cookie for the route's {incidentId}.
// It rejects missing, malformed, expired, revoked, left, removed, closed, or cross-incident sessions.
func (h *Handler) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawIncID := chi.URLParam(r, "incidentId")
		routeIncID, err := uuid.Parse(rawIncID)
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found", "Incident not found.")
			return
		}

		cookie, err := r.Cookie(CookieName(routeIncID))
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
			return
		}

		tokenHash := HashToken(cookie.Value)
		q := db.New(h.pool)
		row, err := q.GetSessionWithParticipant(r.Context(), tokenHash)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
				return
			}
			h.logger.Error("session lookup failed", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "Authentication unavailable.")
			return
		}

		sessIncID := uuid.UUID(row.IncidentID.Bytes)
		// Defence in depth: cookie name incident ID must match the session's actual incident ID.
		if sessIncID != routeIncID {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
			return
		}

		now := time.Now().UTC()
		if row.RevokedAt.Valid || !row.ExpiresAt.Valid || !row.ExpiresAt.Time.After(now) {
			writeError(w, http.StatusUnauthorized, "session_expired", "Session has expired or been revoked.")
			return
		}
		if row.LeftAt.Valid || row.RemovedAt.Valid {
			writeError(w, http.StatusForbidden, "removed", "Participant is no longer in this incident.")
			return
		}
		if row.IncidentStatus == "closed" {
			writeError(w, http.StatusForbidden, "incident_closed", "Incident is closed.")
			return
		}

		sess := Session{
			SessionID:     uuid.UUID(row.SessionID.Bytes),
			IncidentID:    sessIncID,
			ParticipantID: uuid.UUID(row.ParticipantID.Bytes),
			Role:          Role(row.Role),
			Callsign:      row.Callsign,
			DisplayName:   row.DisplayName,
			Org:           row.Org,
		}
		next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), sess)))
	})
}

// RequireAction enforces the role permission matrix on an authenticated route.
func RequireAction(action Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sess, ok := SessionFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
				return
			}
			if !Can(sess.Role, action) {
				writeError(w, http.StatusForbidden, "forbidden", "Your role cannot perform this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
