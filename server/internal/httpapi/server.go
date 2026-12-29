package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/comms"
	"github.com/avdhut-thorat-17/incident-room/server/internal/config"
	"github.com/avdhut-thorat-17/incident-room/server/internal/drone"
	"github.com/avdhut-thorat-17/incident-room/server/internal/incident"
	"github.com/avdhut-thorat-17/incident-room/server/internal/mapping"
	"github.com/avdhut-thorat-17/incident-room/server/internal/media"
	"github.com/avdhut-thorat-17/incident-room/server/internal/obs"
	"github.com/avdhut-thorat-17/incident-room/server/internal/realtime"
	"github.com/avdhut-thorat-17/incident-room/server/internal/review"
)

// Options configures the HTTP API router.
type Options struct {
	Logger         *slog.Logger
	ReadyCheck     func(ctx context.Context) error
	Access         *access.Handler
	Incident       *incident.Handler
	Mapping        *mapping.Handler
	Drone          *drone.Handler
	Media          *media.LiveKit
	MediaStore     *media.StoreHandler
	Comms          *comms.Handler
	Review         *review.Handler
	Realtime       *realtime.Hub
	AllowedOrigins []string
	JoinLimiter    *access.RateLimiter
	MessageLimiter *access.RateLimiter
	UploadLimiter  *access.RateLimiter
}

// NewRouter constructs the chi router with baseline middleware, health endpoints, and API routes.
func NewRouter(opts Options) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	originChecker := access.NewOriginChecker(opts.AllowedOrigins)
	joinLimiter := opts.JoinLimiter
	if joinLimiter == nil {
		joinLimiter = access.NewRateLimiter(20, time.Minute)
	}
	messageLimiter := opts.MessageLimiter
	if messageLimiter == nil {
		messageLimiter = access.NewRateLimiter(60, time.Minute)
	}
	uploadLimiter := opts.UploadLimiter
	if uploadLimiter == nil {
		uploadLimiter = access.NewRateLimiter(20, time.Minute)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(securityHeaders)
	r.Use(requestLogger(logger))
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if opts.ReadyCheck != nil {
			if err := opts.ReadyCheck(r.Context()); err != nil {
				logger.Warn("readiness check failed", "err", err)
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Handle("/metrics", obs.Default)

	if opts.Access != nil {
		// Non-browser drone ingest authenticates via scoped Bearer token (no cookie/Origin header).
		if opts.Drone != nil {
			r.Get("/api/v1/ingest", opts.Drone.ServeIngest)
		}

		r.Route("/api/v1", func(api chi.Router) {
			api.Use(originChecker.Middleware)

			api.Get("/client-flags", func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, map[string]string{"flag": config.ActiveBug()})
			})
			api.With(opts.Access.RequireOperatorKey).Post("/incidents", opts.Access.CreateIncident)
			if opts.Review != nil {
				api.With(opts.Access.RequireOperatorKey).Get("/incidents/{incidentId}/review/timeline", opts.Review.Timeline)
				api.With(opts.Access.RequireOperatorKey).Get("/incidents/{incidentId}/review/replay", opts.Review.Replay)
				api.With(opts.Access.RequireOperatorKey).Get("/incidents/{incidentId}/review/verify", opts.Review.Verify)
				api.With(opts.Access.RequireOperatorKey).Get("/incidents/{incidentId}/review/report", opts.Review.Report)
			}
			api.With(joinLimiter.Middleware).Post("/join", opts.Access.Join)

			api.Route("/incidents/{incidentId}", func(inc chi.Router) {
				inc.Use(opts.Access.RequireSession)

				if opts.Realtime != nil {
					inc.Get("/ws", opts.Realtime.ServeWS)
				}
				if opts.Incident != nil {
					inc.Get("/snapshot", opts.Incident.Snapshot)
					inc.With(access.RequireAction(access.ActionUpdateStatus)).Post("/status", opts.Incident.UpdateStatus)
					inc.With(access.RequireAction(access.ActionCloseIncident)).Post("/close", opts.Incident.Close)
				}
				if opts.Mapping != nil {
					inc.Get("/features", opts.Mapping.ListFeatures)
					inc.With(access.RequireAction(access.ActionEditZones)).Post("/features", opts.Mapping.CreateFeature)
					inc.With(access.RequireAction(access.ActionEditZones)).Patch("/features/{featureId}", opts.Mapping.UpdateFeature)
					inc.With(access.RequireAction(access.ActionEditZones)).Patch("/features/{featureId}/assign", opts.Mapping.AssignGroup)
					inc.With(access.RequireAction(access.ActionEditZones)).Delete("/features/{featureId}", opts.Mapping.DeleteFeature)
				}
				if opts.Drone != nil {
					inc.Get("/drones", opts.Drone.ListDrones)
					inc.With(access.RequireAction(access.ActionManageDrones)).Post("/drones", opts.Drone.AttachDrone)
					inc.With(access.RequireAction(access.ActionManageDrones)).Delete("/drones/{droneId}", opts.Drone.DetachDrone)
				}
				if opts.Media != nil {
					inc.Post("/media-token", opts.Media.ServeMediaToken)
				}
				if opts.MediaStore != nil {
					inc.With(uploadLimiter.Middleware).Post("/media", opts.MediaStore.Upload)
					inc.Get("/media/{mid}", opts.MediaStore.Download)
				}
				if opts.Comms != nil {
					inc.Get("/groups", opts.Comms.ListGroups)
					inc.With(access.RequireAction(access.ActionManageGroups)).Post("/groups", opts.Comms.CreateGroup)
					inc.Get("/messages", opts.Comms.ListMessages)
					inc.With(messageLimiter.Middleware).Post("/messages", opts.Comms.SendMessage)
					inc.Post("/messages/{mid}/ack", opts.Comms.AckMessage)
					inc.Get("/messages/{mid}/receipts", opts.Comms.GetReceipts)
					inc.With(access.RequireAction(access.ActionManageRollcall)).Post("/rollcalls", opts.Comms.CreateRollCall)
					inc.Post("/rollcalls/{rid}/answer", opts.Comms.AnswerRollCall)
					inc.Post("/requests", opts.Comms.CreateDroneRequest)
					inc.With(access.RequireAction(access.ActionManageDrones)).Patch("/requests/{requestId}", opts.Comms.UpdateDroneRequest)
				}
				if opts.Review != nil {
					inc.Get("/catchup", opts.Review.CatchUp)
					inc.With(access.RequireAction(access.ActionTransferCommand)).Post("/handover", opts.Review.Handover)
				}
				inc.Get("/participants", opts.Access.ListParticipants)
				inc.Post("/leave", opts.Access.Leave)

				inc.Group(func(owner chi.Router) {
					owner.Use(access.RequireAction(access.ActionManageInvites))
					owner.Post("/invites", opts.Access.CreateInvite)
					owner.Get("/invites", opts.Access.ListInvites)
					owner.Delete("/invites/{inviteId}", opts.Access.RevokeInvite)
					owner.Delete("/participants/{pid}", opts.Access.RemoveParticipant)
					owner.Patch("/participants/{pid}/role", opts.Access.UpdateParticipantRole)
				})
			})
		})
	}

	return r
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			// Never log query strings, headers, tokens, or participant data.
			logger.Info("http request",
				"request_id", middleware.GetReqID(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
