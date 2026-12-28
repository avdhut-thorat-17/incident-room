package access_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

const testOperatorKey = "test-operator-secret-key"

type testEnv struct {
	pool    *pgxpool.Pool
	handler *access.Handler
	router  http.Handler
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()

	pgContainer, err := tcpostgres.Run(ctx,
		"imresamu/postgis:17-3.5",
		tcpostgres.WithDatabase("incident_room"),
		tcpostgres.WithUsername("incident_owner"),
		tcpostgres.WithPassword("owner_test_pw"),
	)
	if err != nil {
		if os.Getenv("CI") == "true" || os.Getenv("REQUIRE_INTEGRATION") == "1" {
			t.Fatalf("start postgis container: %v", err)
		}
		t.Skipf("skipping integration test (Docker unavailable): %v", err)
	}
	t.Cleanup(func() { _ = pgContainer.Terminate(ctx) })

	ownerURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("owner url: %v", err)
	}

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

	if _, err := ownerConn.Exec(ctx, `
		CREATE ROLE incident_app LOGIN PASSWORD 'app_test_pw'
		NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT
	`); err != nil {
		t.Fatalf("create role: %v", err)
	}

	sqlDB, err := sql.Open("pgx", ownerURL)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	if err := goose.Up(sqlDB, "."); err != nil {
		t.Fatalf("goose up: %v", err)
	}

	host, err := pgContainer.Host(ctx)
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	port, err := pgContainer.MappedPort(ctx, "5432")
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	appURL := "postgres://incident_app:app_test_pw@" + host + ":" + port.Port() + "/incident_room?sslmode=disable"
	pool, err := pgxpool.New(ctx, appURL)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := access.NewHandler(access.Options{
		Pool:          pool,
		Logger:        logger,
		OperatorKey:   testOperatorKey,
		PublicBaseURL: "https://room.example",
		CookieSecure:  true,
		SessionTTL:    24 * time.Hour,
	})
	router := httpapi.NewRouter(httpapi.Options{
		Logger: logger,
		Access: h,
	})

	return &testEnv{pool: pool, handler: h, router: router}
}

func TestCreateIncident(t *testing.T) {
	env := setupTestEnv(t)

	// Missing operator key -> 401
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Fire","kind":"fire","siteId":"site-a"}`))
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing key status = %d, want 401", rec.Code)
	}

	// Wrong operator key -> 401
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Fire","kind":"fire","siteId":"site-a"}`))
	req.Header.Set("Authorization", "Bearer wrong-key")
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong key status = %d, want 401", rec.Code)
	}

	// Valid creation -> 201 + HttpOnly Secure SameSite=Lax cookie scoped to /api/v1
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Tank Fire","kind":"fire","siteId":"chem-1","ownerName":"Sam","ownerOrg":"SiteOps"}`))
	req.Header.Set("Authorization", "Bearer "+testOperatorKey)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Incident struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Title  string `json:"title"`
		} `json:"incident"`
		Participant struct {
			ID       string `json:"id"`
			Role     string `json:"role"`
			Callsign string `json:"callsign"`
		} `json:"participant"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	incUUID, err := uuid.Parse(resp.Incident.ID)
	if err != nil {
		t.Fatalf("invalid incident id: %v", err)
	}
	if incUUID.Version() != 7 {
		t.Fatalf("expected UUIDv7, got version %d", incUUID.Version())
	}
	if resp.Incident.Status != "active" {
		t.Fatalf("status = %q, want active", resp.Incident.Status)
	}
	if resp.Participant.Role != "owner" || resp.Participant.Callsign != "O1" {
		t.Fatalf("unexpected owner participant: %+v", resp.Participant)
	}

	cookies := rec.Result().Cookies()
	wantName := access.CookieName(incUUID)
	if len(cookies) != 1 || cookies[0].Name != wantName {
		t.Fatalf("cookies = %+v, want single cookie %q", cookies, wantName)
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/v1" {
		t.Fatalf("unexpected cookie attributes: %+v", c)
	}

	// Verify only the SHA-256 hash of the token is stored in the sessions table.
	sum := sha256.Sum256([]byte(c.Value))
	var storedCount int
	if err := env.pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE token_hash = $1`, sum[:]).Scan(&storedCount); err != nil {
		t.Fatalf("query session hash: %v", err)
	}
	if storedCount != 1 {
		t.Fatalf("storedCount = %d, want 1", storedCount)
	}
}
