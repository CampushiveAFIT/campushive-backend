package realtime

import (
	"context"
	"errors"
)

var ErrNotificationRecipientInactive = errors.New("notification recipient is inactive")

// Emitter is the interface for emitting realtime events.
// This allows the notifications package to depend on an interface rather than the concrete Server.
type Emitter interface {
	EmitToUser(userID string, payload any)
	EmitMessageCreated(userIDs []string, payload any)
	EmitMessageUpdated(userIDs []string, payload any)
	EmitMessageDeleted(userIDs []string, payload any)
}

// CheckedNotificationEmitter is an optional notification-only capability.
// It reports account-gate and observable emission failures to the outbox.
// Transport errors are retryable only when the underlying emitter surfaces them.
type CheckedNotificationEmitter interface {
	EmitNotificationToUser(ctx context.Context, userID string, payload any) error
}
