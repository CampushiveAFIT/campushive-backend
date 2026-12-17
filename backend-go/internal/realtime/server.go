package realtime

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"

	sio "github.com/shishir1290/gsocketio"
)

// Server wraps the gsocketio server with notification-specific functionality.
type Server struct {
	sio         *sio.Server
	auth        *AuthHandler
	logger      *slog.Logger
	emitFunc    func(userID string, payload any)
	corsOrigins []string
}

// NewServer creates a new realtime server.
func NewServer(cfg config.Config, tokenService *auth.TokenService, logger *slog.Logger) *Server {
	authHandler := NewAuthHandler(tokenService, cfg, logger)

	srv := &Server{
		sio:         sio.New(nil),
		auth:        authHandler,
		logger:      logger,
		corsOrigins: normalizeOrigins(cfg.CORSOrigins),
	}

	// Setup default namespace handlers
	srv.setupHandlers()

	return srv
}

// normalizeOrigins converts origins to lowercase for case-insensitive comparison.
func normalizeOrigins(origins []string) []string {
	out := make([]string, 0, len(origins))
	for _, o := range origins {
		out = append(out, strings.ToLower(o))
	}
	return out
}

// setupHandlers configures the Socket.IO event handlers.
func (s *Server) setupHandlers() {
	// OnConnect: authenticate and join user room
	s.sio.OnConnect(DefaultNamespace, func(c sio.Conn) error {
		userID, err := s.auth.VerifyConnection(c, nil)
		if err != nil {
			return err // Returning error rejects the connection
		}

		// Store userID in connection context for later use
		c.SetContext(ContextWithUserID(userID))

		// Join user's room
		room := UserRoom(userID)
		c.Join(room)

		s.logger.Debug("socket connected", "userId", userID, "socketId", c.ID(), "room", room)
		return nil
	})

	// OnDisconnect: log disconnect
	s.sio.OnDisconnect(DefaultNamespace, func(c sio.Conn, reason string) {
		if userID, ok := UserIDFromContext(c.Context()); ok {
			s.logger.Debug("socket disconnected", "userId", userID, "socketId", c.ID(), "reason", reason)
		} else {
			s.logger.Debug("socket disconnected (unauthenticated)", "socketId", c.ID(), "reason", reason)
		}
	})

	// OnError: log protocol errors
	s.sio.OnError(DefaultNamespace, func(c sio.Conn, err error) {
		if userID, ok := UserIDFromContext(c.Context()); ok {
			s.logger.Warn("socket error", "userId", userID, "socketId", c.ID(), "error", err)
		} else {
			s.logger.Warn("socket error (unauthenticated)", "socketId", c.ID(), "error", err)
		}
	})
}

// ServeHTTP implements http.Handler for mounting on /socket.io/
// It checks origin before delegating to gsocketio.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Origin check (only for WebSocket upgrade requests and polling)
	if len(s.corsOrigins) > 0 {
		origin := r.Header.Get("Origin")
		if origin != "" {
			origin = strings.ToLower(origin)
			allowed := false
			for _, o := range s.corsOrigins {
				if o == origin {
					allowed = true
					break
				}
			}
			if !allowed {
				s.logger.Debug("rejected socket connection: origin not allowed", "origin", origin)
				http.Error(w, "Origin not allowed", http.StatusForbidden)
				return
			}
		}
	}

	s.sio.ServeHTTP(w, r)
}

// SetEmitFunc sets the function to call for emitting to users.
// This allows the notifications service to emit without importing the realtime package directly.
func (s *Server) SetEmitFunc(fn func(userID string, payload any)) {
	s.emitFunc = fn
}

// EmitToUser emits a notification to a specific user's room. A panic from the
// underlying Socket.IO transport is returned so the notification outbox retries.
func (s *Server) EmitToUser(userID string, payload any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Warn("realtime emit failed (panic)", "userId", userID, "error", r)
			err = fmt.Errorf("realtime emit failed: %v", r)
		}
	}()
	if s.emitFunc != nil {
		s.emitFunc(userID, payload)
		return nil
	}

	// Default implementation using gsocketio
	room := UserRoom(userID)
	s.sio.ToRoom(DefaultNamespace, room, NotificationCreatedEvent, nil, payload)
	return nil
}

// EmitMessageCreated emits a message.created event to the specified user IDs.
// Best-effort delivery: logs warning on failure, doesn't fail the caller.
func (s *Server) EmitMessageCreated(userIDs []string, payload any) {
	for _, userID := range userIDs {
		s.emitToUserRoom(userID, MessageCreatedEvent, payload)
	}
}

// EmitMessageUpdated emits a message.updated event to the specified user IDs.
// Best-effort delivery: logs warning on failure, doesn't fail the caller.
func (s *Server) EmitMessageUpdated(userIDs []string, payload any) {
	for _, userID := range userIDs {
		s.emitToUserRoom(userID, MessageUpdatedEvent, payload)
	}
}

// EmitMessageDeleted emits a message.deleted event to the specified user IDs.
// Best-effort delivery: logs warning on failure, doesn't fail the caller.
func (s *Server) EmitMessageDeleted(userIDs []string, payload any) {
	for _, userID := range userIDs {
		s.emitToUserRoom(userID, MessageDeletedEvent, payload)
	}
}

func (s *Server) emitToUserRoom(userID, event string, payload any) {
	if s.emitFunc != nil {
		s.emitFunc(userID, payload)
		return
	}

	room := UserRoom(userID)
	defer func() {
		if r := recover(); r != nil {
			s.logger.Warn("realtime emit failed (panic)", "userId", userID, "event", event, "error", r)
		}
	}()

	s.sio.ToRoom(DefaultNamespace, room, event, nil, payload)
}

// Start starts the gsocketio server background goroutine.
func (s *Server) Start(ctx context.Context) {
	go s.sio.Serve()
	<-ctx.Done()
	s.sio.Close()
}

// GetSocketIOServer returns the underlying gsocketio server for advanced usage.
func (s *Server) GetSocketIOServer() *sio.Server {
	return s.sio
}
