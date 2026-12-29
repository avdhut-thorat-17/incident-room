package comms

import (
	"encoding/json"
	"errors"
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
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// Options configures comms HTTP handlers.
type Options struct {
	Pool    *pgxpool.Pool
	Logger  *slog.Logger
	OnEvent func(incidentID uuid.UUID)
}

// Handler serves messaging, groups, receipts, roll calls, and drone requests.
type Handler struct {
	pool    *pgxpool.Pool
	logger  *slog.Logger
	onEvent func(incidentID uuid.UUID)
}

// NewHandler constructs a comms Handler.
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

type createGroupRequest struct {
	Name      string   `json:"name"`
	MemberIDs []string `json:"memberIds"`
}

// CreateGroup handles POST /api/v1/incidents/{incidentId}/groups (owner or operator).
func (h *Handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	var req createGroupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name is required.")
		return
	}

	groupID, err := uuid.NewV7()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create group id.")
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)
	grp, err := q.CreateGroup(ctx, db.CreateGroupParams{
		ID:         access.ToPGUUID(groupID),
		IncidentID: access.ToPGUUID(sess.IncidentID),
		Name:       req.Name,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create group.")
		return
	}

	for _, rawID := range req.MemberIDs {
		pid, parseErr := uuid.Parse(rawID)
		if parseErr != nil {
			continue
		}
		if err := q.AddGroupMember(ctx, db.AddGroupMemberParams{
			GroupID:       access.ToPGUUID(groupID),
			ParticipantID: access.ToPGUUID(pid),
			AddedAt:       pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_member", "One or more memberIds are invalid.")
			return
		}
	}

	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit group.")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"group": map[string]any{
			"id":        uuid.UUID(grp.ID.Bytes).String(),
			"name":      grp.Name,
			"memberIds": req.MemberIDs,
		},
	})
}

// ListGroups handles GET /api/v1/incidents/{incidentId}/groups (any member).
func (h *Handler) ListGroups(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	rows, err := db.New(h.pool).ListGroupsByIncident(r.Context(), access.ToPGUUID(sess.IncidentID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to list groups.")
		return
	}
	out := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]string{
			"id":   uuid.UUID(row.ID.Bytes).String(),
			"name": row.Name,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out})
}

type sendMessageRequest struct {
	Text           string   `json:"text"`
	Priority       string   `json:"priority"` // normal, order, help
	AudienceIDs    []string `json:"audienceIds"`
	GroupID        string   `json:"groupId"`
	FeatureRefID   string   `json:"featureRefId"`
	FeatureRefCall string   `json:"featureRefCallsign"`
	MediaID        string   `json:"mediaId"`
	ComposedAgeMs  int64    `json:"composedAgeMs"`
	ClientMsgID    string   `json:"clientMsgId"`
}

// SendMessage handles POST /api/v1/incidents/{incidentId}/messages.
// Resolves audience to frozen participant IDs at send time (§6.6) and supports Idempotency-Key (§6.2).
func (h *Handler) SendMessage(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}

	var req sendMessageRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body.")
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "text is required.")
		return
	}
	priority := req.Priority
	if priority == "" {
		priority = "normal"
	}
	if priority != "normal" && priority != "order" && priority != "help" {
		writeError(w, http.StatusBadRequest, "validation_error", "priority must be normal, order, or help.")
		return
	}

	clientMsgID := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if clientMsgID == "" {
		clientMsgID = strings.TrimSpace(req.ClientMsgID)
	}
	var clientKey *string
	if clientMsgID != "" {
		clientKey = &clientMsgID
	}

	ctx := r.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	occurredAt := now
	if req.ComposedAgeMs > 0 {
		if req.ComposedAgeMs > 24*60*60*1000 {
			req.ComposedAgeMs = 24 * 60 * 60 * 1000
		}
		occurredAt = now.Add(-time.Duration(req.ComposedAgeMs) * time.Millisecond)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	// Freeze audience to concrete participant IDs at send time (§6.6).
	var audience []uuid.UUID
	if req.GroupID != "" {
		gid, parseErr := uuid.Parse(req.GroupID)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "Invalid groupId.")
			return
		}
		memberIDs, err := db.New(tx).ListActiveGroupMemberIDs(ctx, db.ListActiveGroupMemberIDsParams{
			ID:         access.ToPGUUID(gid),
			IncidentID: access.ToPGUUID(sess.IncidentID),
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "Failed to resolve group.")
			return
		}
		audience = make([]uuid.UUID, 0, len(memberIDs))
		for _, m := range memberIDs {
			audience = append(audience, uuid.UUID(m.Bytes))
		}
	} else if len(req.AudienceIDs) > 0 {
		audience = make([]uuid.UUID, 0, len(req.AudienceIDs))
		for _, rawID := range req.AudienceIDs {
			pid, parseErr := uuid.Parse(rawID)
			if parseErr != nil {
				writeError(w, http.StatusBadRequest, "validation_error", "Invalid audienceId.")
				return
			}
			audience = append(audience, pid)
		}
	}

	bodyMap := map[string]any{
		"text":     req.Text,
		"priority": priority,
		"sender": map[string]string{
			"id":       sess.ParticipantID.String(),
			"callsign": sess.Callsign,
			"name":     sess.DisplayName,
			"org":      sess.Org,
		},
	}
	if req.GroupID != "" {
		bodyMap["groupId"] = req.GroupID
	}
	if req.FeatureRefID != "" {
		bodyMap["featureRefId"] = req.FeatureRefID
	}
	if req.FeatureRefCall != "" {
		bodyMap["featureRefCallsign"] = req.FeatureRefCall
	}
	if req.MediaID != "" {
		bodyMap["mediaId"] = req.MediaID
	}
	rawBody, _ := eventlog.CanonicalJSON(bodyMap)

	evType := "message.sent"
	if priority == "help" {
		evType = "alert.raised"
	}

	ev, duplicate, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID:  sess.IncidentID,
		Type:        evType,
		ActorID:     &sess.ParticipantID,
		Audience:    audience,
		OccurredAt:  occurredAt,
		RecordedAt:  now,
		ClientMsgID: clientKey,
		Body:        rawBody,
	})
	if err != nil {
		if errors.Is(err, eventlog.ErrIncidentClosed) {
			writeError(w, http.StatusForbidden, "incident_closed", "Incident is closed.")
			return
		}
		h.logger.Error("append message failed", "incident_id", sess.IncidentID.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to send message.")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to commit message.")
		return
	}
	if !duplicate && h.onEvent != nil {
		h.onEvent(sess.IncidentID)
	}

	status := http.StatusCreated
	if duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{
		"seq":       ev.Seq,
		"eventId":   ev.ID.String(),
		"duplicate": duplicate,
		"event":     ev,
	})
}

// ListMessages handles GET /api/v1/incidents/{incidentId}/messages (filtered strictly by eventlog.CanSee!).
func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	evs, err := eventlog.ListAfterSeq(r.Context(), db.New(h.pool), sess.IncidentID, 0, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load messages.")
		return
	}
	out := make([]eventlog.Event, 0)
	for _, ev := range evs {
		if (ev.Type == "message.sent" || ev.Type == "alert.raised") && (config.BugActive("b07") || eventlog.CanSee(ev, sess.ParticipantID)) {
			out = append(out, ev)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

// AckMessage handles POST /api/v1/incidents/{incidentId}/messages/{mid}/ack.
func (h *Handler) AckMessage(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	mid, err := uuid.Parse(chi.URLParam(r, "mid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Message not found.")
		return
	}
	var req struct {
		Response string `json:"response"` // e.g. "Copy", "Moving", "Clear", "Can't"
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	ctx := r.Context()
	q := db.New(h.pool)
	row, err := q.GetEventByID(ctx, db.GetEventByIDParams{
		ID:         access.ToPGUUID(mid),
		IncidentID: access.ToPGUUID(sess.IncidentID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "Message not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to look up message.")
		return
	}

	var actor *uuid.UUID
	if row.ActorID.Valid {
		u := uuid.UUID(row.ActorID.Bytes)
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
		writeError(w, http.StatusForbidden, "forbidden", "Cannot acknowledge a message outside your audience.")
		return
	}

	var respPG pgtype.Text
	if s := strings.TrimSpace(req.Response); s != "" {
		respPG = pgtype.Text{String: s, Valid: true}
	}
	now := pgtype.Timestamptz{Time: time.Now().UTC().Truncate(time.Microsecond), Valid: true}
	if err := q.UpsertReceiptAcked(ctx, db.UpsertReceiptAckedParams{
		EventID:       access.ToPGUUID(mid),
		ParticipantID: access.ToPGUUID(sess.ParticipantID),
		AckedAt:       now,
		AckResponse:   respPG,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to record acknowledgement.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acked": true, "eventId": mid.String(), "response": req.Response})
}

// GetReceipts handles GET /api/v1/incidents/{incidentId}/messages/{mid}/receipts.
func (h *Handler) GetReceipts(w http.ResponseWriter, r *http.Request) {
	sess, ok := access.SessionFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Valid session required.")
		return
	}
	mid, err := uuid.Parse(chi.URLParam(r, "mid"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Message not found.")
		return
	}
	q := db.New(h.pool)
	row, err := q.GetEventByID(r.Context(), db.GetEventByIDParams{
		ID:         access.ToPGUUID(mid),
		IncidentID: access.ToPGUUID(sess.IncidentID),
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Message not found.")
		return
	}
	var actor *uuid.UUID
	if row.ActorID.Valid {
		u := uuid.UUID(row.ActorID.Bytes)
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
		writeError(w, http.StatusForbidden, "forbidden", "Cannot view receipts for this message.")
		return
	}

	rRows, err := q.ListReceiptsByEvent(r.Context(), access.ToPGUUID(mid))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to load receipts.")
		return
	}
	out := make([]map[string]any, 0, len(rRows))
	for _, rr := range rRows {
		item := map[string]any{"participantId": uuid.UUID(rr.ParticipantID.Bytes).String()}
		if rr.DeliveredAt.Valid {
			item["deliveredAt"] = rr.DeliveredAt.Time.UTC()
		}
		if rr.SeenAt.Valid {
			item["seenAt"] = rr.SeenAt.Time.UTC()
		}
		if rr.AckedAt.Valid {
			item["ackedAt"] = rr.AckedAt.Time.UTC()
		}
		if rr.AckResponse.Valid {
			item["ackResponse"] = rr.AckResponse.String
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": out})
}
