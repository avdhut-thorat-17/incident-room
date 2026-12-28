package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
	"github.com/avdhut-thorat-17/incident-room/server/internal/incident"
	"github.com/avdhut-thorat-17/incident-room/server/internal/realtime"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("failed to load config", "err", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		pool       *pgxpool.Pool
		readyCheck func(context.Context) error
		accessH    *access.Handler
		incidentH  *incident.Handler
		hub        *realtime.Hub
	)
	if cfg.DatabaseURL != "" {
		pool, err = pgxpool.New(ctx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("failed to configure postgres pool", "err", err)
			os.Exit(1)
		}
		defer pool.Close()

		readyCheck = func(checkCtx context.Context) error {
			return pool.Ping(checkCtx)
		}
		queries := db.New(pool)
		appendConnection := func(connCtx context.Context, incidentID, participantID uuid.UUID, state, reason string) {
			tx, txErr := pool.Begin(connCtx)
			if txErr != nil {
				return
			}
			defer tx.Rollback(connCtx)
			body, _ := eventlog.CanonicalJSON(map[string]string{
				"participantId": participantID.String(),
				"state":         state,
				"reason":        reason,
			})
			if _, _, err := eventlog.Append(connCtx, tx, eventlog.AppendParams{
				IncidentID: incidentID,
				Type:       "participant.connection_changed",
				ActorID:    &participantID,
				Body:       body,
			}); err != nil {
				return
			}
			if tx.Commit(connCtx) == nil && hub != nil {
				hub.Notify(incidentID)
			}
		}

		hub = realtime.NewHub(realtime.HubOptions{
			Logger: logger,
			ReadEvents: func(readCtx context.Context, incidentID uuid.UUID, afterSeq int64, limit int32) ([]eventlog.Event, error) {
				return eventlog.ListAfterSeq(readCtx, queries, incidentID, afterSeq, limit)
			},
			Hooks: realtime.Hooks{
				OnConnect: func(hookCtx context.Context, incidentID, participantID uuid.UUID) {
					data, _ := json.Marshal(map[string]any{"online": true, "hidden": false, "lastSeenMs": time.Now().UTC().UnixMilli()})
					hub.PublishEphemeral(incidentID, realtime.EphemeralState{Kind: "presence", Key: participantID.String(), Data: data})
					appendConnection(hookCtx, incidentID, participantID, "connected", "")
				},
				OnDisconnect: func(hookCtx context.Context, incidentID, participantID uuid.UUID, reason string) {
					data, _ := json.Marshal(map[string]any{"online": false, "hidden": false, "lastSeenMs": time.Now().UTC().UnixMilli()})
					hub.PublishEphemeral(incidentID, realtime.EphemeralState{Kind: "presence", Key: participantID.String(), Data: data})
					appendConnection(hookCtx, incidentID, participantID, "disconnected", reason)
				},
				OnVisibility: func(_ context.Context, incidentID, participantID uuid.UUID, hidden bool) {
					data, _ := json.Marshal(map[string]any{"online": true, "hidden": hidden, "lastSeenMs": time.Now().UTC().UnixMilli()})
					hub.PublishEphemeral(incidentID, realtime.EphemeralState{Kind: "presence", Key: participantID.String(), Data: data})
				},
				OnCursor: func(hookCtx context.Context, incidentID, participantID uuid.UUID, seq int64) {
					_ = queries.RecordDeliveryCursor(hookCtx, db.RecordDeliveryCursorParams{
						IncidentID:    pgtype.UUID{Bytes: incidentID, Valid: true},
						ParticipantID: pgtype.UUID{Bytes: participantID, Valid: true},
						UpToSeq:       seq,
						At:            pgtype.Timestamptz{Time: time.Now().UTC().Truncate(time.Microsecond), Valid: true},
					})
				},
			},
		})
		defer hub.Close()

		accessH = access.NewHandler(access.Options{
			Pool:          pool,
			Logger:        logger,
			OperatorKey:   cfg.OperatorKey,
			PublicBaseURL: cfg.PublicBaseURL,
			CookieSecure:  cfg.CookieSecure,
			SessionTTL:    cfg.SessionTTL,
			OnEvent:       hub.Notify,
			OnDisconnect: func(incidentID, participantID uuid.UUID, reason string) {
				hub.DisconnectParticipant(incidentID, participantID, reason, realtime.CloseRemovedOrRevoked)
			},
		})
		incidentH = incident.NewHandler(incident.Options{
			Pool:       pool,
			Logger:     logger,
			OnEvent:    hub.Notify,
			OnlineList: hub.OnlineParticipants,
		})
	} else {
		logger.Warn("DATABASE_URL not set; API routes disabled")
	}

	router := httpapi.NewRouter(httpapi.Options{
		Logger:         logger,
		ReadyCheck:     readyCheck,
		Access:         accessH,
		Incident:       incidentH,
		Realtime:       hub,
		AllowedOrigins: cfg.AllowedOrigins,
	})

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server starting", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "err", err)
			os.Exit(1)
		}
		logger.Info("server stopped cleanly")
	}
}
