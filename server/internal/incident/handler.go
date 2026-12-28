package incident

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// Options configures incident lifecycle handlers.
type Options struct {
	Pool           *pgxpool.Pool
	Logger         *slog.Logger
	OnEvent        func(incidentID uuid.UUID)
	OnlineList     func(incidentID uuid.UUID) []uuid.UUID
	OnCloseWS      func(incidentID uuid.UUID) error
	OnDeleteRoom   func(ctx context.Context, incidentID uuid.UUID) error
	OnDetachDrones func(ctx context.Context, incidentID uuid.UUID) error
	RetryDelay     time.Duration
}

// Handler serves incident status and snapshot endpoints.
type Handler struct {
	pool           *pgxpool.Pool
	logger         *slog.Logger
	onEvent        func(incidentID uuid.UUID)
	onlineList     func(incidentID uuid.UUID) []uuid.UUID
	onCloseWS      func(incidentID uuid.UUID) error
	onDeleteRoom   func(ctx context.Context, incidentID uuid.UUID) error
	onDetachDrones func(ctx context.Context, incidentID uuid.UUID) error
	retryDelay     time.Duration
}

// NewHandler constructs an incident Handler.
func NewHandler(opts Options) *Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	retryDelay := opts.RetryDelay
	if retryDelay <= 0 {
		retryDelay = 250 * time.Millisecond
	}
	return &Handler{
		pool:           opts.Pool,
		logger:         logger,
		onEvent:        opts.OnEvent,
		onlineList:     opts.OnlineList,
		onCloseWS:      opts.OnCloseWS,
		onDeleteRoom:   opts.OnDeleteRoom,
		onDetachDrones: opts.OnDetachDrones,
		retryDelay:     retryDelay,
	}
}

type statusRequest struct {
	Status string `json:"status"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// UpdateStatus handles POST /api/v1/incidents/{incidentId}/status (owner or operator).
// Closing an incident requires the dedicated /close sequence (Phase 9).
func (h *Handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req statusRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	if req.Status != "active" && req.Status != "contained" {
		writeError(w, http.StatusBadRequest, "validation_error", "status must be active or contained (use /close to close).")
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
	inc, err := q.UpdateIncidentStatus(ctx, db.UpdateIncidentStatusParams{
		ID:     access.ToPGUUID(sess.IncidentID),
		Status: req.Status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusForbidden, "incident_closed", "Incident is closed.")
			return
		}
		h.logger.Error("update status failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to update status.")
		return
	}

	body, _ := eventlog.CanonicalJSON(map[string]string{"status": inc.Status})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "incident.status_changed",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       body,
	})
	if err != nil {
		h.logger.Error("append status_changed failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record status change.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to save status change.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"seq": ev.Seq,
		"incident": map[string]any{
			"id":        uuid.UUID(inc.ID.Bytes).String(),
			"title":     inc.Title,
			"kind":      inc.Kind,
			"siteId":    inc.SiteID,
			"status":    inc.Status,
			"startedAt": inc.StartedAt.Time.UTC(),
		},
	})
}

// Snapshot handles GET /api/v1/incidents/{incidentId}/snapshot (any member).
func (h *Handler) Snapshot(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	ctx := r.Context()
	q := db.New(h.pool)
	incPG := access.ToPGUUID(sess.IncidentID)

	inc, err := q.GetIncident(ctx, incPG)
	if err != nil {
		h.logger.Error("snapshot get incident failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load incident.")
		return
	}

	rows, err := q.ListParticipantsByIncident(ctx, incPG)
	if err != nil {
		h.logger.Error("snapshot list participants failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load participants.")
		return
	}

	onlineSet := make(map[string]bool)
	if h.onlineList != nil {
		for _, id := range h.onlineList(sess.IncidentID) {
			onlineSet[id.String()] = true
		}
	}

	participants := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		pid := uuid.UUID(p.ID.Bytes).String()
		entry := map[string]any{
			"id":          pid,
			"displayName": p.DisplayName,
			"org":         p.Org,
			"role":        p.Role,
			"callsign":    p.Callsign,
			"joinedAt":    p.JoinedAt.Time.UTC(),
			"online":      onlineSet[pid],
		}
		if p.LeftAt.Valid {
			entry["leftAt"] = p.LeftAt.Time.UTC()
		}
		if p.RemovedAt.Valid {
			entry["removedAt"] = p.RemovedAt.Time.UTC()
		}
		participants = append(participants, entry)
	}

	now := time.Now().UTC()
	posRows, err := q.LatestPositionsByIncident(ctx, incPG)
	if err != nil {
		h.logger.Error("snapshot positions failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load positions.")
		return
	}
	positions := make([]map[string]any, 0, len(posRows))
	for _, p := range posRows {
		pid := uuid.UUID(p.ParticipantID.Bytes).String()
		obs := p.ObservedAt.Time.UTC()
		ageMs := now.Sub(obs).Milliseconds()
		if ageMs < 0 {
			ageMs = 0
		}
		entry := map[string]any{
			"participantId": pid,
			"lat":           p.Lat,
			"lon":           p.Lon,
			"source":        p.Source,
			"observedAt":    obs,
			"ageMs":         ageMs,
		}
		if p.AccuracyM.Valid {
			entry["accuracyM"] = p.AccuracyM.Float32
		}
		if p.HeadingDeg.Valid {
			entry["headingDeg"] = p.HeadingDeg.Float32
		}
		positions = append(positions, entry)
	}

	var ended *time.Time
	if inc.EndedAt.Valid {
		t := inc.EndedAt.Time.UTC()
		ended = &t
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"seq":        inc.LastSeq,
		"serverTime": now.UnixMilli(),
		"incident": map[string]any{
			"id":        uuid.UUID(inc.ID.Bytes).String(),
			"title":     inc.Title,
			"kind":      inc.Kind,
			"siteId":    inc.SiteID,
			"status":    inc.Status,
			"startedAt": inc.StartedAt.Time.UTC(),
			"endedAt":   ended,
		},
		"participants": participants,
		"positions":    positions,
	})
}
