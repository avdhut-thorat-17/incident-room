package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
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
		hub = realtime.NewHub(realtime.HubOptions{
			Logger: logger,
			ReadEvents: func(readCtx context.Context, incidentID uuid.UUID, afterSeq int64, limit int32) ([]eventlog.Event, error) {
				return eventlog.ListAfterSeq(readCtx, queries, incidentID, afterSeq, limit)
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
		})
	} else {
		logger.Warn("DATABASE_URL not set; API routes disabled")
	}

	router := httpapi.NewRouter(httpapi.Options{
		Logger:         logger,
		ReadyCheck:     readyCheck,
		Access:         accessH,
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
