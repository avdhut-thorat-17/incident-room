package drone_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/drone"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestDroneIngestWarningsAndSimEvents(t *testing.T) {
	ctx := context.Background()
	pgContainer, err := tcpostgres.Run(ctx,
		"imresamu/postgis:17-3.5",
		tcpostgres.WithDatabase("incident_room"),
		tcpostgres.WithUsername("incident_owner"),
		tcpostgres.WithPassword("owner_test_pw"),
	)
	if err != nil {
		if os.Getenv("CI") == "true" || os.Getenv("REQUIRE_INTEGRATION") == "1" {
			t.Fatalf("start postgis: %v", err)
		}
		t.Skipf("skipping (Docker unavailable): %v", err)
	}
	t.Cleanup(func() { _ = pgContainer.Terminate(ctx) })

	ownerURL, _ := pgContainer.ConnectionString(ctx, "sslmode=disable")
	var ownerConn *pgx.Conn
	for i := 0; i < 30; i++ {
		ownerConn, err = pgx.Connect(ctx, ownerURL)
		if err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("connect owner: %v", err)
	}
	defer ownerConn.Close(ctx)
	_, _ = ownerConn.Exec(ctx, `CREATE ROLE incident_app LOGIN PASSWORD 'app_test_pw' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT`)

	sqlDB, _ := sql.Open("pgx", ownerURL)
	defer sqlDB.Close()
	goose.SetBaseFS(migrations.FS)
	_ = goose.SetDialect("postgres")
	if err := goose.Up(sqlDB, "."); err != nil {
		t.Fatalf("goose up: %v", err)
	}

	host, _ := pgContainer.Host(ctx)
	port, _ := pgContainer.MappedPort(ctx, "5432")
	pool, err := pgxpool.New(ctx, "postgres://incident_app:app_test_pw@"+host+":"+port.Port()+"/incident_room?sslmode=disable")
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	var telemCount atomic.Int32
	tokens := drone.NewTokenStore()
	accessH := access.NewHandler(access.Options{Pool: pool, Logger: logger, OperatorKey: "op-key", PublicBaseURL: "https://r.example", CookieSecure: true})
	droneH := drone.NewHandler(drone.Options{
		Pool:   pool,
		Logger: logger,
		Tokens: tokens,
		OnTelemetry: func(_, _ uuid.UUID, _ int64, _ json.RawMessage) {
			telemCount.Add(1)
		},
	})
	router := httpapi.NewRouter(httpapi.Options{Logger: logger, Access: accessH, Drone: droneH})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// Create incident.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Tank Fire","kind":"fire","siteId":"s1"}`))
	req.Header.Set("Authorization", "Bearer op-key")
	router.ServeHTTP(rec, req)
	var created struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	incID := uuid.MustParse(created.Incident.ID)

	// Seed drone row + scoped token directly to drive ingest WS.
	droneID, _ := uuid.NewV7()
	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := pool.Exec(ctx,
		`INSERT INTO drones (id, incident_id, external_id, name, descriptors, attached_at) VALUES ($1, $2, 'sim-a', 'Dock 1', '[]'::jsonb, $3)`,
		droneID, incID, now,
	); err != nil {
		t.Fatalf("seed drone: %v", err)
	}
	rawTok, err := tokens.Issue(incID, droneID, "sim-a", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/ingest"
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+rawTok)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatalf("dial ingest: %v", err)
	}

	send := func(v any) {
		raw, _ := json.Marshal(v)
		if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatalf("write frame: %v", err)
		}
	}

	send(map[string]any{
		"t":        "hello",
		"protocol": "drone-sim/1",
		"drone":    map[string]string{"externalId": "sim-a", "name": "Dock 1"},
	})
	send(map[string]any{
		"t":      "telemetry",
		"ageMs":  35,
		"core":   map[string]any{"battery": map[string]any{"pct": 18}},
		"fields": map[string]any{"unexpected_yaml_key": 99.1},
	})
	send(map[string]any{
		"t":          "warning",
		"code":       "LOW_BATTERY",
		"severity":   "critical",
		"active":     true,
		"etaSeconds": 90,
		"message":    "Returning to dock",
	})
	send(map[string]any{
		"t":    "event",
		"kind": "tank_failure",
		"data": map[string]any{"locationLabel": "Tank 3"},
	})

	_ = conn.Close(websocket.StatusNormalClosure, "done")
	time.Sleep(300 * time.Millisecond)

	if telemCount.Load() != 1 {
		t.Fatalf("expected 1 telemetry callback, got %d", telemCount.Load())
	}

	// Verify event log contains drone.warning and sim.event and chain verifies!
	rows, err := eventlog.ListAfterSeq(ctx, db.New(pool), incID, 0, 50)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	var sawWarning, sawSimEvent bool
	for _, ev := range rows {
		if ev.Type == "drone.warning" && strings.Contains(ev.Body, "LOW_BATTERY") {
			sawWarning = true
		}
		if ev.Type == "sim.event" && strings.Contains(ev.Body, "tank_failure") {
			sawSimEvent = true
		}
	}
	if !sawWarning || !sawSimEvent {
		t.Fatalf("missing expected events: warning=%v simEvent=%v (count=%d)", sawWarning, sawSimEvent, len(rows))
	}

	verify, err := eventlog.Verify(ctx, db.New(pool), incID)
	if err != nil || !verify.Valid {
		t.Fatalf("verify chain failed: %+v err=%v", verify, err)
	}
}
