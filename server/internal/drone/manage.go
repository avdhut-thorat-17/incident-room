package drone

import (
	"bytes"
	"context"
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

type attachDroneRequest struct {
	ExternalID  string            `json:"externalId"`
	Name        string            `json:"name"`
	Profile     string            `json:"profile"`
	Descriptors []FieldDescriptor `json:"descriptors"`
}

type droneDTO struct {
	ID          string          `json:"id"`
	ExternalID  string          `json:"externalId"`
	Name        string          `json:"name"`
	Descriptors json.RawMessage `json:"descriptors"`
	AttachedAt  time.Time       `json:"attachedAt"`
	DetachedAt  *time.Time      `json:"detachedAt,omitempty"`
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

// AttachDrone handles POST /api/v1/incidents/{incidentId}/drones (owner or operator).
func (h *Handler) AttachDrone(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req attachDroneRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	req.ExternalID = strings.TrimSpace(req.ExternalID)
	req.Name = strings.TrimSpace(req.Name)
	if req.ExternalID == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "externalId and name are required.")
		return
	}
	if req.Profile == "" {
		req.Profile = req.ExternalID
	}
	if req.Descriptors == nil {
		req.Descriptors = []FieldDescriptor{}
	}
	descJSON, _ := json.Marshal(req.Descriptors)

	droneID, err := uuid.NewV7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create drone id.")
		return
	}
	ingestToken, err := h.tokens.Issue(sess.IncidentID, droneID, req.ExternalID, 6*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to issue ingest token.")
		return
	}

	ctx := r.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.tokens.RevokeByDrone(droneID)
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	row, err := db.New(tx).InsertDrone(ctx, db.InsertDroneParams{
		ID:          access.ToPGUUID(droneID),
		IncidentID:  access.ToPGUUID(sess.IncidentID),
		ExternalID:  req.ExternalID,
		Name:        req.Name,
		Column5:     descJSON,
		AttachedAt:  pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		h.tokens.RevokeByDrone(droneID)
		h.logger.Error("insert drone failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to attach drone.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"droneId":    droneID.String(),
		"externalId": row.ExternalID,
		"name":       row.Name,
	})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "drone.attached",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       evBody,
	})
	if err != nil {
		h.tokens.RevokeByDrone(droneID)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record drone attachment.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		h.tokens.RevokeByDrone(droneID)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit drone attachment.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	simStarted := false
	if h.simBaseURL != "" && h.simSecret != "" {
		if startErr := h.startSimSession(ctx, droneID.String(), sess.IncidentID.String(), ingestToken, req.Profile); startErr != nil {
			h.logger.Warn("failed to start simulator session", "drone_id", droneID.String(), "err", startErr)
		} else {
			simStarted = true
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"seq":        ev.Seq,
		"drone":      toDroneDTO(row),
		"simStarted": simStarted,
	})
}

// DetachDrone handles DELETE /api/v1/incidents/{incidentId}/drones/{droneId} (owner or operator).
func (h *Handler) DetachDrone(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	droneID, err := uuid.Parse(chi.URLParam(r, "droneId"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Drone not found.")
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

	row, err := db.New(tx).DetachDrone(ctx, db.DetachDroneParams{
		ID:         access.ToPGUUID(droneID),
		IncidentID: access.ToPGUUID(sess.IncidentID),
		DetachedAt: pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Attached drone not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to detach drone.")
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"droneId":    droneID.String(),
		"externalId": row.ExternalID,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "drone.detached",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       evBody,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record detachment.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit detachment.")
		return
	}

	h.tokens.RevokeByDrone(droneID)
	if h.simBaseURL != "" && h.simSecret != "" {
		_ = h.stopSimSession(ctx, droneID.String())
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusOK, map[string]any{"drone": toDroneDTO(row)})
}

// ListDrones handles GET /api/v1/incidents/{incidentId}/drones (any member).
func (h *Handler) ListDrones(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	rows, err := db.New(h.pool).ListDronesByIncident(r.Context(), access.ToPGUUID(sess.IncidentID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list drones.")
		return
	}
	out := make([]droneDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDroneDTO(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{"drones": out})
}

func (h *Handler) startSimSession(ctx context.Context, sessionID, incidentID, ingestToken, profile string) error {
	payload, _ := json.Marshal(map[string]string{
		"id":          sessionID,
		"incidentId":  incidentID,
		"ingestUrl":   h.ingestWSURL,
		"ingestToken": ingestToken,
		"profile":     profile,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.simBaseURL+"/sessions", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+h.simSecret)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return errors.New("simulator rejected session start")
	}
	return nil
}

func (h *Handler) stopSimSession(ctx context.Context, sessionID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, h.simBaseURL+"/sessions/"+sessionID, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+h.simSecret)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func toDroneDTO(row db.Drone) droneDTO {
	dto := droneDTO{
		ID:          uuid.UUID(row.ID.Bytes).String(),
		ExternalID:  row.ExternalID,
		Name:        row.Name,
		Descriptors: json.RawMessage(row.Descriptors),
		AttachedAt:  row.AttachedAt.Time.UTC(),
	}
	if row.DetachedAt.Valid {
		t := row.DetachedAt.Time.UTC()
		dto.DetachedAt = &t
	}
	return dto
}
