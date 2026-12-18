//go:build integration

package outbox

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/notifications"
	"campus-hive/backend-go/internal/push"
	"campus-hive/backend-go/internal/realtime"
)

// This test compiles only when the Copilot checked-server contract is present
// in a combined integration checkout. It drives the actual server instance
// through NewProcessor and NotificationService rather than a checked-emitter
// mock.
func TestProductionCheckedServerWiredThroughOutbox(t *testing.T) {
	db := openOutboxTestDB(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","displayName","isActive") VALUES ('active-recipient','Recipient',true),('inactive-recipient','Inactive',false)`); err != nil {
		t.Fatal(err)
	}
	emitIDs := make([]string, 0, 2)
	server := realtime.NewServerWithDisconnectBus(config.Config{}, auth.NewTokenService(config.JWTCfg{AccessSecret: "test-secret", RefreshSecret: "refresh-secret", AccessTTLSec: 900, RefreshTTLDay: 30}), slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), db, nil)
	server.SetEmitFunc(func(_ string, payload any) {
		if view, ok := payload.(notifications.NotificationView); ok {
			emitIDs = append(emitIDs, view.ID)
		}
	})
	pusher := &recordingPusher{}
	p := NewProcessor(db, server, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), pusher)
	p.SetClock(func() time.Time { return now })
	seedDelivery(t, db, "notification-active-real", "active-recipient", "push-active-real", "notification.push", now)
	seedDelivery(t, db, "notification-active-real", "active-recipient", "rt-active-real", "notification.realtime", now)
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 2 {
		t.Fatalf("active delivery ProcessBatch=%d,%v; want 2,nil", n, err)
	}
	assertDeliveryState(t, db, "push-active-real", "DONE", 0, "")
	assertDeliveryState(t, db, "rt-active-real", "DONE", 0, "")
	if len(emitIDs) != 1 || emitIDs[0] != "notification-active-real" {
		t.Fatalf("realtime IDs=%v", emitIDs)
	}
	if len(pusher.tags) != 1 || pusher.tags[0] != "notification-active-real" {
		t.Fatalf("push tags=%v", pusher.tags)
	}

	seedDelivery(t, db, "notification-inactive-real", "inactive-recipient", "push-inactive-real", "notification.push", now)
	seedDelivery(t, db, "notification-inactive-real", "inactive-recipient", "rt-inactive-real", "notification.realtime", now)
	if n, err := p.ProcessBatch(context.Background(), 2); err != nil || n != 0 {
		t.Fatalf("inactive delivery ProcessBatch=%d,%v; want 0,nil", n, err)
	}
	assertDeliveryState(t, db, "push-inactive-real", "FAILED", 0, "notification recipient is inactive")
	assertDeliveryState(t, db, "rt-inactive-real", "FAILED", 0, "notification recipient is inactive")
	if len(emitIDs) != 1 || len(pusher.tags) != 1 {
		t.Fatalf("inactive recipient dispatch occurred: realtime=%v push=%v", emitIDs, pusher.tags)
	}
}

var _ realtime.CheckedNotificationEmitter = (*realtime.Server)(nil)
var _ realtime.Emitter = (*realtime.Server)(nil)
var _ notifications.Pusher = (*recordingPusher)(nil)
var _ = push.Payload{}
