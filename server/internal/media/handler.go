package media

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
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

const (
	// MaxUploadBytes caps media uploads (§9.1).
	MaxUploadBytes = 10 << 20 // 10 MiB
)

var allowedMIME = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"audio/ogg":  true,
	"audio/webm": true,
	"audio/mp4":  true,
	"video/webm": true,
	"video/mp4":  true,
}

var allowedKinds = map[string]bool{
	"photo":          true,
	"voice":          true,
	"clip":           true,
	"drone_keyframe": true,
}

// IsAllowedMIME checks sniffed MIME types, explicitly rejecting SVG and HTML (§9.1).
func IsAllowedMIME(mime string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	return allowedMIME[base]
}

// StoreHandlerOptions configures authorised media upload and download handlers.
type StoreHandlerOptions struct {
	Pool    *pgxpool.Pool
	Blobs   BlobStore
	Logger  *slog.Logger
	OnEvent func(incidentID uuid.UUID)
}

// StoreHandler serves POST /media and GET /media/{mid} (§7, §9.1).
type StoreHandler struct {
	pool    *pgxpool.Pool
	blobs   BlobStore
	logger  *slog.Logger
	onEvent func(incidentID uuid.UUID)
}

// NewStoreHandler constructs a StoreHandler.
func NewStoreHandler(opts StoreHandlerOptions) *StoreHandler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &StoreHandler{
		pool:    opts.Pool,
		blobs:   opts.Blobs,
		logger:  logger,
		onEvent: opts.OnEvent,
	}
}

// Upload handles POST /api/v1/incidents/{incidentId}/media (multipart/form-data).
func (h *StoreHandler) Upload(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthorized", "message": "Valid session required."}})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "Upload exceeds 10 MB limit."}})
		return
	}

	kind := strings.TrimSpace(r.FormValue("kind"))
	if !allowedKinds[kind] {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "validation_error", "message": "Invalid media kind."}})
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "missing_file", "message": "file field is required."}})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, MaxUploadBytes+1))
	if err != nil || int64(len(data)) > MaxUploadBytes || len(data) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_file", "message": "File must be non-empty and under 10 MB."}})
		return
	}

	// Sniff actual bytes — never trust client Content-Type header (§9.1).
	sniffed := http.DetectContentType(data)
	if !IsAllowedMIME(sniffed) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": map[string]string{"code": "unsupported_media", "message": "File type is not allowed (SVG and HTML are rejected)."}})
		return
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(sniffed, ";")[0]))
	sum := sha256.Sum256(data)

	mediaID, err := uuid.NewV7()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Failed to generate id."}})
		return
	}
	storageKey := mediaID.String()

	ctx := r.Context()
	n, err := h.blobs.Put(ctx, storageKey, bytes.NewReader(data))
	if err != nil {
		h.logger.Error("blob put failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeJSON(w, http.StatusInsufficientStorage, map[string]any{"error": map[string]string{"code": "storage_error", "message": "Could not store uploaded file."}})
		return
	}

	var latPG, lonPG pgtype.Float8
	if s := strings.TrimSpace(r.FormValue("lat")); s != "" {
		if v, parseErr := strconv.ParseFloat(s, 64); parseErr == nil && v >= -90 && v <= 90 {
			latPG = pgtype.Float8{Float64: v, Valid: true}
		}
	}
	if s := strings.TrimSpace(r.FormValue("lon")); s != "" {
		if v, parseErr := strconv.ParseFloat(s, 64); parseErr == nil && v >= -180 && v <= 180 {
			lonPG = pgtype.Float8{Float64: v, Valid: true}
		}
	}
	var hdgPG pgtype.Float4
	if s := strings.TrimSpace(r.FormValue("headingDeg")); s != "" {
		if v, parseErr := strconv.ParseFloat(s, 32); parseErr == nil && v >= 0 && v <= 360 {
			hdgPG = pgtype.Float4{Float32: float32(v), Valid: true}
		}
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		_ = h.blobs.Delete(ctx, storageKey)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Database unavailable."}})
		return
	}
	defer tx.Rollback(ctx)

	var insertErr error
	if latPG.Valid && lonPG.Valid {
		_, insertErr = db.New(tx).InsertMediaWithLocation(ctx, db.InsertMediaWithLocationParams{
			ID:         access.ToPGUUID(mediaID),
			IncidentID: access.ToPGUUID(sess.IncidentID),
			UploaderID: access.ToPGUUID(sess.ParticipantID),
			Kind:       kind,
			Mime:       mime,
			Bytes:      n,
			Sha256:     sum[:],
			StorageKey: storageKey,
			CapturedAt: pgtype.Timestamptz{Time: now, Valid: true},
			Column11:   lonPG.Float64,
			Column12:   latPG.Float64,
			HeadingDeg: hdgPG,
		})
	} else {
		_, insertErr = db.New(tx).InsertMedia(ctx, db.InsertMediaParams{
			ID:         access.ToPGUUID(mediaID),
			IncidentID: access.ToPGUUID(sess.IncidentID),
			UploaderID: access.ToPGUUID(sess.ParticipantID),
			Kind:       kind,
			Mime:       mime,
			Bytes:      n,
			Sha256:     sum[:],
			StorageKey: storageKey,
			CapturedAt: pgtype.Timestamptz{Time: now, Valid: true},
			HeadingDeg: hdgPG,
		})
	}
	if insertErr != nil {
		_ = h.blobs.Delete(ctx, storageKey)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Failed to record media."}})
		return
	}

	evBody, _ := eventlog.CanonicalJSON(map[string]any{
		"mediaId": mediaID.String(),
		"kind":    kind,
		"mime":    mime,
		"bytes":   n,
	})
	ev, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: sess.IncidentID,
		Type:       "media.shared",
		ActorID:    &sess.ParticipantID,
		RecordedAt: now,
		Body:       evBody,
	})
	if err != nil {
		_ = h.blobs.Delete(ctx, storageKey)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Failed to record media event."}})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		_ = h.blobs.Delete(ctx, storageKey)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Failed to commit media."}})
		return
	}
	if h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"seq": ev.Seq,
		"media": map[string]any{
			"id":         mediaID.String(),
			"kind":       kind,
			"mime":       mime,
			"bytes":      n,
			"capturedAt": now,
		},
	})
}

// Download handles GET /api/v1/incidents/{incidentId}/media/{mid} (authorised, audience-checked, nosniff).
func (h *StoreHandler) Download(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"code": "unauthorized", "message": "Valid session required."}})
		return
	}
	mid, err := uuid.Parse(chi.URLParam(r, "mid"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "Media not found."}})
		return
	}

	row, err := db.New(h.pool).GetMediaByID(r.Context(), db.GetMediaByIDParams{
		ID:         access.ToPGUUID(mid),
		IncidentID: access.ToPGUUID(sess.IncidentID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "Media not found."}})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]string{"code": "internal_error", "message": "Failed to load media."}})
		return
	}

	// Single CanSee visibility check (§6.6).
	var actor *uuid.UUID
	if row.UploaderID.Valid {
		u := uuid.UUID(row.UploaderID.Bytes)
		actor = &u
	}
	var aud []uuid.UUID
	if row.Audience != nil {
		aud = make([]uuid.UUID, len(row.Audience))
		for i, a := range row.Audience {
			aud[i] = uuid.UUID(a.Bytes)
		}
	}
	if !eventlog.CanSee(eventlog.Event{ActorID: actor, Audience: aud}, sess.ParticipantID) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]string{"code": "forbidden", "message": "You do not have access to this media."}})
		return
	}

	rc, err := h.blobs.Open(r.Context(), row.StorageKey)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "Media blob not found."}})
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", row.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}
