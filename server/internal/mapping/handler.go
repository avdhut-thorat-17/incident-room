package mapping

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// Options configures mapping handlers.
type Options struct {
	Pool    *pgxpool.Pool
	Logger  *slog.Logger
	OnEvent func(incidentID uuid.UUID)
}

// Handler serves versioned map feature endpoints.
type Handler struct {
	pool    *pgxpool.Pool
	logger  *slog.Logger
	onEvent func(incidentID uuid.UUID)
}

// NewHandler constructs a mapping Handler.
func NewHandler(opts Options) *Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		pool:    opts.Pool,
		logger:  logger,
		onEvent: opts.OnEvent,
	}
}

var allowedKinds = map[string]string{
	"incident_area": "A",
	"no_go":         "Z",
	"hazard":        "H",
	"staging":       "S",
	"search_sector": "R",
	"person":        "P",
	"poi":           "M",
}

type featureDTO struct {
	ID           string          `json:"id"`
	Version      int32           `json:"version"`
	Kind         string          `json:"kind"`
	Callsign     string          `json:"callsign"`
	Label        string          `json:"label"`
	Geom         json.RawMessage `json:"geom"`
	Status       *string         `json:"status,omitempty"`
	CreatedBy     *string         `json:"createdBy,omitempty"`
	AssignedGroup *string         `json:"assignedGroup,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	SupersededAt  *time.Time      `json:"supersededAt,omitempty"`
}

type createFeatureRequest struct {
	Kind        string          `json:"kind"`
	Label       string          `json:"label"`
	Geom        json.RawMessage `json:"geom"`
	Status      string          `json:"status"`
	ClientMsgID string          `json:"clientMsgId"`
}

type updateFeatureRequest struct {
	Label       *string         `json:"label"`
	Geom        json.RawMessage `json:"geom"`
	Status      *string         `json:"status"`
	ClientMsgID string          `json:"clientMsgId"`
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

func validGeomJSON(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var g map[string]any
	if err := json.Unmarshal(raw, &g); err != nil {
		return false
	}
	_, hasType := g["type"].(string)
	_, hasCoords := g["coordinates"]
	return hasType && hasCoords
}

// CreateFeature handles POST /api/v1/incidents/{incidentId}/features.
func (h *Handler) CreateFeature(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req createFeatureRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}

	prefix, validKind := allowedKinds[req.Kind]
	if !validKind {
		writeError(w, http.StatusBadRequest, "validation_error", "Unsupported feature kind.")
		return
	}
	req.Label = strings.TrimSpace(req.Label)
	if req.Label == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "label is required.")
		return
	}
	if !validGeomJSON(req.Geom) {
		writeError(w, http.StatusBadRequest, "validation_error", "geom must be a valid GeoJSON geometry.")
		return
	}

	featID, err := uuid.NewV7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create feature.")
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
	incPG := access.ToPGUUID(sess.IncidentID)
	count, err := q.CountDistinctFeaturesByPrefix(ctx, db.CountDistinctFeaturesByPrefixParams{
		IncidentID: incPG,
		Callsign:   prefix + "%",
	})
	if err != nil {
		h.logger.Error("count features failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to assign callsign.")
		return
	}
	callsign := fmt.Sprintf("%s%d", prefix, count+1)

	var statusPG pgtype.Text
	if req.Status != "" {
		statusPG = pgtype.Text{String: req.Status, Valid: true}
	}

	row, err := q.InsertMapFeature(ctx, db.InsertMapFeatureParams{
		ID:         access.ToPGUUID(featID),
		Version:    1,
		IncidentID: incPG,
		Kind:       req.Kind,
		Callsign:   callsign,
		Label:      req.Label,
		Column7:    string(req.Geom),
		Status:     statusPG,
		CreatedBy:  access.ToPGUUID(sess.ParticipantID),
		CreatedAt:  pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		h.logger.Error("insert map feature failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusBadRequest, "invalid_geometry", "Could not store geometry.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"featureId": featID.String(),
		"version":   1,
		"kind":      req.Kind,
		"callsign":  callsign,
		"label":     req.Label,
		"geom":      json.RawMessage(row.GeomJson),
	})
	var clientKey *string
	if k := strings.TrimSpace(req.ClientMsgID); k != "" {
		clientKey = &k
	}
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID:  sess.IncidentID,
		Type:        "feature.created",
		ActorID:     &sess.ParticipantID,
		RecordedAt:  now,
		ClientMsgID: clientKey,
		Body:        evBody,
	})
	if err != nil {
		h.logger.Error("append feature.created failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record feature.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit feature.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"seq":     ev.Seq,
		"feature": toFeatureDTO(row.ID, row.Version, row.Kind, row.Callsign, row.Label, row.GeomJson, row.Status, row.CreatedBy, row.CreatedAt, row.SupersededAt),
	})
}

// UpdateFeature handles PATCH /api/v1/incidents/{incidentId}/features/{featureId}.
// Creates version n+1 and supersedes version n atomically (§6.11).
func (h *Handler) UpdateFeature(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	featID, err := uuid.Parse(chi.URLParam(r, "featureId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Feature not found.")
		return
	}

	var req updateFeatureRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	if len(req.Geom) > 0 && !validGeomJSON(req.Geom) {
		writeError(w, http.StatusBadRequest, "validation_error", "geom must be a valid GeoJSON geometry.")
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
	incPG := access.ToPGUUID(sess.IncidentID)
	prev, err := q.GetLatestFeature(ctx, db.GetLatestFeatureParams{
		ID:         access.ToPGUUID(featID),
		IncidentID: incPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Active feature not found.")
			return
		}
		h.logger.Error("get latest feature failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load feature.")
		return
	}

	if err := q.SupersedeFeatureVersion(ctx, db.SupersedeFeatureVersionParams{
		ID:           prev.ID,
		Version:      prev.Version,
		SupersededAt: pgtype.Timestamptz{Time: now, Valid: true},
		IncidentID:   incPG,
	}); err != nil {
		h.logger.Error("supersede feature failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to update feature.")
		return
	}

	label := prev.Label
	if req.Label != nil {
		if trimmed := strings.TrimSpace(*req.Label); trimmed != "" {
			label = trimmed
		}
	}
	geomStr := prev.GeomJson
	if len(req.Geom) > 0 {
		geomStr = string(req.Geom)
	}
	statusPG := prev.Status
	if req.Status != nil {
		statusPG = pgtype.Text{String: *req.Status, Valid: *req.Status != ""}
	}

	nextVersion := prev.Version + 1
	inserted, err := q.InsertMapFeature(ctx, db.InsertMapFeatureParams{
		ID:            prev.ID,
		Version:       nextVersion,
		IncidentID:    incPG,
		Kind:          prev.Kind,
		Callsign:      prev.Callsign,
		Label:         label,
		Column7:       geomStr,
		Status:        statusPG,
		AssignedGroup: prev.AssignedGroup,
		CreatedBy:     access.ToPGUUID(sess.ParticipantID),
		CreatedAt:     pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		h.logger.Error("insert updated feature failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusBadRequest, "invalid_geometry", "Could not store updated geometry.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"featureId":   featID.String(),
		"version":     nextVersion,
		"prevVersion": prev.Version,
		"kind":        inserted.Kind,
		"callsign":    inserted.Callsign,
		"label":       inserted.Label,
		"geom":        json.RawMessage(inserted.GeomJson),
	})
	var clientKey *string
	if k := strings.TrimSpace(req.ClientMsgID); k != "" {
		clientKey = &k
	}
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID:  sess.IncidentID,
		Type:        "feature.updated",
		ActorID:     &sess.ParticipantID,
		RecordedAt:  now,
		ClientMsgID: clientKey,
		Body:        evBody,
	})
	if err != nil {
		h.logger.Error("append feature.updated failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record feature update.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit feature update.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"seq":     ev.Seq,
		"feature": toFeatureDTO(inserted.ID, inserted.Version, inserted.Kind, inserted.Callsign, inserted.Label, inserted.GeomJson, inserted.Status, inserted.CreatedBy, inserted.CreatedAt, inserted.SupersededAt),
	})
}

// DeleteFeature handles DELETE /api/v1/incidents/{incidentId}/features/{featureId}.
// Soft-removes the active version by setting superseded_at and appending feature.removed.
func (h *Handler) DeleteFeature(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	featID, err := uuid.Parse(chi.URLParam(r, "featureId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Feature not found.")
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
	incPG := access.ToPGUUID(sess.IncidentID)
	prev, err := q.GetLatestFeature(ctx, db.GetLatestFeatureParams{
		ID:         access.ToPGUUID(featID),
		IncidentID: incPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Active feature not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load feature.")
		return
	}

	if err := q.SupersedeFeatureVersion(ctx, db.SupersedeFeatureVersionParams{
		ID:           prev.ID,
		Version:      prev.Version,
		SupersededAt: pgtype.Timestamptz{Time: now, Valid: true},
		IncidentID:   incPG,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to remove feature.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"featureId": featID.String(),
		"version":   prev.Version,
		"kind":      prev.Kind,
		"callsign":  prev.Callsign,
		"label":     prev.Label,
	})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "feature.removed",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       evBody,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record feature removal.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit feature removal.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": ev.Seq, "removed": true})
}

// ListFeatures handles GET /api/v1/incidents/{incidentId}/features (any member).
// Also returns recently superseded versions (last 60 s) so clients can render dashed old outlines (§6.11).
func (h *Handler) ListFeatures(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	q := db.New(h.pool)
	incPG := access.ToPGUUID(sess.IncidentID)
	rows, err := q.ListActiveFeaturesByIncident(r.Context(), incPG)
	if err != nil {
		h.logger.Error("list features failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list features.")
		return
	}

	out := make([]featureDTO, 0, len(rows))
	for _, row := range rows {
		dto := toFeatureDTO(row.ID, row.Version, row.Kind, row.Callsign, row.Label, row.GeomJson, row.Status, row.CreatedBy, row.CreatedAt, row.SupersededAt)
		if row.AssignedGroup.Valid {
			g := uuid.UUID(row.AssignedGroup.Bytes).String()
			dto.AssignedGroup = &g
		}
		out = append(out, dto)
	}

	since := pgtype.Timestamptz{Time: time.Now().UTC().Add(-60 * time.Second), Valid: true}
	oldRows, err := q.ListRecentlySupersededFeatures(r.Context(), db.ListRecentlySupersededFeaturesParams{
		IncidentID:   incPG,
		SupersededAt: since,
	})
	superseded := make([]featureDTO, 0)
	if err == nil {
		for _, row := range oldRows {
			superseded = append(superseded, toFeatureDTO(row.ID, row.Version, row.Kind, row.Callsign, row.Label, row.GeomJson, row.Status, row.CreatedBy, row.CreatedAt, row.SupersededAt))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"features": out, "superseded": superseded})
}

func toFeatureDTO(
	id pgtype.UUID, version int32, kind, callsign, label, geomJSON string,
	status pgtype.Text, createdBy pgtype.UUID, createdAt, supersededAt pgtype.Timestamptz,
) featureDTO {
	dto := featureDTO{
		ID:        uuid.UUID(id.Bytes).String(),
		Version:   version,
		Kind:      kind,
		Callsign:  callsign,
		Label:     label,
		Geom:      json.RawMessage(geomJSON),
		CreatedAt: createdAt.Time.UTC(),
	}
	if status.Valid {
		s := status.String
		dto.Status = &s
	}
	if createdBy.Valid {
		s := uuid.UUID(createdBy.Bytes).String()
		dto.CreatedBy = &s
	}
	if supersededAt.Valid {
		t := supersededAt.Time.UTC()
		dto.SupersededAt = &t
	}
	return dto
}

// AssignGroup handles PATCH /api/v1/incidents/{incidentId}/features/{featureId}/assign (ActionEditZones).
func (h *Handler) AssignGroup(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	featID, err := uuid.Parse(chi.URLParam(r, "featureId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Feature not found.")
		return
	}

	var req struct {
		GroupID *string `json:"groupId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	var groupPG pgtype.UUID
	if req.GroupID != nil && *req.GroupID != "" {
		gid, parseErr := uuid.Parse(*req.GroupID)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "Invalid groupId.")
			return
		}
		groupPG = access.ToPGUUID(gid)
	}

	ctx := r.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	row, err := db.New(tx).AssignFeatureGroup(ctx, db.AssignFeatureGroupParams{
		ID:            access.ToPGUUID(featID),
		IncidentID:    access.ToPGUUID(sess.IncidentID),
		AssignedGroup: groupPG,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Active feature not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to assign group.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"featureId":     featID.String(),
		"assignedGroup": req.GroupID,
		"callsign":      row.Callsign,
	})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "feature.status_changed",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       evBody,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record assignment.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit assignment.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}
	dto := toFeatureDTO(row.ID, row.Version, row.Kind, row.Callsign, row.Label, row.GeomJson, row.Status, row.CreatedBy, row.CreatedAt, row.SupersededAt)
	if row.AssignedGroup.Valid {
		g := uuid.UUID(row.AssignedGroup.Bytes).String()
		dto.AssignedGroup = &g
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": ev.Seq, "feature": dto})
}
