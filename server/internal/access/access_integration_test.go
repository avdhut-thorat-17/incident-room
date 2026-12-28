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
	"strings"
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

func createIncidentAsOperator(t *testing.T, env *testEnv, title string) (incID uuid.UUID, cookie *http.Cookie) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"title":     title,
		"kind":      "fire",
		"siteId":    "chem-1",
		"ownerName": "Owner",
		"ownerOrg":  "SiteOps",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testOperatorKey)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create incident status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode incident: %v", err)
	}
	id, err := uuid.Parse(resp.Incident.ID)
	if err != nil {
		t.Fatalf("parse incident id: %v", err)
	}
	return id, rec.Result().Cookies()[0]
}

func TestInvitesLifecycle(t *testing.T) {
	env := setupTestEnv(t)
	incA, ownerA := createIncidentAsOperator(t, env, "Incident A")
	incB, ownerB := createIncidentAsOperator(t, env, "Incident B")

	// Reject owner role invite.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA.String()+"/invites", bytes.NewBufferString(`{"role":"owner"}`))
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("owner invite status = %d, want 400", rec.Code)
	}

	// Create responder invite with custom TTL & maxUses.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA.String()+"/invites", bytes.NewBufferString(`{"role":"responder","expiresInMinutes":60,"maxUses":5}`))
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Invite struct {
			ID      string `json:"id"`
			Role    string `json:"role"`
			MaxUses *int32 `json:"maxUses"`
		} `json:"invite"`
		Link string `json:"link"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	if !strings.HasPrefix(created.Link, "https://room.example/j#") {
		t.Fatalf("link = %q, want fragment link prefix", created.Link)
	}
	rawToken := strings.TrimPrefix(created.Link, "https://room.example/j#")
	if len(rawToken) < 40 {
		t.Fatalf("token too short: %d", len(rawToken))
	}
	if created.Invite.MaxUses == nil || *created.Invite.MaxUses != 5 {
		t.Fatalf("maxUses = %v, want 5", created.Invite.MaxUses)
	}

	// Owner of B cannot revoke A's invite (cross-incident isolation -> 404).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incB.String()+"/invites/"+created.Invite.ID, nil)
	req.AddCookie(ownerB)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-incident revoke status = %d, want 404", rec.Code)
	}

	// List invites on A never leaks raw token or hash.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incA.String()+"/invites", nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list invites status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), rawToken) || strings.Contains(rec.Body.String(), "tokenHash") {
		t.Fatalf("list invites leaked token material: %s", rec.Body.String())
	}

	// Revoke invite succeeds once, second revoke returns 404.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incA.String()+"/invites/"+created.Invite.ID, nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke invite status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incA.String()+"/invites/"+created.Invite.ID, nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("double revoke status = %d, want 404", rec.Code)
	}
}

func TestJoinAndRejoin(t *testing.T) {
	env := setupTestEnv(t)
	incA, ownerA := createIncidentAsOperator(t, env, "Warehouse Fire")

	// Create single-use responder invite.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA.String()+"/invites", bytes.NewBufferString(`{"role":"responder","maxUses":1}`))
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var invResp struct {
		Invite struct {
			ID string `json:"id"`
		} `json:"invite"`
		Link string `json:"link"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &invResp); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	token := strings.TrimPrefix(invResp.Link, "https://room.example/j#")

	// First join -> 201, callsign F1, sets session cookie.
	joinBody, _ := json.Marshal(map[string]string{"token": token, "name": "Priya", "org": "Fire"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(joinBody))
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first join status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var first struct {
		Participant struct {
			ID       string `json:"id"`
			Callsign string `json:"callsign"`
			Role     string `json:"role"`
		} `json:"participant"`
		Rejoined bool `json:"rejoined"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode join: %v", err)
	}
	if first.Rejoined || first.Participant.Callsign != "F1" || first.Participant.Role != "responder" {
		t.Fatalf("unexpected first join: %+v", first)
	}
	priyaCookie := rec.Result().Cookies()[0]

	// Rejoin with valid cookie restores same participant & callsign even though maxUses=1 is exhausted!
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(joinBody))
	req.AddCookie(priyaCookie)
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rejoin status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var second struct {
		Participant struct {
			ID       string `json:"id"`
			Callsign string `json:"callsign"`
		} `json:"participant"`
		Rejoined bool `json:"rejoined"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode rejoin: %v", err)
	}
	if !second.Rejoined || second.Participant.ID != first.Participant.ID || second.Participant.Callsign != "F1" {
		t.Fatalf("unexpected rejoin: %+v", second)
	}

	// Second distinct person without cookie fails because maxUses=1 is exhausted.
	otherBody, _ := json.Marshal(map[string]string{"token": token, "name": "Other", "org": "Fire"})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(otherBody))
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("exhausted invite status = %d, want 401", rec.Code)
	}

	// Revoked invite fails even before checking uses.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/incidents/"+incA.String()+"/invites/"+invResp.Invite.ID, nil)
	req.AddCookie(ownerA)
	env.router.ServeHTTP(rec, req)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(joinBody))
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked invite join status = %d, want 401", rec.Code)
	}
}
