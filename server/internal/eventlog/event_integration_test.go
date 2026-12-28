package eventlog_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/avdhut-thorat-17/incident-room/server/internal/db"
	"github.com/avdhut-thorat-17/incident-room/server/internal/eventlog"
	"github.com/avdhut-thorat-17/incident-room/server/migrations"
)

func setupEventlogDB(t *testing.T) (*pgxpool.Pool, uuid.UUID, uuid.UUID) {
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

	incID, _ := uuid.NewV7()
	actorID, _ := uuid.NewV7()
	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := pool.Exec(ctx,
		`INSERT INTO incidents (id, title, kind, site_id, status, started_at) VALUES ($1, 'Fire', 'fire', 's1', 'active', $2)`,
		incID, now,
	); err != nil {
		t.Fatalf("seed incident: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO participants (id, incident_id, display_name, org, role, callsign, joined_at) VALUES ($1, $2, 'Op', 'Site', 'owner', 'O1', $3)`,
		actorID, incID, now,
	); err != nil {
		t.Fatalf("seed participant: %v", err)
	}
	return pool, incID, actorID
}

func TestConcurrentAppendsAndIntegrity(t *testing.T) {
	pool, incID, actorID := setupEventlogDB(t)
	ctx := context.Background()

	const total = 100
	var wg sync.WaitGroup
	errCh := make(chan error, total)
	start := make(chan struct{})

	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			tx, err := pool.Begin(ctx)
			if err != nil {
				errCh <- err
				return
			}
			defer tx.Rollback(ctx)

			key := fmt.Sprintf("msg-%d", idx)
			body := fmt.Sprintf(`{"idx":%d,"text":"event %d"}`, idx, idx)
			if _, dup, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
				IncidentID:  incID,
				Type:        "message.sent",
				ActorID:     &actorID,
				ClientMsgID: &key,
				Body:        body,
			}); err != nil {
				errCh <- err
				return
			} else if dup {
				errCh <- fmt.Errorf("unexpected duplicate for %s", key)
				return
			}
			if err := tx.Commit(ctx); err != nil {
				errCh <- err
			}
		}(i)
	}

	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("parallel append failed: %v", err)
	}

	q := db.New(pool)
	res, err := eventlog.Verify(ctx, q, incID)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !res.Valid || res.Count != total || res.LastSeq != total {
		t.Fatalf("unexpected verify result: %+v", res)
	}

	// Concurrent idempotency race: 10 retries with identical (actor_id, client_msg_id).
	const raceCount = 10
	const sharedKey = "retry-key-1"
	var dups atomic.Int32
	var created atomic.Int32
	ids := make(chan uuid.UUID, raceCount)
	start = make(chan struct{})
	for i := 0; i < raceCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Errorf("begin race tx: %v", err)
				return
			}
			defer tx.Rollback(ctx)
			k := sharedKey
			ev, dup, err := eventlog.Append(ctx, tx, eventlog.AppendParams{
				IncidentID:  incID,
				Type:        "message.sent",
				ActorID:     &actorID,
				ClientMsgID: &k,
				Body:        `{"text":"once"}`,
			})
			if err != nil {
				t.Errorf("race append: %v", err)
				return
			}
			if err := tx.Commit(ctx); err != nil {
				t.Errorf("race commit: %v", err)
				return
			}
			if dup {
				dups.Add(1)
			} else {
				created.Add(1)
			}
			ids <- ev.ID
		}()
	}
	close(start)
	wg.Wait()
	close(ids)

	if created.Load() != 1 || dups.Load() != raceCount-1 {
		t.Fatalf("created=%d dups=%d, want created=1 dups=%d", created.Load(), dups.Load(), raceCount-1)
	}
	var firstID uuid.UUID
	for id := range ids {
		if firstID == uuid.Nil {
			firstID = id
		} else if id != firstID {
			t.Fatalf("race returned distinct event IDs: %s vs %s", firstID, id)
		}
	}

	// Rolled-back append leaves NO gap.
	rbTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin rollback tx: %v", err)
	}
	if _, _, err := eventlog.Append(ctx, rbTx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "alert.raised",
		Body:       `{"reason":"rolled-back"}`,
	}); err != nil {
		t.Fatalf("append before rollback: %v", err)
	}
	_ = rbTx.Rollback(ctx)

	afterTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin after tx: %v", err)
	}
	defer afterTx.Rollback(ctx)
	evAfter, _, err := eventlog.Append(ctx, afterTx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "alert.raised",
		Body:       `{"reason":"committed"}`,
	})
	if err != nil {
		t.Fatalf("append after rollback: %v", err)
	}
	if err := afterTx.Commit(ctx); err != nil {
		t.Fatalf("commit after rollback: %v", err)
	}
	if evAfter.Seq != total+2 {
		t.Fatalf("seq after rollback = %d, want %d (no gap)", evAfter.Seq, total+2)
	}

	res, err = eventlog.Verify(ctx, q, incID)
	if err != nil || !res.Valid {
		t.Fatalf("verify after race & rollback failed: res=%+v err=%v", res, err)
	}

	// Closed incident rejects appends with ErrIncidentClosed.
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	if _, err := pool.Exec(ctx, `UPDATE incidents SET status = 'closed', ended_at = $2 WHERE id = $1`, incID, now); err != nil {
		t.Fatalf("close incident: %v", err)
	}
	closedTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin closed tx: %v", err)
	}
	defer closedTx.Rollback(ctx)
	_, _, err = eventlog.Append(ctx, closedTx, eventlog.AppendParams{
		IncidentID: incID,
		Type:       "message.sent",
		Body:       `{}`,
	})
	if !errors.Is(err, eventlog.ErrIncidentClosed) {
		t.Fatalf("expected ErrIncidentClosed, got %v", err)
	}
}
