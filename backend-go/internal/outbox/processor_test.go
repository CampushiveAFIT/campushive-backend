package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	eventsvc "campus-hive/backend-go/internal/events"
	"campus-hive/backend-go/internal/notifications"
	"campus-hive/backend-go/internal/push"
	"campus-hive/backend-go/internal/realtime"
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
			"updatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
			"processedAt" TIMESTAMP(3)
		)`); err != nil {
		pool.Close()
		_, _ = admin.Exec(ctx, `DROP SCHEMA `+pgxIdentifier(schema)+` CASCADE`)
		admin.Close()
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TYPE "NotificationType" AS ENUM ('LIKE','COMMENT','FOLLOW','EVENT_CANCELLED','MENTION')`,
		`CREATE TABLE "User" ("id" TEXT PRIMARY KEY,"displayName" TEXT,"email" TEXT,"avatarUrl" TEXT,"isActive" BOOLEAN NOT NULL DEFAULT true)`,
		`CREATE TABLE "Notification" ("id" TEXT PRIMARY KEY,"recipientId" TEXT NOT NULL,"actorId" TEXT,"type" "NotificationType" NOT NULL,"title" TEXT NOT NULL,"body" TEXT,"data" JSONB,"isRead" BOOLEAN NOT NULL DEFAULT false,"readAt" TIMESTAMP(3),"createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,"dedupeKey" TEXT UNIQUE)`,
		`CREATE TABLE "NotificationPreference" ("userId" TEXT PRIMARY KEY,"likesEnabled" BOOLEAN NOT NULL DEFAULT true,"commentsEnabled" BOOLEAN NOT NULL DEFAULT true,"followsEnabled" BOOLEAN NOT NULL DEFAULT true,"eventUpdatesEnabled" BOOLEAN NOT NULL DEFAULT true)`,
		`CREATE TABLE "Post" ("id" TEXT PRIMARY KEY,"authorId" TEXT NOT NULL,"deletedAt" TIMESTAMP(3))`,
		`CREATE TABLE "PostMention" ("postId" TEXT NOT NULL,"userId" TEXT NOT NULL,PRIMARY KEY("postId","userId"))`,
		`CREATE TABLE "Comment" ("id" TEXT PRIMARY KEY,"postId" TEXT NOT NULL,"content" TEXT NOT NULL,"deletedAt" TIMESTAMP(3))`,
		`CREATE TABLE "Follow" ("id" TEXT PRIMARY KEY,"followerId" TEXT NOT NULL,"followingId" TEXT NOT NULL)`,
		`CREATE TABLE "Event" ("id" TEXT PRIMARY KEY,"organizerId" TEXT NOT NULL DEFAULT '',"universityId" TEXT NOT NULL DEFAULT '',"communityId" TEXT,"title" TEXT NOT NULL DEFAULT '',"description" TEXT,"type" TEXT NOT NULL DEFAULT '',"location" TEXT,"startsAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,"endsAt" TIMESTAMP(3),"capacity" INTEGER NOT NULL DEFAULT 0,"registeredCount" INTEGER NOT NULL DEFAULT 0,"registrationDeadline" TIMESTAMP(3),"visibility" TEXT NOT NULL DEFAULT 'PUBLIC',"status" TEXT NOT NULL,"createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,"updatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE "Ticket" ("id" TEXT PRIMARY KEY,"eventId" TEXT NOT NULL,"userId" TEXT NOT NULL,"status" TEXT NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			pool.Close()
			_, _ = admin.Exec(ctx, `DROP SCHEMA `+pgxIdentifier(schema)+` CASCADE`)
			admin.Close()
			t.Fatal(err)
		}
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

func insertDomainEvent(t *testing.T, db *database.DB, id, kind string, actorID *string, payload string, now time.Time) {
	t.Helper()
	_, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","actorId","payload","availableAt","createdAt","updatedAt")
		VALUES ($1,$2,'Test',$1,$3,$4::jsonb,$5,$5,$5)`, id, kind, actorID, payload, now)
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
	if err := p.markDone(context.Background(), first[0]); !errors.Is(err, errClaimLost) {
		t.Fatalf("expired worker acknowledgement error = %v, want claim-lost", err)
	}
	if err := p.markDone(context.Background(), second[0]); err != nil {
		t.Fatalf("current worker acknowledgement: %v", err)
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

func TestUnsupportedDomainEventIsRetriedInsteadOfMarkedDone(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	id := uuid.NewString()
	insertTestEvent(t, db, id, now)
	p := testProcessor(db, &now)
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("unsupported event ProcessBatch = %d, %v; want 0, nil", n, err)
	}
	var status string
	var attempts int
	if err := db.Pool.QueryRow(context.Background(), `SELECT "status"::text,"attempts" FROM "DomainEvent" WHERE "id"=$1`, id).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "PENDING" || attempts != 1 {
		t.Fatalf("unsupported event status=%s attempts=%d; want PENDING and 1 retry", status, attempts)
	}
}

func TestPostCreatedIsAnIntentionalNotificationNoop(t *testing.T) {
	p := NewProcessor(&database.DB{}, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	err := p.processEvent(context.Background(), DomainEventRow{Type: "post.created", Payload: []byte(`{"postId":"post-1"}`)})
	if err != nil {
		t.Fatalf("post.created notification no-op: %v", err)
	}
}

type recordingEmitter struct {
	mu         sync.Mutex
	userIDs    []string
	payloadIDs []string
	failedOnce bool
	permanent  error
	calls      int
}

func (e *recordingEmitter) EmitToUser(userID string, _ any) {}
func (e *recordingEmitter) EmitNotificationToUser(_ context.Context, userID string, payload any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.permanent != nil {
		return e.permanent
	}
	if e.failedOnce {
		e.failedOnce = false
		return errors.New("temporary realtime failure")
	}
	e.userIDs = append(e.userIDs, userID)
	if view, ok := payload.(notifications.NotificationView); ok {
		e.payloadIDs = append(e.payloadIDs, view.ID)
	}
	return nil
}
func (e *recordingEmitter) EmitMessageCreated([]string, any) {}
func (e *recordingEmitter) EmitMessageUpdated([]string, any) {}
func (e *recordingEmitter) EmitMessageDeleted([]string, any) {}

type recordingPusher struct {
	mu       sync.Mutex
	calls    []string
	tags     []string
	failNext bool
	failure  error
}

type cancelWaitingPusher struct{ started chan struct{} }

func (p *cancelWaitingPusher) SendToUser(ctx context.Context, _ string, _ push.Payload) error {
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}

func (p *recordingPusher) SendToUser(_ context.Context, userID string, payload push.Payload) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, userID)
	p.tags = append(p.tags, payload.Tag)
	if p.failNext {
		p.failNext = false
		if p.failure != nil {
			return p.failure
		}
		return errors.New("temporary push failure")
	}
	return nil
}

func seedDelivery(t *testing.T, db *database.DB, notificationID, recipientID, eventID, eventType string, now time.Time) {
	t.Helper()
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "Notification" ("id","recipientId","type","title","data","createdAt") VALUES ($1,$2,'LIKE','Test','{}'::jsonb,$3) ON CONFLICT ("id") DO NOTHING`, notificationID, recipientID, now); err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf(`{"notificationId":%q,"recipientId":%q}`, notificationID, recipientID)
	insertDomainEvent(t, db, eventID, eventType, nil, payload, now)
}

func TestInactiveRecipientIsPermanentlyUndeliverable(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","isActive") VALUES ('suspended',false)`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-inactive", "suspended", "push-inactive", "notification.push", now)
	seedDelivery(t, db, "notification-inactive-rt", "suspended", "rt-inactive", "notification.realtime", now)
	emitter := &recordingEmitter{permanent: realtime.ErrNotificationRecipientInactive}
	pusher := &recordingPusher{}
	p := NewProcessor(db, emitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 0 {
		t.Fatalf("ProcessBatch=%d,%v; want 0,nil", n, err)
	}
	assertDeliveryState(t, db, "push-inactive", "FAILED", 0, "recipient is inactive")
	assertDeliveryState(t, db, "rt-inactive", "FAILED", 0, "recipient is inactive")
	if len(pusher.calls) != 0 {
		t.Fatalf("push dispatched to inactive recipient: %v", pusher.calls)
	}
}

func TestSuspensionDuringRetrySuppressesLaterPush(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-retry", "recipient", "push-retry", "notification.push", now)
	pusher := &recordingPusher{failNext: true}
	p := NewProcessor(db, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("first ProcessBatch=%d,%v", n, err)
	}
	assertDeliveryState(t, db, "push-retry", "PENDING", 1, "")
	if _, err := db.Pool.Exec(context.Background(), `UPDATE "User" SET "isActive"=false WHERE "id"='recipient'`); err != nil {
		t.Fatal(err)
	}
	now = now.Add(retryDelay(1))
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("retry ProcessBatch=%d,%v", n, err)
	}
	assertDeliveryState(t, db, "push-retry", "FAILED", 1, "recipient is inactive")
	if len(pusher.calls) != 1 {
		t.Fatalf("push attempts=%d; want only initial transient attempt", len(pusher.calls))
	}
}

func TestDeliveryDatabaseFailureIsRetried(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-db", "recipient", "push-db", "notification.push", now)
	if _, err := db.Pool.Exec(context.Background(), `ALTER TABLE "User" RENAME TO "UserUnavailable"`); err != nil {
		t.Fatal(err)
	}
	p := NewProcessor(db, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), &recordingPusher{})
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("ProcessBatch=%d,%v", n, err)
	}
	if _, err := db.Pool.Exec(context.Background(), `ALTER TABLE "UserUnavailable" RENAME TO "User"`); err != nil {
		t.Fatal(err)
	}
	assertDeliveryState(t, db, "push-db", "PENDING", 1, "")
}

func TestDuplicateDeliveryUsesStableNotificationIdentity(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-duplicate", "recipient", "push-duplicate", "notification.push", now)
	seedDelivery(t, db, "notification-duplicate", "recipient", "rt-duplicate", "notification.realtime", now)
	emitter := &recordingEmitter{}
	pusher := &recordingPusher{}
	p := NewProcessor(db, emitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	delivery := DomainEventRow{Payload: []byte(`{"notificationId":"notification-duplicate","recipientId":"recipient"}`)}
	for i := 0; i < 2; i++ {
		if err := p.handleNotificationPush(context.Background(), delivery); err != nil {
			t.Fatalf("push duplicate %d: %v", i, err)
		}
		if err := p.handleNotificationRealtime(context.Background(), delivery); err != nil {
			t.Fatalf("realtime duplicate %d: %v", i, err)
		}
	}
	if len(pusher.tags) != 2 || pusher.tags[0] != "notification-duplicate" || pusher.tags[1] != pusher.tags[0] {
		t.Fatalf("push idempotency tags=%v", pusher.tags)
	}
	if len(emitter.payloadIDs) != 2 || emitter.payloadIDs[0] != "notification-duplicate" || emitter.payloadIDs[1] != emitter.payloadIDs[0] {
		t.Fatalf("realtime notification IDs=%v", emitter.payloadIDs)
	}
}

func TestRealtimeFailureDoesNotBlockSuccessfulPush(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-rt-fails", "recipient", "push-independent-1", "notification.push", now)
	seedDelivery(t, db, "notification-rt-fails", "recipient", "rt-independent-1", "notification.realtime", now)
	emitter := &recordingEmitter{failedOnce: true}
	pusher := &recordingPusher{}
	p := NewProcessor(db, emitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 1 {
		t.Fatalf("ProcessBatch=%d,%v; want one successful lane", n, err)
	}
	assertDeliveryState(t, db, "push-independent-1", "DONE", 0, "")
	assertDeliveryState(t, db, "rt-independent-1", "PENDING", 1, "")
	if len(pusher.calls) != 1 || emitter.calls != 1 {
		t.Fatalf("push calls=%d realtime calls=%d; want 1 each", len(pusher.calls), emitter.calls)
	}
}

func TestPushFailureDoesNotBlockSuccessfulRealtime(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-push-fails", "recipient", "push-independent-2", "notification.push", now)
	seedDelivery(t, db, "notification-push-fails", "recipient", "rt-independent-2", "notification.realtime", now)
	emitter := &recordingEmitter{}
	pusher := &recordingPusher{failNext: true}
	p := NewProcessor(db, emitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 1 {
		t.Fatalf("ProcessBatch=%d,%v; want one successful lane", n, err)
	}
	assertDeliveryState(t, db, "push-independent-2", "PENDING", 1, "")
	assertDeliveryState(t, db, "rt-independent-2", "DONE", 0, "")
	if len(pusher.calls) != 1 || emitter.calls != 1 {
		t.Fatalf("push calls=%d realtime calls=%d; want 1 each", len(pusher.calls), emitter.calls)
	}
}

func TestCanceledProviderContextIsRetried(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-context", "recipient", "push-context", "notification.push", now)
	pusher := &recordingPusher{failNext: true, failure: context.Canceled}
	p := NewProcessor(db, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("ProcessBatch=%d,%v; want retryable result", n, err)
	}
	assertDeliveryState(t, db, "push-context", "PENDING", 1, "")
}

func TestWorkerContextCancellationPersistsRetry(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-worker-cancel", "recipient", "push-worker-cancel", "notification.push", now)
	pusher := &cancelWaitingPusher{started: make(chan struct{})}
	p := NewProcessor(db, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct {
		processed int
		err       error
	}, 1)
	go func() {
		processed, err := p.ProcessBatch(ctx, 1)
		done <- struct {
			processed int
			err       error
		}{processed, err}
	}()
	<-pusher.started
	cancel()
	result := <-done
	if result.err != nil || result.processed != 0 {
		t.Fatalf("ProcessBatch=%d,%v; want zero processed with retry recorded", result.processed, result.err)
	}
	assertDeliveryState(t, db, "push-worker-cancel", "PENDING", 1, "context canceled")
}

func TestMissingCheckedEmitterFailsClosedAndRetries(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ('recipient')`); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, db, "notification-no-emitter", "recipient", "rt-no-emitter", "notification.realtime", now)
	p := NewProcessor(db, nil, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("ProcessBatch=%d,%v; want retry", n, err)
	}
	assertDeliveryState(t, db, "rt-no-emitter", "PENDING", 1, "checked notification emitter is unavailable")
}

func assertDeliveryState(t *testing.T, db *database.DB, id, status string, attempts int, errorFragment string) {
	t.Helper()
	var gotStatus string
	var gotAttempts int
	var lastError *string
	if err := db.Pool.QueryRow(context.Background(), `SELECT "status"::text,"attempts","lastError" FROM "DomainEvent" WHERE "id"=$1`, id).Scan(&gotStatus, &gotAttempts, &lastError); err != nil {
		t.Fatal(err)
	}
	if gotStatus != status || gotAttempts != attempts {
		t.Fatalf("event %s state=%s attempts=%d; want %s attempts=%d", id, gotStatus, gotAttempts, status, attempts)
	}
	if errorFragment != "" && (lastError == nil || !strings.Contains(*lastError, errorFragment)) {
		t.Fatalf("event %s lastError=%v; want fragment %q", id, lastError, errorFragment)
	}
}

func TestNotificationDomainEventsAndPushRecoveryEndToEnd(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, row := range []struct{ id, name string }{{"actor", "Amina"}, {"post-owner", "Tunde"}, {"follower-owner", "Zara"}, {"ticket-holder", "Bola"}, {"mention-user", "Nneka"}} {
		if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","displayName","email") VALUES ($1,$2,$3)`, row.id, row.name, row.id+"@example.test"); err != nil {
			t.Fatal(err)
		}
	}
	for _, seed := range []string{
		`INSERT INTO "Post" ("id","authorId","deletedAt") VALUES ('post-like','post-owner',NULL),('post-comment','post-owner',NULL),('post-mention','actor',NULL),('post-deleted','actor',CURRENT_TIMESTAMP),('post-missing-link','actor',NULL)`,
		`INSERT INTO "PostMention" ("postId","userId") VALUES ('post-mention','mention-user'),('post-mention','actor')`,
		`INSERT INTO "Comment" ("id","postId","content") VALUES ('comment-1','post-comment','Nice work')`,
		`INSERT INTO "Follow" ("id","followerId","followingId") VALUES ('follow-1','actor','follower-owner')`,
		`INSERT INTO "Event" ("id","status") VALUES ('event-1','CANCELLED')`,
		`INSERT INTO "Ticket" ("id","eventId","userId","status") VALUES ('ticket-1','event-1','ticket-holder','ACTIVE')`,
	} {
		if _, err := db.Pool.Exec(context.Background(), seed); err != nil {
			t.Fatal(err)
		}
	}
	actorID := "actor"
	events := []struct{ kind, payload string }{
		{"post.liked", `{"postId":"post-like","likeId":"like-1"}`},
		{"post.commented", `{"postId":"post-comment","commentId":"comment-1"}`},
		{"user.followed", `{"followerId":"actor","followingId":"follower-owner","followId":"follow-1"}`},
		{"event.cancelled", `{"eventId":"event-1","title":"Study Night"}`},
		{"user.mentioned", `{"postId":"post-mention","userId":"mention-user"}`},
		{"post.created", `{"postId":"post-mention"}`},
	}
	for i, event := range events {
		insertDomainEvent(t, db, fmt.Sprintf("source-%d", i), event.kind, &actorID, event.payload, now)
	}
	realtime := &recordingEmitter{failedOnce: true}
	pusher := &recordingPusher{failNext: true}
	p := NewProcessor(db, realtime, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 6); err != nil || n != 6 {
		t.Fatalf("source events ProcessBatch = %d, %v; want 6, nil", n, err)
	}
	var notificationsCount, deliveryCount int
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "Notification"`).Scan(&notificationsCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" LIKE 'notification.%'`).Scan(&deliveryCount); err != nil {
		t.Fatal(err)
	}
	if notificationsCount != 5 || deliveryCount != 10 {
		t.Fatalf("created notifications=%d delivery events=%d; want 5 and 10", notificationsCount, deliveryCount)
	}

	// Simulate a worker dying after notification commit but before acknowledging
	// the source event. Replaying its handler must not create another intent.
	if err := p.processEvent(context.Background(), DomainEventRow{
		ID: "source-0", Type: "post.liked", ActorID: &actorID,
		Payload: []byte(`{"postId":"post-like","likeId":"like-1"}`),
	}); err != nil {
		t.Fatalf("replay source handler: %v", err)
	}
	if err := p.processEvent(context.Background(), DomainEventRow{ID: "source-4", Type: "user.mentioned", ActorID: &actorID, Payload: []byte(`{"postId":"post-mention","userId":"mention-user"}`)}); err != nil {
		t.Fatalf("replay mention handler: %v", err)
	}
	for _, mention := range []struct{ postID, recipient string }{
		{"post-mention", "actor"}, // self mention
		{"post-deleted", "mention-user"},
		{"post-missing-link", "mention-user"},
	} {
		payload := fmt.Sprintf(`{"postId":%q,"userId":%q}`, mention.postID, mention.recipient)
		if err := p.processEvent(context.Background(), DomainEventRow{Type: "user.mentioned", ActorID: &actorID, Payload: []byte(payload)}); err != nil {
			t.Fatalf("ignored mention (%s,%s): %v", mention.postID, mention.recipient, err)
		}
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "Notification"`).Scan(&notificationsCount); err != nil || notificationsCount != 5 {
		t.Fatalf("notification count after source replay = %d, err %v; want 5", notificationsCount, err)
	}

	// Advance the shared worker/service clock past just-committed delivery rows.
	now = time.Now().UTC().Add(time.Second)
	if n, err := p.ProcessBatch(context.Background(), 10); err != nil || n != 8 {
		t.Fatalf("delivery batch = %d, %v; want 8 successes and two scheduled retries", n, err)
	}
	var retryAt time.Time
	if err := db.Pool.QueryRow(context.Background(), `SELECT MAX("availableAt") FROM "DomainEvent" WHERE "type" LIKE 'notification.%' AND "status"='PENDING'`).Scan(&retryAt); err != nil {
		t.Fatal(err)
	}
	now = retryAt.Add(time.Millisecond)
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 2 {
		t.Fatalf("delivery retries = %d, %v; want 2, nil", n, err)
	}
	var failed, done int
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FILTER (WHERE "status"='FAILED'), COUNT(*) FILTER (WHERE "status"='DONE') FROM "DomainEvent" WHERE "type" LIKE 'notification.%'`).Scan(&failed, &done); err != nil {
		t.Fatal(err)
	}
	if failed != 0 || done != 10 {
		t.Fatalf("delivery terminal states: FAILED=%d DONE=%d; want 0 and 10", failed, done)
	}
	if realtime.calls != 6 || len(realtime.userIDs) != 5 || len(pusher.calls) != 6 {
		t.Fatalf("realtime attempts=%d successes=%d push attempts=%d; want 6, 5, and 6", realtime.calls, len(realtime.userIDs), len(pusher.calls))
	}
}

func TestNotificationAndDeliveryIntentsRollbackTogether(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, row := range []struct{ id, name string }{{"actor", "Amina"}, {"post-owner", "Tunde"}} {
		if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","displayName","email") VALUES ($1,$2,$3)`, row.id, row.name, row.id+"@example.test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "Post" ("id","authorId") VALUES ('post-atomic','post-owner')`); err != nil {
		t.Fatal(err)
	}
	actorID := "actor"
	insertDomainEvent(t, db, "source-atomic", "post.liked", &actorID, `{"postId":"post-atomic","likeId":"like-atomic"}`, now)
	if _, err := db.Pool.Exec(context.Background(), `ALTER TABLE "DomainEvent" ADD CONSTRAINT reject_push_delivery CHECK ("type" <> 'notification.push')`); err != nil {
		t.Fatal(err)
	}
	p := NewProcessor(db, &recordingEmitter{}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), &recordingPusher{})
	p.SetClock(func() time.Time { return now })
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 0 {
		t.Fatalf("faulted source ProcessBatch = %d, %v; want 0, nil", n, err)
	}
	var count int
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "Notification"`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("notifications after rolled-back transaction = %d, err %v; want 0", count, err)
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" LIKE 'notification.%'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("delivery intents after rolled-back transaction = %d, err %v; want 0", count, err)
	}
	if _, err := db.Pool.Exec(context.Background(), `ALTER TABLE "DomainEvent" DROP CONSTRAINT reject_push_delivery`); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT "availableAt" FROM "DomainEvent" WHERE "id"='source-atomic'`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Millisecond)
	if n, err := p.ProcessBatch(context.Background(), 1); err != nil || n != 1 {
		t.Fatalf("recovered source ProcessBatch = %d, %v; want 1, nil", n, err)
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "Notification"`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("notifications after successful retry = %d, err %v; want 1", count, err)
	}
	if err := db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" LIKE 'notification.%'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("delivery intents after successful retry = %d, err %v; want 2", count, err)
	}
}

func TestEventCancellationWritesRequiredOutboxUpdatedAt(t *testing.T) {
	db := openOutboxTestDB(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "User" ("id","displayName","email") VALUES ('organizer','Organizer','organizer@example.test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "Event" ("id","organizerId","universityId","title","type","status") VALUES ('cancel-me','organizer','university','Campus Meetup','SOCIAL','PUBLISHED')`); err != nil {
		t.Fatal(err)
	}
	if _, err := eventsvc.NewService(db).Cancel(ctx, "organizer", "cancel-me"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	var status string
	var updatedAt time.Time
	if err := db.Pool.QueryRow(ctx, `SELECT "status","updatedAt" FROM "DomainEvent" WHERE "type"='event.cancelled'`).Scan(&status, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if status != "PENDING" || updatedAt.IsZero() {
		t.Fatalf("cancellation outbox status=%s updatedAt=%s", status, updatedAt)
	}
}
