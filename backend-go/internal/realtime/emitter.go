package realtime

import "context"

// Emitter is the interface for emitting realtime events.
// This allows the notifications package to depend on an interface rather than the concrete Server.
type Emitter interface {
	EmitToUser(userID string, payload any)
	EmitMessageCreated(userIDs []string, payload any)
	EmitMessageUpdated(userIDs []string, payload any)
	EmitMessageDeleted(userIDs []string, payload any)
}

// CheckedNotificationEmitter is implemented by servers that can verify the
// recipient remains eligible for delivery and report transport failures to
// the durable notification outbox.
type CheckedNotificationEmitter interface {
	EmitNotificationToUser(ctx context.Context, userID string, payload any) error
}
