package incident_test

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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/avdhut-thorat-17/incident-room/server/internal/access"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
	"github.com/avdhut-thorat-17/incident-room/server/internal/incident"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestIncidentStatusAndSnapshot(t *testing.T) {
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
	accessH := access.NewHandler(access.Options{Pool: pool, Logger: logger, OperatorKey: "op-key", PublicBaseURL: "https://r.example", CookieSecure: true})
	incH := incident.NewHandler(incident.Options{Pool: pool, Logger: logger})
	router := httpapi.NewRouter(httpapi.Options{Logger: logger, Access: accessH, Incident: incH})

	// Create incident.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Gas Leak","kind":"hazmat","siteId":"s1"}`))
	req.Header.Set("Authorization", "Bearer op-key")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	ownerCookie := rec.Result().Cookies()[0]
	var created struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	incID := created.Incident.ID

	// Create responder invite & join.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/invites", bytes.NewBufferString(`{"role":"responder"}`))
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	var inv struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &inv)
	token := strings.TrimPrefix(inv.Link, "https://r.example/j#")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewBufferString(`{"token":"`+token+`","name":"Lee","org":"Fire"}`))
	router.ServeHTTP(rec, req)
	respCookie := rec.Result().Cookies()[0]

	// Responder cannot change status -> 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/status", bytes.NewBufferString(`{"status":"contained"}`))
	req.AddCookie(respCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("responder status update = %d, want 403", rec.Code)
	}

	// Owner cannot close via /status -> 400.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/status", bytes.NewBufferString(`{"status":"closed"}`))
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("close via /status = %d, want 400", rec.Code)
	}

	// Owner transitions active -> contained -> 200.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/status", bytes.NewBufferString(`{"status":"contained"}`))
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status update = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Responder can read snapshot showing updated status and participants.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incID+"/snapshot", nil)
	req.AddCookie(respCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot = %d, body = %s", rec.Code, rec.Body.String())
	}
	var snap struct {
		Seq      int64 `json:"seq"`
		Incident struct {
			Status string `json:"status"`
		} `json:"incident"`
		Participants []any `json:"participants"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &snap)
	if snap.Incident.Status != "contained" || len(snap.Participants) != 2 || snap.Seq < 4 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Hash chain must verify end-to-end across incident.started, joined, joined, status_changed.
	res, err := eventlog.Verify(ctx, db.New(pool), uuid.MustParse(incID))
	if err != nil || !res.Valid {
		t.Fatalf("verify chain failed: res=%+v err=%v", res, err)
	}
}
