package realtime

const (
	// NotificationCreatedEvent is the event name emitted when a notification is created.
	NotificationCreatedEvent = "notification.created"

	// DefaultNamespace is the Socket.IO default namespace.
	DefaultNamespace = "/"
)

// UserRoom returns the room name for a given user ID.
func UserRoom(userID string) string {
	return "user:" + userID
}