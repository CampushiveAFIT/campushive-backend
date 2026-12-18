package messaging

import (
	"context"
	"os"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Messaging privacy tests use a dedicated disposable database and isolated
// schema; they never fall back to TEST_DATABASE_URL.
func openMessagingTestDB(t *testing.T) *database.DB {
	t.Helper()
	url := os.Getenv("MESSAGING_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MESSAGING_TEST_DATABASE_URL to a dedicated disposable PostgreSQL database")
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
	schema := "messaging_test_" + uuid.NewString()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+pgxTestIdentifier(schema)); err != nil {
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
	statements := []string{
		`CREATE TYPE "MessagingPrivacy" AS ENUM ('ANYONE','FOLLOWERS','UNIVERSITY')`,
		`CREATE TYPE "ConversationType" AS ENUM ('DIRECT')`,
		`CREATE TYPE "DomainEventStatus" AS ENUM ('PENDING','PROCESSING','DONE','FAILED')`,
		`CREATE TABLE "User" ("id" TEXT PRIMARY KEY,"displayName" TEXT,"avatarUrl" TEXT,"isActive" BOOLEAN NOT NULL DEFAULT true,"messagingPrivacy" "MessagingPrivacy" NOT NULL DEFAULT 'ANYONE')`,
		`CREATE TABLE "Follow" ("id" TEXT PRIMARY KEY,"followerId" TEXT NOT NULL,"followingId" TEXT NOT NULL)`,
		`CREATE TABLE "Block" ("id" TEXT PRIMARY KEY,"blockerId" TEXT NOT NULL,"blockedId" TEXT NOT NULL)`,
		`CREATE TABLE "UniversityMembership" ("id" TEXT PRIMARY KEY,"userId" TEXT NOT NULL,"universityId" TEXT NOT NULL,"status" TEXT NOT NULL)`,
		`CREATE TABLE "Conversation" ("id" TEXT PRIMARY KEY,"type" "ConversationType" NOT NULL,"directKey" TEXT UNIQUE NOT NULL,"lastMessageAt" TIMESTAMP(3),"lastMessageId" TEXT,"createdAt" TIMESTAMP(3) NOT NULL,"updatedAt" TIMESTAMP(3) NOT NULL)`,
		`CREATE TABLE "ConversationMember" ("id" TEXT PRIMARY KEY,"conversationId" TEXT NOT NULL,"userId" TEXT NOT NULL,"joinedAt" TIMESTAMP(3) NOT NULL,"lastReadAt" TIMESTAMP(3),"unreadCount" INTEGER NOT NULL DEFAULT 0,UNIQUE("conversationId","userId"))`,
		`CREATE TABLE "Message" ("id" TEXT PRIMARY KEY,"conversationId" TEXT NOT NULL,"senderId" TEXT NOT NULL,"clientMessageId" TEXT NOT NULL,"body" TEXT NOT NULL,"deletedAt" TIMESTAMP(3),"createdAt" TIMESTAMP(3) NOT NULL,"updatedAt" TIMESTAMP(3) NOT NULL,UNIQUE("senderId","clientMessageId"))`,
		`CREATE TABLE "DomainEvent" ("id" TEXT PRIMARY KEY,"type" TEXT NOT NULL,"aggregateType" TEXT NOT NULL,"aggregateId" TEXT NOT NULL,"actorId" TEXT,"payload" JSONB NOT NULL,"status" "DomainEventStatus" NOT NULL,"attempts" INTEGER NOT NULL,"availableAt" TIMESTAMP(3) NOT NULL,"lastError" TEXT,"createdAt" TIMESTAMP(3) NOT NULL,"updatedAt" TIMESTAMP(3) NOT NULL,"processedAt" TIMESTAMP(3))`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			pool.Close()
			_, _ = admin.Exec(ctx, `DROP SCHEMA `+pgxTestIdentifier(schema)+` CASCADE`)
			admin.Close()
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = admin.Exec(cleanupCtx, `DROP SCHEMA `+pgxTestIdentifier(schema)+` CASCADE`)
		admin.Close()
	})
	return &database.DB{Pool: pool}
}

func pgxTestIdentifier(value string) string { return `"` + value + `"` }

func insertMessagingUser(t *testing.T, db *database.DB, id, privacy string) {
	t.Helper()
	if privacy == "" {
		_, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id") VALUES ($1)`, id)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","messagingPrivacy") VALUES ($1,$2)`, id, privacy); err != nil {
		t.Fatal(err)
	}
}

func TestMessagingPrivacyDefaultsToAnyoneAndUsesRecipientPreference(t *testing.T) {
	db := openMessagingTestDB(t)
	ctx := context.Background()
	insertMessagingUser(t, db, "default-user", "")
	var defaultPrivacy string
	if err := db.Pool.QueryRow(ctx, `SELECT "messagingPrivacy"::text FROM "User" WHERE "id"='default-user'`).Scan(&defaultPrivacy); err != nil {
		t.Fatal(err)
	}
	if defaultPrivacy != "ANYONE" {
		t.Fatalf("database default=%q; want ANYONE", defaultPrivacy)
	}

	insertMessagingUser(t, db, "sender", "ANYONE")
	insertMessagingUser(t, db, "recipient", "FOLLOWERS")
	svc := NewService(db)
	if _, created, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err == nil || created {
		t.Fatal("recipient FOLLOWERS policy should reject sender without follow")
	}
	// The direction is recipient follows sender. Reverse follow does not grant access.
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "Follow" ("id","followerId","followingId") VALUES ('reverse','sender','recipient')`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err == nil || created {
		t.Fatal("sender following recipient must not satisfy FOLLOWERS policy")
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "Follow" ("id","followerId","followingId") VALUES ('target-follows','recipient','sender')`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err != nil || !created {
		t.Fatalf("recipient follows sender: created=%v err=%v", created, err)
	}

	// A sender's own stricter preference must not override an ANYONE recipient.
	insertMessagingUser(t, db, "strict-sender", "FOLLOWERS")
	insertMessagingUser(t, db, "open-recipient", "ANYONE")
	if _, created, err := svc.GetOrCreateDirect(ctx, "strict-sender", "open-recipient"); err != nil || !created {
		t.Fatalf("ANYONE recipient: created=%v err=%v", created, err)
	}
}

func TestUniversityMessagingPrivacyRequiresSharedActiveMembership(t *testing.T) {
	db := openMessagingTestDB(t)
	ctx := context.Background()
	insertMessagingUser(t, db, "sender", "ANYONE")
	insertMessagingUser(t, db, "recipient", "UNIVERSITY")
	svc := NewService(db)
	if _, _, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err == nil {
		t.Fatal("UNIVERSITY policy should reject users without shared active membership")
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "UniversityMembership" ("id","userId","universityId","status") VALUES ('s1','sender','u1','ACTIVE'),('r1','recipient','u1','PENDING')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err == nil {
		t.Fatal("pending recipient membership must not satisfy UNIVERSITY policy")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE "UniversityMembership" SET "status"='ACTIVE' WHERE "id"='r1'`); err != nil {
		t.Fatal(err)
	}
	if _, created, err := svc.GetOrCreateDirect(ctx, "sender", "recipient"); err != nil || !created {
		t.Fatalf("shared active university: created=%v err=%v", created, err)
	}
}

func TestExistingConversationRemainsReplyableAfterPrivacyChange(t *testing.T) {
	db := openMessagingTestDB(t)
	ctx := context.Background()
	insertMessagingUser(t, db, "sender", "ANYONE")
	insertMessagingUser(t, db, "recipient", "ANYONE")
	svc := NewService(db)
	conversation, created, err := svc.GetOrCreateDirect(ctx, "sender", "recipient")
	if err != nil || !created {
		t.Fatalf("create initial conversation: created=%v err=%v", created, err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE "User" SET "messagingPrivacy"='FOLLOWERS' WHERE "id"='recipient'`); err != nil {
		t.Fatal(err)
	}
	conversation, created, err = svc.GetOrCreateDirect(ctx, "sender", "recipient")
	if err != nil || created {
		t.Fatalf("retrieve existing conversation after privacy change: created=%v err=%v", created, err)
	}
	if conversation.ID == "" {
		t.Fatal("existing conversation ID is empty")
	}
	message, sent, err := svc.SendMessage(ctx, "sender", conversation.ID, uuid.NewString(), "Reply after privacy change")
	if err != nil || !sent {
		t.Fatalf("reply: sent=%v err=%v", sent, err)
	}
	var outboxCount int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='message.created' AND "aggregateId"=$1`, message.ID).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 1 {
		t.Fatalf("message outbox rows=%d; want 1", outboxCount)
	}
}
