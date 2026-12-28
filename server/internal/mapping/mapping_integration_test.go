package mapping_test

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
	"github.com/avdhut-thorat-17/incident-room/server/internal/mapping"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestVersionedIncidentArea(t *testing.T) {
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
	mapH := mapping.NewHandler(mapping.Options{Pool: pool, Logger: logger})
	router := httpapi.NewRouter(httpapi.Options{Logger: logger, Access: accessH, Mapping: mapH})

	createInc := func(title string) (string, *http.Cookie) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents", bytes.NewBufferString(`{"title":"`+title+`","kind":"fire","siteId":"s1"}`))
		req.Header.Set("Authorization", "Bearer op-key")
		router.ServeHTTP(rec, req)
		var out struct {
			Incident struct {
				ID string `json:"id"`
			} `json:"incident"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Incident.ID, rec.Result().Cookies()[0]
	}

	incA, ownerA := createInc("A")
	incB, ownerB := createInc("B")

	joinRole := func(role string) *http.Cookie {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA+"/invites", bytes.NewBufferString(`{"role":"`+role+`"}`))
		req.AddCookie(ownerA)
		router.ServeHTTP(rec, req)
		var inv struct {
			Link string `json:"link"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &inv)
		tok := strings.TrimPrefix(inv.Link, "https://r.example/j#")
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewBufferString(`{"token":"`+tok+`","name":"U","org":"Fire"}`))
		router.ServeHTTP(rec, req)
		return rec.Result().Cookies()[0]
	}

	respCookie := joinRole("responder")
	obsCookie := joinRole("observer")

	poly1 := `{"kind":"incident_area","label":"Fire Perimeter","geom":{"type":"Polygon","coordinates":[[[73.856,18.520],[73.857,18.520],[73.857,18.521],[73.856,18.521],[73.856,18.520]]]}}`

	// Observer cannot create zones/incident_area -> 403.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA+"/features", bytes.NewBufferString(poly1))
	req.AddCookie(obsCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("observer create feature = %d, want 403", rec.Code)
	}

	// Responder creates v1 -> 201, callsign A1.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/incidents/"+incA+"/features", bytes.NewBufferString(poly1))
	req.AddCookie(respCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create v1 = %d, body = %s", rec.Code, rec.Body.String())
	}
	var v1 struct {
		Feature struct {
			ID       string `json:"id"`
			Version  int32  `json:"version"`
			Callsign string `json:"callsign"`
		} `json:"feature"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v1)
	if v1.Feature.Version != 1 || v1.Feature.Callsign != "A1" {
		t.Fatalf("unexpected v1: %+v", v1.Feature)
	}

	// Cross-incident update -> 404.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/incidents/"+incB+"/features/"+v1.Feature.ID, bytes.NewBufferString(`{"label":"Hack"}`))
	req.AddCookie(ownerB)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-incident patch = %d, want 404", rec.Code)
	}

	// Update creates v2, supersedes v1, preserves id and callsign.
	patchBody := `{"label":"Expanded Perimeter","geom":{"type":"Polygon","coordinates":[[[73.855,18.519],[73.858,18.519],[73.858,18.522],[73.855,18.522],[73.855,18.519]]]}}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/incidents/"+incA+"/features/"+v1.Feature.ID, bytes.NewBufferString(patchBody))
	req.AddCookie(respCookie)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch v2 = %d, body = %s", rec.Code, rec.Body.String())
	}
	var v2 struct {
		Feature struct {
			ID       string `json:"id"`
			Version  int32  `json:"version"`
			Callsign string `json:"callsign"`
			Label    string `json:"label"`
		} `json:"feature"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v2)
	if v2.Feature.ID != v1.Feature.ID || v2.Feature.Version != 2 || v2.Feature.Callsign != "A1" {
		t.Fatalf("unexpected v2: %+v", v2.Feature)
	}

	// List active features returns ONLY v2.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/incidents/"+incA+"/features", nil)
	req.AddCookie(obsCookie)
	router.ServeHTTP(rec, req)
	var list struct {
		Features []struct {
			Version int32 `json:"version"`
		} `json:"features"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Features) != 1 || list.Features[0].Version != 2 {
		t.Fatalf("expected only active v2, got %+v", list.Features)
	}

	// Hash chain verifies end-to-end.
	res, err := eventlog.Verify(ctx, db.New(pool), uuid.MustParse(incA))
	if err != nil || !res.Valid {
		t.Fatalf("verify chain failed: res=%+v err=%v", res, err)
	}
}
