//go:build integration

package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/posts"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

// This integration test needs OpenCode's post/tag migrations and event
// producers together with Codex's consumer. It creates a post through the real
// posts.Service, then drains the resulting DomainEvent rows through Processor.
func TestPostCreateMentionEventFlowsThroughOutboxToNotification(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	ctx := context.Background()
	universityID := uuid.NewString()
	authorID := uuid.NewString()
	mentionedID := uuid.NewString()
	seedSocialUser(t, db, authorID, "author@example.test", "Amina", universityID)
	seedSocialUser(t, db, mentionedID, "mention@example.test", "Nneka", universityID)

	service := posts.NewService(db)
	validPost, err := service.Create(ctx, authorID, posts.CreatePostRequest{Content: "Welcome @Nneka and @Amina; again @Nneka", Visibility: "UNIVERSITY"})
	if err != nil {
		t.Fatalf("create valid post: %v", err)
	}
	removedPost, err := service.Create(ctx, authorID, posts.CreatePostRequest{Content: "You were @Nneka", Visibility: "UNIVERSITY"})
	if err != nil {
		t.Fatalf("create post to edit: %v", err)
	}
	newContent := "mention removed before delivery"
	if _, err := service.Update(ctx, authorID, removedPost.ID, posts.UpdatePostRequest{Content: &newContent}); err != nil {
		t.Fatalf("remove mention before delivery: %v", err)
	}
	deletedPost, err := service.Create(ctx, authorID, posts.CreatePostRequest{Content: "You were @Nneka", Visibility: "UNIVERSITY"})
	if err != nil {
		t.Fatalf("create post to delete: %v", err)
	}
	if _, err := service.Remove(ctx, authorID, deletedPost.ID); err != nil {
		t.Fatalf("soft-delete post before delivery: %v", err)
	}
	missingLinkPost, err := service.Create(ctx, authorID, posts.CreatePostRequest{Content: "You were @Nneka", Visibility: "UNIVERSITY"})
	if err != nil {
		t.Fatalf("create post for missing mention link: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `DELETE FROM "PostMention" WHERE "postId"=$1 AND "userId"=$2`, missingLinkPost.ID, mentionedID); err != nil {
		t.Fatalf("remove mention link: %v", err)
	}

	var sourceEventID, payload string
	var actorIDFromEvent string
	if err := db.Pool.QueryRow(ctx, `SELECT "id","payload"::text,"actorId" FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1 AND "payload"->>'userId'=$2`, validPost.ID, mentionedID).Scan(&sourceEventID, &payload, &actorIDFromEvent); err != nil {
		t.Fatalf("load producer mention event: %v", err)
	}
	var eventPayload map[string]string
	if err := json.Unmarshal([]byte(payload), &eventPayload); err != nil {
		t.Fatalf("decode producer payload: %v", err)
	}
	duplicatePayload, _ := json.Marshal(eventPayload)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","actorId","payload","status","attempts","availableAt","createdAt","updatedAt") VALUES ($1,'user.mentioned','Post',$2,$3,$4::jsonb,'PENDING',0,now(),now(),now())`, uuid.NewString(), validPost.ID, actorIDFromEvent, duplicatePayload); err != nil {
		t.Fatalf("insert duplicate delivery event: %v", err)
	}

	now := time.Now().UTC().Add(time.Hour)
	var pendingSources int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" IN ('post.created','user.mentioned') AND "status"='PENDING'`).Scan(&pendingSources); err != nil {
		t.Fatal(err)
	}
	if pendingSources < 5 {
		t.Fatalf("post service produced %d source events; want at least 5", pendingSources)
	}
	realtimeEmitter := &recordingEmitter{}
	pusher := &recordingPusher{}
	processor := NewProcessor(db, realtimeEmitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	processor.SetClock(func() time.Time { return now })
	if n, err := processor.ProcessBatch(ctx, 100); err != nil || n == 0 {
		t.Fatalf("process producer events: processed=%d err=%v", n, err)
	}
	var notificationsCount, intentCount int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "recipientId"=$1 AND "type"='MENTION'`, mentionedID).Scan(&notificationsCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" IN ('notification.realtime','notification.push') AND "payload"->>'recipientId'=$1`, mentionedID).Scan(&intentCount); err != nil {
		t.Fatal(err)
	}
	if notificationsCount != 1 || intentCount != 2 {
		t.Fatalf("mention notifications=%d delivery intents=%d; want 1 and 2", notificationsCount, intentCount)
	}
	var mentionDedupeKey string
	if err := db.Pool.QueryRow(ctx, `SELECT "dedupeKey" FROM "Notification" WHERE "recipientId"=$1 AND "type"='MENTION'`, mentionedID).Scan(&mentionDedupeKey); err != nil {
		t.Fatal(err)
	}
	if want := "mention:" + validPost.ID + ":" + mentionedID; mentionDedupeKey != want {
		t.Fatalf("dedupe key=%q; want %q", mentionDedupeKey, want)
	}
	var invalidEventNotifications int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "data"->>'postId' IN ($1,$2,$3)`, removedPost.ID, deletedPost.ID, missingLinkPost.ID).Scan(&invalidEventNotifications); err != nil {
		t.Fatal(err)
	}
	if invalidEventNotifications != 0 {
		t.Fatalf("invalidated mentions created %d notifications", invalidEventNotifications)
	}
	var selfMentionNotifications int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "recipientId"=$1 AND "data"->>'postId'=$2`, authorID, validPost.ID).Scan(&selfMentionNotifications); err != nil {
		t.Fatal(err)
	}
	if selfMentionNotifications != 0 {
		t.Fatalf("self mention notifications=%d; want zero", selfMentionNotifications)
	}

	// Advance past timestamp precision and drain durable delivery intents. The
	// processor may also claim unrelated source no-op events in the same batch,
	// so assert the intent rows and adapter calls rather than a batch-wide count.
	now = now.Add(time.Second)
	for attempt := 0; attempt < 5; attempt++ {
		var pendingIntents int
		if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" IN ('notification.realtime','notification.push') AND "payload"->>'recipientId'=$1 AND "status" <> 'DONE'`, mentionedID).Scan(&pendingIntents); err != nil {
			t.Fatal(err)
		}
		if pendingIntents == 0 {
			break
		}
		if processed, err := processor.ProcessBatch(ctx, 10); err != nil || processed == 0 {
			t.Fatalf("process notification intents: processed=%d err=%v", processed, err)
		}
		now = now.Add(time.Second)
	}
	var unfinishedIntents int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" IN ('notification.realtime','notification.push') AND "payload"->>'recipientId'=$1 AND "status" <> 'DONE'`, mentionedID).Scan(&unfinishedIntents); err != nil {
		t.Fatal(err)
	}
	if unfinishedIntents != 0 {
		t.Fatalf("unfinished notification intents=%d; want zero", unfinishedIntents)
	}
	if realtimeEmitter.calls != 1 || len(pusher.tags) != 1 {
		t.Fatalf("delivery calls: realtime=%d push=%d; want one each", realtimeEmitter.calls, len(pusher.tags))
	}
	if len(realtimeEmitter.payloadIDs) != 1 || pusher.tags[0] != realtimeEmitter.payloadIDs[0] {
		t.Fatalf("delivery IDs differ: realtime=%v push=%v", realtimeEmitter.payloadIDs, pusher.tags)
	}
	var doneDuplicateCount int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1 AND "status"='DONE'`, validPost.ID).Scan(&doneDuplicateCount); err != nil {
		t.Fatal(err)
	}
	if doneDuplicateCount < 2 {
		t.Fatalf("original and duplicate mention events completed=%d", doneDuplicateCount)
	}
}

func TestUsernameMentionEventFlowsThroughOutboxToUsernameOwner(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	ctx := context.Background()
	// Mirror Kilo's Identity schema contract in this disposable test database:
	// nullable username plus a case-insensitive unique index.
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE "User" ADD COLUMN IF NOT EXISTS "username" TEXT`); err != nil {
		t.Fatalf("add User.username: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS "User_username_key" ON "User" (lower("username")) WHERE "username" IS NOT NULL`); err != nil {
		t.Fatalf("create username uniqueness index: %v", err)
	}

	universityID := uuid.NewString()
	authorID := uuid.NewString()
	usernameOwnerID := uuid.NewString()
	displayNameCollisionID := uuid.NewString()
	seedSocialUser(t, db, authorID, uuid.NewString()+"@example.test", "Amina", universityID)
	seedSocialUser(t, db, usernameOwnerID, uuid.NewString()+"@example.test", "Ada Lovelace Owner", universityID)
	seedSocialUser(t, db, displayNameCollisionID, uuid.NewString()+"@example.test", "Ada-Lovelace", universityID)
	if _, err := db.Pool.Exec(ctx, `UPDATE "User" SET "username"='ada-lovelace' WHERE "id"=$1`, usernameOwnerID); err != nil {
		t.Fatalf("set username owner handle: %v", err)
	}

	post, err := posts.NewService(db).Create(ctx, authorID, posts.CreatePostRequest{
		Content:    "hi @ADA-Lovelace",
		Visibility: "UNIVERSITY",
	})
	if err != nil {
		t.Fatalf("create username mention post: %v", err)
	}

	var eventID, payload, actorID string
	if err := db.Pool.QueryRow(ctx, `
		SELECT "id", "payload"::text, "actorId"
		FROM "DomainEvent"
		WHERE "type"='user.mentioned' AND "aggregateId"=$1`, post.ID,
	).Scan(&eventID, &payload, &actorID); err != nil {
		t.Fatalf("load producer user.mentioned event: %v", err)
	}
	var mention struct {
		PostID string `json:"postId"`
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(payload), &mention); err != nil {
		t.Fatalf("decode mention payload: %v", err)
	}
	if mention.PostID != post.ID || mention.UserID != usernameOwnerID || actorID != authorID {
		t.Fatalf("producer event = post %q user %q actor %q; want %q %q %q", mention.PostID, mention.UserID, actorID, post.ID, usernameOwnerID, authorID)
	}

	emitter := &recordingEmitter{}
	pusher := &recordingPusher{}
	processor := NewProcessor(db, emitter, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	now := time.Now().UTC().Add(time.Hour)
	processor.SetClock(func() time.Time { return now })
	if processed, err := processor.ProcessBatch(ctx, 10); err != nil || processed == 0 {
		t.Fatalf("process producer event %s: processed=%d err=%v", eventID, processed, err)
	}

	var ownerCount, collisionCount, allMentionCount int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "type"='MENTION' AND "recipientId"=$1`, usernameOwnerID).Scan(&ownerCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "type"='MENTION' AND "recipientId"=$1`, displayNameCollisionID).Scan(&collisionCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Notification" WHERE "type"='MENTION' AND "data"->>'postId'=$1`, post.ID).Scan(&allMentionCount); err != nil {
		t.Fatal(err)
	}
	if ownerCount != 1 || collisionCount != 0 || allMentionCount != 1 {
		t.Fatalf("mention notifications: owner=%d display-name collision=%d total=%d; want 1,0,1", ownerCount, collisionCount, allMentionCount)
	}
	var intentCount int
	if err := db.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM "DomainEvent" WHERE "type" IN ('notification.realtime','notification.push') AND "payload"->>'recipientId'=$1`, usernameOwnerID).Scan(&intentCount); err != nil {
		t.Fatal(err)
	}
	if intentCount != 2 {
		t.Fatalf("delivery intents=%d; want realtime and push intents", intentCount)
	}

	// Drain both durable intents through the real processor. The final adapters
	// only record delivery; producer resolution, event handling, and persistence
	// above all use their production implementations.
	now = now.Add(time.Second)
	if processed, err := processor.ProcessBatch(ctx, 10); err != nil || processed != 2 {
		t.Fatalf("process delivery intents: processed=%d err=%v; want 2,nil", processed, err)
	}
	if emitter.calls != 1 || len(pusher.calls) != 1 || emitter.userIDs[0] != usernameOwnerID || pusher.calls[0] != usernameOwnerID {
		t.Fatalf("delivery recipients: realtime=%v push=%v; want only username owner %s", emitter.userIDs, pusher.calls, usernameOwnerID)
	}
}

func seedSocialUser(t *testing.T, db *database.DB, userID, email, name, universityID string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "User" ("id","email","passwordHash","displayName","role","verificationStatus","createdAt","updatedAt") VALUES ($1,$2,'hash',$3,'STUDENT','UNVERIFIED',now(),now())`, userID, email, name); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "University" ("id","name","slug","createdAt","updatedAt") VALUES ($1,'Test University',$2,now(),now()) ON CONFLICT ("id") DO NOTHING`, universityID, fmt.Sprintf("test-%s", universityID)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO "UniversityMembership" ("id","userId","universityId","status","role","verificationStatus","createdAt","updatedAt") VALUES ($1,$2,$3,'ACTIVE','STUDENT','VERIFIED',now(),now())`, uuid.NewString(), userID, universityID); err != nil {
		t.Fatal(err)
	}
}
