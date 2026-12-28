package db_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func TestMigrationsAndImmutability(t *testing.T) {
	ctx := context.Background()

	pgContainer, err := tcpostgres.Run(ctx,
		"imresamu/postgis:17-3.5",
		tcpostgres.WithDatabase("incident_room"),
		tcpostgres.WithUsername("incident_owner"),
		tcpostgres.WithPassword("owner_test_pw"),
	)
	if err != nil {
		if os.Getenv("CI") == "true" || os.Getenv("REQUIRE_INTEGRATION") == "1" {
			t.Fatalf("failed to start postgis container: %v", err)
		}
		t.Skipf("skipping integration test (Docker/PostGIS unavailable): %v", err)
	}
	t.Cleanup(func() {
		if err := pgContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %v", err)
		}
	})

	ownerURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	// Wait briefly for PostGIS entrypoint to finish initializing.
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

	// Create non-owner runtime role before running migrations so grants apply.
	if _, err := ownerConn.Exec(ctx, `
		CREATE ROLE incident_app LOGIN PASSWORD 'app_test_pw'
		NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT
	`); err != nil {
		t.Fatalf("create incident_app role: %v", err)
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

	// Verify Down -> Up round-trip cleanly.
	if err := goose.DownTo(sqlDB, ".", 0); err != nil {
		t.Fatalf("goose down: %v", err)
	}
	if err := goose.Up(sqlDB, "."); err != nil {
		t.Fatalf("goose up (second pass): %v", err)
	}

	host, err := pgContainer.Host(ctx)
	if err != nil {
		t.Fatalf("container host: %v", err)
	}
	port, err := pgContainer.MappedPort(ctx, "5432")
	if err != nil {
		t.Fatalf("container port: %v", err)
	}
	appURL := "postgres://incident_app:app_test_pw@" + host + ":" + port.Port() + "/incident_room?sslmode=disable"
	appConn, err := pgx.Connect(ctx, appURL)
	if err != nil {
		t.Fatalf("connect incident_app: %v", err)
	}
	defer appConn.Close(ctx)

	now := time.Now().UTC().Truncate(time.Microsecond)
	const (
		incID     = "01950000-0000-7000-8000-000000000001"
		partID    = "01950000-0000-7000-8000-000000000002"
		inviteID  = "01950000-0000-7000-8000-000000000003"
		sessionID = "01950000-0000-7000-8000-000000000004"
		eventID   = "01950000-0000-7000-8000-000000000005"
		groupID   = "01950000-0000-7000-8000-000000000006"
	)
	invHash := sha256.Sum256([]byte("invite-token"))
	sessHash := sha256.Sum256([]byte("session-token"))
	evHash := sha256.Sum256([]byte("event-hash"))

	// Seed rows as the app role to confirm normal grants work.
	if _, err := appConn.Exec(ctx,
		`INSERT INTO incidents (id, title, kind, site_id, status, started_at) VALUES ($1, $2, $3, $4, 'active', $5)`,
		incID, "Warehouse Fire", "fire", "site-1", now,
	); err != nil {
		t.Fatalf("insert incident as app: %v", err)
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO participants (id, incident_id, display_name, org, role, callsign, joined_at) VALUES ($1, $2, $3, $4, 'owner', 'O1', $5)`,
		partID, incID, "Alex", "Site", now,
	); err != nil {
		t.Fatalf("insert participant as app: %v", err)
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO invites (id, incident_id, role, token_hash, expires_at) VALUES ($1, $2, 'responder', $3, $4)`,
		inviteID, incID, invHash[:], now.Add(time.Hour),
	); err != nil {
		t.Fatalf("insert invite as app: %v", err)
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO sessions (id, participant_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		sessionID, partID, sessHash[:], now.Add(time.Hour),
	); err != nil {
		t.Fatalf("insert session as app: %v", err)
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO events (incident_id, seq, id, type, actor_id, occurred_at, recorded_at, client_msg_id, body, prev_hash, hash)
		 VALUES ($1, 1, $2, 'incident.started', $3, $4, $4, 'm1', '{}', ''::bytea, $5)`,
		incID, eventID, partID, now, evHash[:],
	); err != nil {
		t.Fatalf("insert event as app: %v", err)
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO groups (id, incident_id, name) VALUES ($1, $2, 'East')`,
		groupID, incID,
	); err != nil {
		t.Fatalf("insert group as app: %v", err)
	}

	// Trigger rejects UPDATE and DELETE on events even as table owner.
	if _, err := ownerConn.Exec(ctx, `UPDATE events SET body = '{"tampered":true}' WHERE id = $1`, eventID); err == nil {
		t.Fatal("expected UPDATE events as owner to fail")
	}
	if _, err := ownerConn.Exec(ctx, `DELETE FROM events WHERE id = $1`, eventID); err == nil {
		t.Fatal("expected DELETE FROM events as owner to fail")
	}

	// Least-privilege app role also lacks UPDATE/DELETE privileges on events.
	if _, err := appConn.Exec(ctx, `UPDATE events SET body = '{"tampered":true}' WHERE id = $1`, eventID); err == nil {
		t.Fatal("expected UPDATE events as incident_app to fail")
	}
	if _, err := appConn.Exec(ctx, `DELETE FROM events WHERE id = $1`, eventID); err == nil {
		t.Fatal("expected DELETE FROM events as incident_app to fail")
	}

	// Close the incident and verify record tables reject writes while invites/sessions remain revocable.
	if _, err := appConn.Exec(ctx, `UPDATE incidents SET status = 'closed', ended_at = $2 WHERE id = $1`, incID, now); err != nil {
		t.Fatalf("close incident: %v", err)
	}
	if _, err := ownerConn.Exec(ctx, `UPDATE incidents SET status = 'active' WHERE id = $1`, incID); err == nil {
		t.Fatal("expected reopening closed incident to fail")
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO events (incident_id, seq, id, type, actor_id, occurred_at, recorded_at, client_msg_id, body, prev_hash, hash)
		 VALUES ($1, 2, '01950000-0000-7000-8000-000000000099', 'message.sent', $2, $3, $3, 'm2', '{}', $4, $4)`,
		incID, partID, now, evHash[:],
	); err == nil {
		t.Fatal("expected INSERT into events on closed incident to fail")
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO receipts (event_id, participant_id, delivered_at) VALUES ($1, $2, $3)`,
		eventID, partID, now,
	); err == nil {
		t.Fatal("expected INSERT into receipts on closed incident to fail")
	}
	if _, err := appConn.Exec(ctx,
		`INSERT INTO group_members (group_id, participant_id, added_at) VALUES ($1, $2, $3)`,
		groupID, partID, now,
	); err == nil {
		t.Fatal("expected INSERT into group_members on closed incident to fail")
	}
	if _, err := appConn.Exec(ctx, `UPDATE invites SET revoked_at = $2 WHERE id = $1`, inviteID, now); err != nil {
		t.Fatalf("expected revoking invite after close to succeed: %v", err)
	}
	if _, err := appConn.Exec(ctx, `UPDATE sessions SET revoked_at = $2 WHERE id = $1`, sessionID, now); err != nil {
		t.Fatalf("expected revoking session after close to succeed: %v", err)
	}
}
