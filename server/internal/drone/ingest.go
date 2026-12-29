package drone

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
)

// Options configures drone ingest and management handlers.
type Options struct {
	Pool        *pgxpool.Pool
	Logger      *slog.Logger
	Tokens      *TokenStore
	SimBaseURL  string
	SimSecret   string
	IngestWSURL string
	OnEvent     func(incidentID uuid.UUID)
	OnTelemetry func(incidentID, droneID uuid.UUID, ageMs int64, data json.RawMessage)
}

// Handler serves /api/v1/ingest (drone-sim/1 WebSocket) and drone attach/detach endpoints.
type Handler struct {
	pool        *pgxpool.Pool
	logger      *slog.Logger
	tokens      *TokenStore
	simBaseURL  string
	simSecret   string
	ingestWSURL string
	rateGate    *RateGate
	onEvent     func(incidentID uuid.UUID)
	onTelemetry func(incidentID, droneID uuid.UUID, ageMs int64, data json.RawMessage)

	mu            sync.Mutex
	lastPersisted map[uuid.UUID]time.Time
}

// NewHandler constructs a drone Handler.
func NewHandler(opts Options) *Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	tokens := opts.Tokens
	if tokens == nil {
		tokens = NewTokenStore()
	}
	return &Handler{
		pool:          opts.Pool,
		logger:        logger,
		tokens:        tokens,
		simBaseURL:    opts.SimBaseURL,
		simSecret:     opts.SimSecret,
		ingestWSURL:   opts.IngestWSURL,
		rateGate:      NewRateGate(MaxIngestHz),
		onEvent:       opts.OnEvent,
		onTelemetry:   opts.OnTelemetry,
		lastPersisted: make(map[uuid.UUID]time.Time),
	}
}

// Tokens returns the handler's TokenStore (used by close sequence to revoke all tokens).
func (h *Handler) Tokens() *TokenStore {
	return h.tokens
}

// ServeIngest handles GET /api/v1/ingest authenticated with a drone-scoped Bearer token (§6.9).
func (h *Handler) ServeIngest(w http.ResponseWriter, r *http.Request) {
	rawToken, ok := access.ExtractBearerToken(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	scope, ok := h.tokens.Lookup(rawToken)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Non-browser simulator client authenticated by scoped Bearer token.
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(MaxFrameBytes)

	ctx := r.Context()
	// First frame must be hello {protocol: "drone-sim/1"}.
	helloCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, helloRaw, err := conn.Read(helloCtx)
	cancel()
	if err != nil {
		_ = conn.Close(websocket.StatusPolicyViolation, "missing hello")
		return
	}
	hello, err := ParseHello(helloRaw)
	if err != nil {
		_ = conn.Close(websocket.StatusPolicyViolation, err.Error())
		return
	}

	h.logger.Info("drone ingest connected",
		"incident_id", scope.IncidentID.String(),
		"drone_id", scope.DroneID.String(),
		"external_id", hello.Drone.ExternalID,
	)
	h.appendDroneEvent(ctx, scope.IncidentID, "drone.connection_changed", map[string]any{
		"droneId":    scope.DroneID.String(),
		"externalId": hello.Drone.ExternalID,
		"state":      "connected",
	})
	defer h.appendDroneEvent(context.Background(), scope.IncidentID, "drone.connection_changed", map[string]any{
		"droneId":    scope.DroneID.String(),
		"externalId": hello.Drone.ExternalID,
		"state":      "disconnected",
	})

	for {
		readCtx, readCancel := context.WithTimeout(ctx, 20*time.Second)
		_, raw, err := conn.Read(readCtx)
		readCancel()
		if err != nil {
			return
		}
		if len(raw) > MaxFrameBytes {
			_ = conn.Close(websocket.StatusMessageTooBig, ErrFrameTooLarge.Error())
			return
		}

		var env struct {
			T string `json:"t"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}

		switch env.T {
		case "telemetry":
			if !h.rateGate.Allow(scope.DroneID, time.Now()) {
				continue
			}
			tf, err := ParseTelemetry(raw)
			if err != nil {
				h.logger.Warn("rejected telemetry frame", "drone_id", scope.DroneID.String(), "err", err)
				continue
			}
			h.handleTelemetry(ctx, scope, tf)

		case "warning":
			var wf WarningFrame
			if err := json.Unmarshal(raw, &wf); err != nil || wf.Code == "" {
				continue
			}
			evType := "drone.warning_cleared"
			if wf.Active {
				evType = "drone.warning"
			}
			h.appendDroneEvent(ctx, scope.IncidentID, evType, map[string]any{
				"droneId":    scope.DroneID.String(),
				"code":       wf.Code,
				"severity":   wf.Severity,
				"active":     wf.Active,
				"etaSeconds": wf.EtaSeconds,
				"message":    wf.Message,
			})

		case "event":
			var ef EventFrame
			if err := json.Unmarshal(raw, &ef); err != nil || ef.Kind == "" {
				continue
			}
			h.appendDroneEvent(ctx, scope.IncidentID, "sim.event", map[string]any{
				"droneId": scope.DroneID.String(),
				"kind":    ef.Kind,
				"data":    ef.Data,
			})
		}
	}
}

func (h *Handler) handleTelemetry(ctx context.Context, scope IngestScope, tf TelemetryFrame) {
	if config.BugActive("b05") {
		tf.AgeMs = 0
	}
	receivedAt := time.Now().UTC().Truncate(time.Microsecond)
	observedAt := receivedAt.Add(-time.Duration(tf.AgeMs) * time.Millisecond)

	payload := map[string]any{
		"droneId":      scope.DroneID.String(),
		"observedAtMs": observedAt.UnixMilli(),
		"core":         tf.Core,
		"fields":       tf.Fields,
	}
	data, _ := json.Marshal(payload)
	if h.onTelemetry != nil {
		h.onTelemetry(scope.IncidentID, scope.DroneID, tf.AgeMs, data)
	}

	// Persist telemetry at 1 Hz max per drone (§3.3).
	if h.pool == nil {
		return
	}
	h.mu.Lock()
	shouldWrite := receivedAt.Sub(h.lastPersisted[scope.DroneID]) >= time.Second
	if shouldWrite {
		h.lastPersisted[scope.DroneID] = receivedAt
	}
	h.mu.Unlock()
	if !shouldWrite {
		return
	}

	_ = db.New(h.pool).InsertTelemetry(ctx, db.InsertTelemetryParams{
		IncidentID: pgtype.UUID{Bytes: scope.IncidentID, Valid: true},
		DroneID:    pgtype.UUID{Bytes: scope.DroneID, Valid: true},
		ObservedAt: pgtype.Timestamptz{Time: observedAt, Valid: true},
		ReceivedAt: pgtype.Timestamptz{Time: receivedAt, Valid: true},
		Column5:    data,
	})
}

func (h *Handler) appendDroneEvent(ctx context.Context, incidentID uuid.UUID, evType string, body map[string]any) {
	if h.pool == nil {
		return
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	raw, _ := eventlog.CanonicalJSON(body)
	if _, _, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: incidentID,
		Type:       evType,
		Body:       raw,
	}); err != nil {
		return
	}
	if tx.Commit(ctx) == nil && h.onEvent != nil {
		h.onEvent(incidentID)
	}
}
