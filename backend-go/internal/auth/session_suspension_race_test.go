package auth_test

import (
	"context"
	"testing"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/email"
	"campus-hive/backend-go/internal/logging"
	"campus-hive/backend-go/internal/moderation"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

type suspensionRaceFixture struct {
	db          *database.DB
	service     *auth.Service
	userID      string
	moderatorID string
	email       string
}

func newSuspensionRaceFixture(t *testing.T) suspensionRaceFixture {
	t.Helper()
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	cfg := testutil.TestConfig(t)
	logger := logging.New("error")
	service := auth.NewService(
		db,
		auth.NewTokenService(cfg.JWT),
		email.NewLoggerSender(cfg.Email, logger),
		cfg,
		logger,
	)
	passwordHash, err := auth.NewHasher().Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	userID := uuid.NewString()
	moderatorID := uuid.NewString()
	emailAddress := "suspension-race-" + uuid.NewString() + "@example.com"
	for _, user := range []struct {
		id    string
		email string
		role  string
	}{
		{userID, emailAddress, "STUDENT"},
		{moderatorID, "moderator-" + uuid.NewString() + "@example.com", "MODERATOR"},
	} {
		if _, err := db.Pool.Exec(context.Background(), `
			INSERT INTO "User" ("id","email","passwordHash","role","verificationStatus","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,'UNVERIFIED',$5,$5)`,
			user.id, user.email, passwordHash, user.role, now); err != nil {
			t.Fatalf("seed %s: %v", user.role, err)
		}
	}
	return suspensionRaceFixture{
		db:          db,
		service:     service,
		userID:      userID,
		moderatorID: moderatorID,
		email:       emailAddress,
	}
}

func TestLoginSerializesWithSuspension(t *testing.T) {
	fixture := newSuspensionRaceFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	lockTx, err := fixture.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lockTx.Rollback(context.Background()) }()
	var lockedID string
	if err := lockTx.QueryRow(ctx, `SELECT "id" FROM "User" WHERE "id"=$1 FOR UPDATE`, fixture.userID).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	suspendDone := make(chan error, 1)
	go func() {
		suspendDone <- moderation.NewService(fixture.db).SuspendUser(ctx, fixture.moderatorID, fixture.userID, "race test")
	}()
	waitForPostgresLockWait(t, fixture.db, `%SELECT "isActive" FROM "User" WHERE "id" = $1 FOR UPDATE%`)

	loginDone := make(chan error, 1)
	go func() {
		_, err := fixture.service.Login(ctx, fixture.email, testPassword)
		loginDone <- err
	}()
	waitForLockWaitOrCompletion(t, fixture.db, loginDone,
		`%FROM "User" WHERE "id" = $1 FOR SHARE%`,
		`%INSERT INTO "RefreshToken"%`)

	if err := lockTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-suspendDone; err != nil {
		t.Fatalf("suspension failed: %v", err)
	}
	if err := <-loginDone; err == nil {
		t.Fatal("login issued a session after suspension acquired the account lock")
	}
	assertNoActiveRefreshTokens(t, fixture.db, fixture.userID)
}

func TestRefreshSerializesWithSuspension(t *testing.T) {
	fixture := newSuspensionRaceFixture(t)
	initial, err := fixture.service.Login(context.Background(), fixture.email, testPassword)
	if err != nil {
		t.Fatalf("initial login: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lockTx, err := fixture.db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lockTx.Rollback(context.Background()) }()
	var lockedID string
	if err := lockTx.QueryRow(ctx, `SELECT "id" FROM "User" WHERE "id"=$1 FOR UPDATE`, fixture.userID).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	suspendDone := make(chan error, 1)
	go func() {
		suspendDone <- moderation.NewService(fixture.db).SuspendUser(ctx, fixture.moderatorID, fixture.userID, "race test")
	}()
	waitForPostgresLockWait(t, fixture.db, `%SELECT "isActive" FROM "User" WHERE "id" = $1 FOR UPDATE%`)

	refreshDone := make(chan error, 1)
	go func() {
		_, err := fixture.service.Refresh(ctx, initial.RefreshToken)
		refreshDone <- err
	}()
	waitForLockWaitOrCompletion(t, fixture.db, refreshDone,
		`%FROM "User" WHERE "id" = $1 FOR SHARE%`,
		`%UPDATE "RefreshToken" SET "revokedAt"%`,
		`%INSERT INTO "RefreshToken"%`)

	if err := lockTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-suspendDone; err != nil {
		t.Fatalf("suspension failed: %v", err)
	}
	if err := <-refreshDone; err == nil {
		t.Fatal("refresh issued a session after suspension acquired the account lock")
	}
	assertNoActiveRefreshTokens(t, fixture.db, fixture.userID)
}

func waitForPostgresLockWait(t *testing.T, db *database.DB, pattern string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting bool
		if err := db.Pool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database()
				  AND pid <> pg_backend_pid()
				  AND wait_event_type = 'Lock'
				  AND query LIKE $1
			)`, pattern).Scan(&waiting); err != nil {
			t.Fatalf("inspect PostgreSQL lock wait: %v", err)
		}
		if waiting {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no PostgreSQL lock wait matched %q", pattern)
}

func waitForLockWaitOrCompletion(t *testing.T, db *database.DB, completed chan error, patterns ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case result := <-completed:
			completed <- result
			return
		default:
		}
		for _, pattern := range patterns {
			var waiting bool
			if err := db.Pool.QueryRow(context.Background(), `
				SELECT EXISTS (
					SELECT 1 FROM pg_stat_activity
					WHERE datname = current_database()
					  AND pid <> pg_backend_pid()
					  AND wait_event_type = 'Lock'
					  AND query LIKE $1
				)`, pattern).Scan(&waiting); err != nil {
				t.Fatalf("inspect PostgreSQL lock wait: %v", err)
			}
			if waiting {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session operation neither completed nor entered a PostgreSQL lock wait")
}

func assertNoActiveRefreshTokens(t *testing.T, db *database.DB, userID string) {
	t.Helper()
	var count int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "RefreshToken" WHERE "userId"=$1 AND "revokedAt" IS NULL`,
		userID).Scan(&count); err != nil {
		t.Fatalf("count active refresh tokens: %v", err)
	}
	if count != 0 {
		t.Fatalf("active refresh token count = %d, want 0", count)
	}
}
