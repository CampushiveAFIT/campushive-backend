package realtime

// Emitter is the interface for emitting realtime events.
// This allows the notifications package to depend on an interface rather than the concrete Server.
type Emitter interface {
	EmitToUser(userID string, payload any)
}