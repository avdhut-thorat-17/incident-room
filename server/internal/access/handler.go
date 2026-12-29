package access

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// Options configures access HTTP handlers.
type Options struct {
	Pool          *pgxpool.Pool
	Logger        *slog.Logger
	OperatorKey   string
	PublicBaseURL string
	CookieSecure  bool
	SessionTTL    time.Duration
	OnEvent       func(incidentID uuid.UUID)
	OnDisconnect  func(incidentID, participantID uuid.UUID, reason string)
	OnlineList    func(incidentID uuid.UUID) []uuid.UUID
}

// Handler serves incident access endpoints.
type Handler struct {
	pool          *pgxpool.Pool
	logger        *slog.Logger
	operatorKey   string
	publicBaseURL string
	cookieSecure  bool
	sessionTTL    time.Duration
	onEvent       func(incidentID uuid.UUID)
	onDisconnect  func(incidentID, participantID uuid.UUID, reason string)
	onlineList    func(incidentID uuid.UUID) []uuid.UUID
}

// NewHandler constructs an access Handler.
func NewHandler(opts Options) *Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ttl := opts.SessionTTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Handler{
		pool:          opts.Pool,
		logger:        logger,
		operatorKey:   opts.OperatorKey,
		publicBaseURL: strings.TrimRight(opts.PublicBaseURL, "/"),
		cookieSecure:  opts.CookieSecure,
		sessionTTL:    ttl,
		onEvent:       opts.OnEvent,
		onDisconnect:  opts.OnDisconnect,
		onlineList:    opts.OnlineList,
	}
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorEnvelope{Error: apiError{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON request body.")
		return false
	}
	return true
}

// RequireOperatorKey validates the operator bearer token for privileged endpoints.
func (h *Handler) RequireOperatorKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := ExtractBearerToken(r)
		if !ok || !OperatorKeyValid(token, h.operatorKey) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Valid operator key required.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type createIncidentRequest struct {
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	SiteID    string `json:"siteId"`
	OwnerName string `json:"ownerName"`
	OwnerOrg  string `json:"ownerOrg"`
}

type incidentDTO struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Kind      string     `json:"kind"`
	SiteID    string     `json:"siteId"`
	Status    string     `json:"status"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
}

type participantDTO struct {
	ID          string     `json:"id"`
	DisplayName string     `json:"displayName"`
	Org         string     `json:"org"`
	Role        string     `json:"role"`
	Callsign    string     `json:"callsign"`
	JoinedAt    time.Time  `json:"joinedAt"`
	LeftAt      *time.Time `json:"leftAt,omitempty"`
	RemovedAt   *time.Time `json:"removedAt,omitempty"`
	Online      *bool      `json:"online,omitempty"`
}

type createIncidentResponse struct {
	Incident    incidentDTO    `json:"incident"`
	Participant participantDTO `json:"participant"`
}

// CreateIncident handles POST /api/v1/incidents (operator key auth).
// Creates the incident, owner participant, and owner session in one transaction.
func (h *Handler) CreateIncident(w http.ResponseWriter, r *http.Request) {
	var req createIncidentRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Kind = strings.TrimSpace(req.Kind)
	req.SiteID = strings.TrimSpace(req.SiteID)
	req.OwnerName = strings.TrimSpace(req.OwnerName)
	req.OwnerOrg = strings.TrimSpace(req.OwnerOrg)

	if req.Title == "" || req.Kind == "" || req.SiteID == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "title, kind, and siteId are required.")
		return
	}
	if req.OwnerName == "" {
		req.OwnerName = "Incident Owner"
	}
	if req.OwnerOrg == "" {
		req.OwnerOrg = "Operator"
	}

	incID, err := NewUUIDv7()
	if err != nil {
		h.logger.Error("generate incident id failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}
	ownerID, err := NewUUIDv7()
	if err != nil {
		h.logger.Error("generate owner id failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}
	sessID, err := NewUUIDv7()
	if err != nil {
		h.logger.Error("generate session id failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}
	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		h.logger.Error("generate session token failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	expiresAt := now.Add(h.sessionTTL)

	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		h.logger.Error("begin tx failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Database unavailable.")
		return
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)
	inc, err := q.CreateIncident(ctx, db.CreateIncidentParams{
		ID:        ToPGUUID(incID),
		Title:     req.Title,
		Kind:      req.Kind,
		SiteID:    req.SiteID,
		StartedAt: pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		h.logger.Error("insert incident failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}

	owner, err := q.CreateParticipant(ctx, db.CreateParticipantParams{
		ID:          ToPGUUID(ownerID),
		IncidentID:  ToPGUUID(incID),
		DisplayName: req.OwnerName,
		Org:         req.OwnerOrg,
		Role:        "owner",
		Callsign:    "O1",
		JoinedAt:    pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		h.logger.Error("insert owner failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}

	if _, err := q.CreateSession(ctx, db.CreateSessionParams{
		ID:            ToPGUUID(sessID),
		ParticipantID: ToPGUUID(ownerID),
		TokenHash:     tokenHash,
		ExpiresAt:     pgtype.Timestamptz{Time: expiresAt, Valid: true},
	}); err != nil {
		h.logger.Error("insert session failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}

	startedBody, _ := eventlog.CanonicalJSON(map[string]string{
		"title":  req.Title,
		"kind":   req.Kind,
		"siteId": req.SiteID,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "incident.started",
		ActorID:    &ownerID,
		RecordedAt: now,
		Body:       startedBody,
	}); err != nil {
		h.logger.Error("append incident.started failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}
	joinedBody, _ := eventlog.CanonicalJSON(map[string]string{
		"participantId": ownerID.String(),
		"displayName":   owner.DisplayName,
		"org":           owner.Org,
		"role":          owner.Role,
		"callsign":      owner.Callsign,
	})
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "participant.joined",
		ActorID:    &ownerID,
		RecordedAt: now,
		Body:       joinedBody,
	}); err != nil {
		h.logger.Error("append owner joined failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}

	if err := tx.Commit(ctx); err != nil {
		h.logger.Error("commit create incident failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Failed to create incident.")
		return
	}
	if h.onEvent != nil {
		h.onEvent(incID)
	}

	h.logger.Info("incident created", "incident_id", incID.String(), "kind", inc.Kind, "site_id", inc.SiteID)

	SetSessionCookie(w, incID, rawToken, expiresAt, h.cookieSecure)
	writeJSON(w, http.StatusCreated, createIncidentResponse{
		Incident:    toIncidentDTO(inc),
		Participant: toParticipantDTO(owner),
	})
}

func toIncidentDTO(inc db.Incident) incidentDTO {
	var ended *time.Time
	if inc.EndedAt.Valid {
		t := inc.EndedAt.Time.UTC()
		ended = &t
	}
	return incidentDTO{
		ID:        uuid.UUID(inc.ID.Bytes).String(),
		Title:     inc.Title,
		Kind:      inc.Kind,
		SiteID:    inc.SiteID,
		Status:    inc.Status,
		StartedAt: inc.StartedAt.Time.UTC(),
		EndedAt:   ended,
	}
}

func toParticipantDTO(p db.Participant) participantDTO {
	var left, removed *time.Time
	if p.LeftAt.Valid {
		t := p.LeftAt.Time.UTC()
		left = &t
	}
	if p.RemovedAt.Valid {
		t := p.RemovedAt.Time.UTC()
		removed = &t
	}
	return participantDTO{
		ID:          uuid.UUID(p.ID.Bytes).String(),
		DisplayName: p.DisplayName,
		Org:         p.Org,
		Role:        p.Role,
		Callsign:    p.Callsign,
		JoinedAt:    p.JoinedAt.Time.UTC(),
		LeftAt:      left,
		RemovedAt:   removed,
	}
}
