package review

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
)

// Options configures post-incident review and live catch-up/handover handlers.
type Options struct {
	Pool    *pgxpool.Pool
	Logger  *slog.Logger
	OnEvent func(incidentID uuid.UUID)
}

// Handler serves review timeline, replay, catch-up, handover, verify, and report export (§6.15).
type Handler struct {
	pool    *pgxpool.Pool
	logger  *slog.Logger
	onEvent func(incidentID uuid.UUID)
}

// NewHandler constructs a review Handler.
func NewHandler(opts Options) *Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{pool: opts.Pool, logger: logger, onEvent: opts.OnEvent}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

func (h *Handler) loadClosedIncident(ctx context.Context, w http.ResponseWriter, r *http.Request) (db.Incident, uuid.UUID, bool) {
	rawID := chi.URLParam(r, "incidentId")
	incID, err := uuid.Parse(rawID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Incident not found.")
		return db.Incident{}, uuid.Nil, false
	}
	inc, err := db.New(h.pool).GetIncident(ctx, access.ToPGUUID(incID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Incident not found.")
			return db.Incident{}, uuid.Nil, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load incident.")
		return db.Incident{}, uuid.Nil, false
	}
	if inc.Status != "closed" {
		writeError(w, http.StatusConflict, "incident_not_closed", "Review endpoints are available only after the incident is closed.")
		return db.Incident{}, uuid.Nil, false
	}
	return inc, incID, true
}

func toPGTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}
