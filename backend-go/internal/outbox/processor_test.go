package outbox

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRetryDelayIsExponentialAndBounded(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 0, want: time.Second},
		{attempt: 1, want: time.Second},
		{attempt: 2, want: 2 * time.Second},
		{attempt: 4, want: 8 * time.Second},
		{attempt: 20, want: maxRetryDelay},
	}
	for _, tt := range tests {
		if got := retryDelay(tt.attempt); got != tt.want {
			t.Errorf("retryDelay(%d) = %s, want %s", tt.attempt, got, tt.want)
		}
	}
}

// Outbox integration tests require a dedicated disposable database. They never
// fall back to TEST_DATABASE_URL or the shared development database.
func openOutboxTestDB(t *testing.T) *database.DB {
	t.Helper()
	url := os.Getenv("OUTBOX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set OUTBOX_TEST_DATABASE_URL to a dedicated disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	adminCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	schema := "outbox_test_" + uuid.NewString()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+pgxIdentifier(schema)); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	connCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	connCfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, connCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TYPE "DomainEventStatus" AS ENUM ('PENDING', 'PROCESSING', 'DONE', 'FAILED')`); err != nil {
		pool.Close()
		_, _ = admin.Exec(ctx, `DROP SCHEMA `+pgxIdentifier(schema)+` CASCADE`)
		admin.Close()
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE "DomainEvent" (
			"id" TEXT PRIMARY KEY,
			"type" TEXT NOT NULL,
			"aggregateType" TEXT NOT NULL,
			"aggregateId" TEXT NOT NULL,
			"actorId" TEXT,
			"payload" JSONB NOT NULL,
			"status" "DomainEventStatus" NOT NULL DEFAULT 'PENDING',
			"attempts" INTEGER NOT NULL DEFAULT 0,
			"availableAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
			"lastError" TEXT,
			"createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
			"processedAt" TIMESTAMP(3)
		)`); err != nil {
		pool.Close()
		_, _ = admin.Exec(ctx, `DROP SCHEMA `+pgxIdentifier(schema)+` CASCADE`)
		admin.Close()
		t.Fatal(err)
	}
	db := &database.DB{Pool: pool}
	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = admin.Exec(cleanupCtx, `DROP SCHEMA `+pgxIdentifier(schema)+` CASCADE`)
		admin.Close()
	})
	return db
}

func pgxIdentifier(s string) string { return `"` + s + `"` }

func insertTestEvent(t *testing.T, db *database.DB, id string, now time.Time) {
	t.Helper()
	_, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","payload","availableAt","createdAt")
		VALUES ($1,'test.event','Test',$1,'{}'::jsonb,$2,$2)`, id, now)
	if err != nil {
		t.Fatal(err)
	}
}

func testProcessor(db *database.DB, now *time.Time) *Processor {
	p := NewProcessor(db, nil, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	p.SetClock(func() time.Time { return *now })
	return p
}

func TestCompetingWorkersClaimEventOnce(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	insertTestEvent(t, db, uuid.NewString(), now)
	processors := []*Processor{testProcessor(db, &now), testProcessor(db, &now)}
	start := make(chan struct{})
	counts := make(chan int, len(processors))
	errs := make(chan error, len(processors))
	var wg sync.WaitGroup
	for _, p := range processors {
		wg.Add(1)
		go func(p *Processor) {
			defer wg.Done()
			<-start
			events, err := p.claimBatch(context.Background(), 1)
			counts <- len(events)
			errs <- err
		}(p)
	}
	close(start)
	wg.Wait()
	close(counts)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	total := 0
	for count := range counts {
		total += count
	}
	if total != 1 {
		t.Fatalf("combined claims = %d, want exactly 1", total)
	}
}

func TestExpiredClaimCanBeRecovered(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	id := uuid.NewString()
	insertTestEvent(t, db, id, now)
	p := testProcessor(db, &now)
	first, err := p.claimBatch(context.Background(), 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("initial claim = %d, err %v", len(first), err)
	}
	now = now.Add(claimLease + time.Millisecond)
	second, err := p.claimBatch(context.Background(), 1)
	if err != nil || len(second) != 1 || second[0].ID != id {
		t.Fatalf("recovered claim = %#v, err %v", second, err)
	}
}

func TestRetryExhaustionLeavesTerminalFailure(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	id := uuid.NewString()
	insertTestEvent(t, db, id, now)
	p := testProcessor(db, &now)
	var calls int
	p.RegisterHandler("test.event", func(context.Context, DomainEventRow) error {
		calls++
		return errors.New("temporary delivery failure")
	})
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if _, err := p.ProcessBatch(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
		var available time.Time
		if err := db.Pool.QueryRow(context.Background(), `SELECT "availableAt" FROM "DomainEvent" WHERE "id" = $1`, id).Scan(&available); err != nil {
			t.Fatal(err)
		}
		now = available.Add(time.Millisecond)
	}
	var status string
	var attempts int
	if err := db.Pool.QueryRow(context.Background(), `SELECT "status"::text,"attempts" FROM "DomainEvent" WHERE "id" = $1`, id).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "FAILED" || attempts != maxAttempts || calls != maxAttempts {
		t.Fatalf("status=%s attempts=%d calls=%d; want FAILED/%d/%d", status, attempts, calls, maxAttempts, maxAttempts)
	}
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 || calls != maxAttempts {
		t.Fatalf("terminal event was processed again: processed=%d calls=%d err=%v", n, calls, err)
	}
}

func TestCompletedEventCannotBeProcessedAgain(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	insertTestEvent(t, db, uuid.NewString(), now)
	p := testProcessor(db, &now)
	var calls int
	p.RegisterHandler("test.event", func(context.Context, DomainEventRow) error { calls++; return nil })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 1 {
		t.Fatalf("first ProcessBatch = %d, %v; want 1, nil", n, err)
	}
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 || calls != 1 {
		t.Fatalf("second ProcessBatch = %d calls=%d err=%v; want 0 calls=1", n, calls, err)
	}
}
