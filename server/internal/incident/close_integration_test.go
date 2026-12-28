package incident_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/incident"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestCloseIncidentRevokesEverythingAndRetriesHooks(t *testing.T) {
	ctx := context.Background()
	pgC, err := postgres.Run(ctx,
		"imresamu/postgis:17-3.5",
		postgres.WithDatabase("incident_test"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgis: %v", err)
	}
	t.Cleanup(func() { _ = pgC.Terminate(ctx) })

	connStr, err := pgC.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("conn string: %v", err)
	}
	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	sqlDB, err := goose.OpenDBWithDriver("pgx", connStr)
	if err != nil {
		t.Fatalf("open migration db: %v", err)
	}
	defer sqlDB.Close()
	if err := goose.Up(sqlDB, "."); err != nil {
		t.Fatalf("goose up: %v", err)
	}

	accessH := access.NewHandler(access.Options{
		Pool:        pool,
		OperatorKey: "test-op-key",
	})

	var wsCalls, roomCalls, droneCalls atomic.Int32
	incH := incident.NewHandler(incident.Options{
		Pool:       pool,
		RetryDelay: 5 * time.Millisecond,
		OnlineList: func(uuid.UUID) []uuid.UUID { return nil },
		OnCloseWS: func(uuid.UUID) error {
			if wsCalls.Add(1) == 1 {
				return errors.New("transient ws error")
			}
			return nil
		},
		OnDeleteRoom: func(context.Context, uuid.UUID) error {
			if roomCalls.Add(1) == 1 {
				return errors.New("transient livekit error")
			}
			return nil
		},
		OnDetachDrones: func(context.Context, uuid.UUID) error {
			droneCalls.Add(1)
			return nil
		},
	})

	r := chi.NewRouter()
	r.With(accessH.RequireOperatorKey).Post("/incidents", accessH.CreateIncident)
	r.Route("/incidents/{incidentId}", func(sub chi.Router) {
		sub.Use(accessH.RequireSession)
		sub.With(access.RequireAction(access.ActionManageInvites)).Post("/invites", accessH.CreateInvite)
		sub.With(access.RequireAction(access.ActionCloseIncident)).Post("/close", incH.Close)
		sub.Get("/snapshot", incH.Snapshot)
	})

	// Create incident as owner.
	req := httptest.NewRequest(http.MethodPost, "/incidents", bytes.NewBufferString(`{"title":"Roof rescue","kind":"fire","siteId":"site-1"}`))
	req.Header.Set("Authorization", "Bearer test-op-key")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create incident: got %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	ownerCookies := rec.Result().Cookies()

	// Create an invite so we can prove invites are revoked on close.
	invReq := httptest.NewRequest(http.MethodPost, "/incidents/"+created.Incident.ID+"/invites", bytes.NewBufferString(`{"role":"responder"}`))
	for _, c := range ownerCookies {
		invReq.AddCookie(c)
	}
	invRec := httptest.NewRecorder()
	r.ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite: got %d %s", invRec.Code, invRec.Body.String())
	}

	// Dry-run warning with confirm:false reports 1 offline participant (owner has no WS connected).
	warnReq := httptest.NewRequest(http.MethodPost, "/incidents/"+created.Incident.ID+"/close", bytes.NewBufferString(`{"confirm":false}`))
	for _, c := range ownerCookies {
		warnReq.AddCookie(c)
	}
	warnRec := httptest.NewRecorder()
	r.ServeHTTP(warnRec, warnReq)
	if warnRec.Code != http.StatusOK {
		t.Fatalf("close dry-run: got %d %s", warnRec.Code, warnRec.Body.String())
	}
	var warnBody struct {
		Confirmed    bool  `json:"confirmed"`
		OfflineCount int64 `json:"offlineCount"`
	}
	_ = json.Unmarshal(warnRec.Body.Bytes(), &warnBody)
	if warnBody.Confirmed || warnBody.OfflineCount != 1 {
		t.Fatalf("unexpected dry-run body: %+v", warnBody)
	}

	// Perform actual close.
	closeReq := httptest.NewRequest(http.MethodPost, "/incidents/"+created.Incident.ID+"/close", bytes.NewBufferString(`{"reason":"All clear"}`))
	for _, c := range ownerCookies {
		closeReq.AddCookie(c)
	}
	closeRec := httptest.NewRecorder()
	r.ServeHTTP(closeRec, closeReq)
	if closeRec.Code != http.StatusOK {
		t.Fatalf("close incident: got %d %s", closeRec.Code, closeRec.Body.String())
	}

	if wsCalls.Load() != 2 || roomCalls.Load() != 2 || droneCalls.Load() != 1 {
		t.Fatalf("expected retries (ws=2 room=2 drone=1), got ws=%d room=%d drone=%d", wsCalls.Load(), roomCalls.Load(), droneCalls.Load())
	}

	// Old session cookie must now fail immediately.
	snapReq := httptest.NewRequest(http.MethodGet, "/incidents/"+created.Incident.ID+"/snapshot", nil)
	for _, c := range ownerCookies {
		snapReq.AddCookie(c)
	}
	snapRec := httptest.NewRecorder()
	r.ServeHTTP(snapRec, snapReq)
	if snapRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after close, got %d", snapRec.Code)
	}

	// Event log must be sealed against new appends and hash chain must verify.
	incUUID := uuid.MustParse(created.Incident.ID)
	tx, _ := pool.Begin(ctx)
	_, _, appendErr := eventlog.Append(ctx, tx, eventlog.AppendParams{
		IncidentID: incUUID,
		Type:       "message.sent",
		Body:       `{"text":"too late"}`,
	})
	_ = tx.Rollback(ctx)
	if !errors.Is(appendErr, eventlog.ErrIncidentClosed) {
		t.Fatalf("expected ErrIncidentClosed, got %v", appendErr)
	}

	vr, err := eventlog.Verify(ctx, db.New(pool), incUUID)
	if err != nil || !vr.Valid {
		t.Fatalf("chain verify failed after close: err=%v vr=%+v", err, vr)
	}

	// Verify invites were revoked.
	var unrevoked int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM invites WHERE incident_id=$1 AND revoked_at IS NULL`, incUUID).Scan(&unrevoked); err != nil {
		t.Fatalf("check invites: %v", err)
	}
	if unrevoked != 0 {
		t.Fatalf("expected 0 active invites after close, got %d", unrevoked)
	}
}
