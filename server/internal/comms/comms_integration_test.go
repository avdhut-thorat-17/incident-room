package comms_test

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
	"github.com/avdhut-thorat-17/incident-room/server/internal/comms"
	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/internal/httpapi"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestDirectMessagePrivacyReceiptsAndComms(t *testing.T) {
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
	commsH := comms.NewHandler(comms.Options{Pool: pool, Logger: logger})
	router := httpapi.NewRouter(httpapi.Options{Logger: logger, Access: accessH, Comms: commsH})

	// Create incident (owner = A).
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"Fire","kind":"fire","siteId":"s1"}`))
	req.Header.Set("Authorization", "Bearer op-key")
	router.ServeHTTP(rec, req)
	ownerCookie := rec.Result().Cookies()[0]
	var incResp struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &incResp)
	incID := incResp.Incident.ID

	join := func(role, name string) (*http.Cookie, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/invites", bytes.NewBufferString(`{"role":"`+role+`"}`))
		req.AddCookie(ownerCookie)
		router.ServeHTTP(rec, req)
		var inv struct {
			Link string `json:"link"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &inv)
		tok := strings.TrimPrefix(inv.Link, "https://r.example/j#")
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewBufferString(`{"token":"`+tok+`","name":"`+name+`","org":"Fire"}`))
		router.ServeHTTP(rec, req)
		var jr struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &jr)
		return rec.Result().Cookies()[0], jr.Participant.ID
	}

	bCookie, bID := join("responder", "Bob")
	cCookie, _ := join("responder", "Carol")

	// Owner sends direct order to Bob with Idempotency-Key.
	dmBody := `{"text":"Pull back from Tank 3","priority":"order","audienceIds":["` + bID + `"],"composedAgeMs":5000}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/messages", bytes.NewBufferString(dmBody))
	req.Header.Set("Idempotency-Key", "dm-1")
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send DM status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var dmResp struct {
		EventID string `json:"eventId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dmResp)

	// Retry with same Idempotency-Key -> 200 duplicate.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/messages", bytes.NewBufferString(dmBody))
	req.Header.Set("Idempotency-Key", "dm-1")
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate DM status = %d, want 200", rec.Code)
	}

	// Bob sees the direct message.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incID+"/messages", nil)
	req.AddCookie(bCookie)
	router.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Pull back from Tank 3") {
		t.Fatalf("Bob must see DM: %s", rec.Body.String())
	}

	// Carol (third party) MUST NOT see the direct message!
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incID+"/messages", nil)
	req.AddCookie(cCookie)
	router.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "Pull back from Tank 3") {
		t.Fatalf("Carol leaked direct message: %s", rec.Body.String())
	}

	// Carol cannot ack Bob's direct message -> 403.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/messages/"+dmResp.EventID+"/ack", bytes.NewBufferString(`{"response":"Copy"}`))
	req.AddCookie(cCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("Carol ack DM status = %d, want 403", rec.Code)
	}

	// Bob acks with quick reply "Copy".
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/messages/"+dmResp.EventID+"/ack", bytes.NewBufferString(`{"response":"Copy"}`))
	req.AddCookie(bCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Bob ack status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Owner sees receipt with ackResponse "Copy".
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incID+"/messages/"+dmResp.EventID+"/receipts", nil)
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"ackResponse":"Copy"`) {
		t.Fatalf("missing Copy receipt: %s", rec.Body.String())
	}

	// Roll call started + answered.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/rollcalls", bytes.NewBufferString(`{"message":"Head count"}`))
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start rollcall status = %d", rec.Code)
	}
	var rcResp struct {
		RollcallID string `json:"rollcallId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rcResp)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/rollcalls/"+rcResp.RollcallID+"/answer", bytes.NewBufferString(`{"status":"OK"}`))
	req.AddCookie(bCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("answer rollcall status = %d", rec.Code)
	}

	// Drone request created by Bob, accepted by owner.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incID+"/requests", bytes.NewBufferString(`{"kind":"look_here","lat":18.52,"lon":73.85}`))
	req.AddCookie(bCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create request status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var drResp struct {
		Request struct {
			ID string `json:"id"`
		} `json:"request"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &drResp)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/incidents/"+incID+"/requests/"+drResp.Request.ID, bytes.NewBufferString(`{"status":"accepted"}`))
	req.AddCookie(ownerCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept request status = %d", rec.Code)
	}

	// Full hash chain verifies!
	res, err := eventlog.Verify(ctx, db.New(pool), uuid.MustParse(incID))
	if err != nil || !res.Valid {
		t.Fatalf("verify chain failed: %+v err=%v", res, err)
	}
}
