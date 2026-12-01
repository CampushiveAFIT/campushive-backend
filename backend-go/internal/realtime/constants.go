package realtime

const (
	// NotificationCreatedEvent is the event name emitted when a notification is created.
	NotificationCreatedEvent = "notification.created"

	// MessageCreatedEvent is the event name emitted when a message is created.
	MessageCreatedEvent = "message.created"

	// MessageUpdatedEvent is the event name emitted when a message is updated.
	MessageUpdatedEvent = "message.updated"

	// MessageDeletedEvent is the event name emitted when a message is deleted.
	MessageDeletedEvent = "message.deleted"

	// DefaultNamespace is the Socket.IO default namespace.
	DefaultNamespace = "/"
)

// UserRoom returns the room name for a given user ID.
func UserRoom(userID string) string {
	return "user:" + userID
}