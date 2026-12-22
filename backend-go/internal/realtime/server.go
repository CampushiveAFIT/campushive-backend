package realtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"

	"github.com/jackc/pgx/v5"
	sio "github.com/shishir1290/gsocketio"
)

// Server wraps the gsocketio server with notification-specific functionality.
type Server struct {
	sio             *sio.Server
	auth            *AuthHandler
	logger          *slog.Logger
	db              *database.DB
	disconnects     DisconnectBus
	connectionsMu   sync.Mutex
	connections     map[string]map[string]sio.Conn
	reconcileCursor string
	ready           chan struct{}
	readyOnce       sync.Once
	reconcileEvery  time.Duration
	emitFunc        func(userID string, payload any)
	corsOrigins     []string
}

const (
	defaultDisconnectReconcileInterval = 30 * time.Second
	disconnectReconcileBatchSize       = 500
	disconnectReconcileTimeout         = 5 * time.Second
)

// NewServer creates a new realtime server.
func NewServer(cfg config.Config, tokenService *auth.TokenService, logger *slog.Logger, databases ...*database.DB) *Server {
	var db *database.DB
	if len(databases) > 0 {
		db = databases[0]
	}
	return NewServerWithDisconnectBus(cfg, tokenService, logger, db, nil)
}

func NewServerWithDisconnectBus(cfg config.Config, tokenService *auth.TokenService, logger *slog.Logger, db *database.DB, disconnects DisconnectBus) *Server {
	var authHandler *AuthHandler
	if db != nil {
		authHandler = NewAuthHandler(tokenService, cfg, logger, db)
	} else {
		authHandler = NewAuthHandler(tokenService, cfg, logger)
	}

	srv := &Server{
		sio:            sio.New(nil),
		auth:           authHandler,
		logger:         logger,
		db:             db,
		disconnects:    disconnects,
		connections:    make(map[string]map[string]sio.Conn),
		ready:          make(chan struct{}),
		reconcileEvery: defaultDisconnectReconcileInterval,
		corsOrigins:    normalizeOrigins(cfg.CORSOrigins),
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
		s.registerConnection(userID, c)

		// Join user's room
		room := UserRoom(userID)
		c.Join(room)
		if _, err := s.auth.VerifyConnection(c, nil); err != nil {
			s.removeConnection(c)
			c.Leave(room)
			return err
		}

		s.logger.Debug("socket connected", "userId", userID, "socketId", c.ID(), "room", room)
		return nil
	})

	// OnDisconnect: log disconnect
	s.sio.OnDisconnect(DefaultNamespace, func(c sio.Conn, reason string) {
		s.removeConnection(c)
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

// EmitToUser emits a notification to a specific user's room.
// Best-effort delivery: logs warning on failure, doesn't fail the caller.
func (s *Server) EmitToUser(userID string, payload any) {
	if !s.canDeliverToUser(userID) {
		return
	}
	if err := s.emitNotification(userID, payload); err != nil {
		s.logger.Warn("realtime emit failed", "userId", userID, "error", err)
	}
}

// EmitNotificationToUser is the checked notification delivery path for
// durable outbox callers. It preserves the same suspension gate as EmitToUser
// while returning failures so the caller can retry.
func (s *Server) EmitNotificationToUser(ctx context.Context, userID string, payload any) error {
	if userID == "" {
		return errors.New("user id is required for notification delivery")
	}
	if s.db == nil {
		return errors.New("notification delivery database is unavailable")
	}
	checkedCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.db.InTx(checkedCtx, func(tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(checkedCtx, `SELECT "isActive" FROM "User" WHERE "id" = $1 FOR SHARE`, userID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return ErrNotificationRecipientInactive
		}
		if err != nil {
			return fmt.Errorf("check notification recipient status: %w", err)
		}
		// Keep the account row share-locked through emission so a suspension
		// UPDATE either commits first and suppresses delivery, or waits until
		// this already-authorized emit has finished.
		return s.emitNotification(userID, payload)
	})
}

func (s *Server) emitNotification(userID string, payload any) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("realtime emit panic: %v", recovered)
		}
	}()
	if s.emitFunc != nil {
		s.emitFunc(userID, payload)
		return nil
	}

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
	if !s.canDeliverToUser(userID) {
		return
	}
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
	if s.disconnects != nil {
		go s.listenForUserDisconnects(ctx)
	}
	go s.sio.Serve()
	<-ctx.Done()
	s.sio.Close()
}

func (s *Server) registerConnection(userID string, conn sio.Conn) {
	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()
	if s.connections[userID] == nil {
		s.connections[userID] = make(map[string]sio.Conn)
	}
	s.connections[userID][conn.ID()] = conn
}

func (s *Server) removeConnection(conn sio.Conn) {
	userID, ok := UserIDFromContext(conn.Context())
	if !ok {
		return
	}
	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()
	delete(s.connections[userID], conn.ID())
	if len(s.connections[userID]) == 0 {
		delete(s.connections, userID)
	}
}

func (s *Server) disconnectLocalUser(userID string) {
	s.connectionsMu.Lock()
	connections := s.connections[userID]
	delete(s.connections, userID)
	s.connectionsMu.Unlock()

	for _, conn := range connections {
		if err := conn.Close(); err != nil {
			s.logger.Warn("disconnect user socket failed", "userId", userID, "socketId", conn.ID(), "error", err.Error())
		}
	}
}

func (s *Server) listenForUserDisconnects(ctx context.Context) {
	delay := realtimeRetryDelay
	interval := s.reconcileEvery
	if interval <= 0 {
		interval = defaultDisconnectReconcileInterval
	}
	reconcileTicker := time.NewTicker(interval)
	defer reconcileTicker.Stop()
	for ctx.Err() == nil {
		messages, err := s.disconnects.SubscribeUserDisconnects(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Error("realtime disconnect subscription failed", "error", err.Error())
			if !waitForRetry(ctx, delay) {
				return
			}
			continue
		}
		delay = realtimeRetryDelay
		if err := s.reconcileNextInactiveConnections(ctx); err != nil {
			s.logger.Error("reconcile realtime connections after subscription", "error", err.Error())
		}
		s.readyOnce.Do(func() { close(s.ready) })
		for {
			select {
			case userID, ok := <-messages:
				if !ok {
					goto subscriptionEnded
				}
				s.disconnectLocalUser(userID)
			case <-reconcileTicker.C:
				if err := s.reconcileNextInactiveConnections(ctx); err != nil {
					s.logger.Error("reconcile inactive realtime connections", "error", err.Error())
				}
			case <-ctx.Done():
				return
			}
		}
	subscriptionEnded:
		if ctx.Err() != nil {
			return
		}
		s.logger.Warn("realtime disconnect subscription ended")
		if !waitForRetry(ctx, delay) {
			return
		}
	}
}

func (s *Server) reconcileNextInactiveConnections(ctx context.Context) error {
	if s.db == nil || s.db.Pool == nil {
		return errors.New("realtime reconciliation database is unavailable")
	}
	userIDs := s.connectedUserIDs()
	if len(userIDs) == 0 {
		s.connectionsMu.Lock()
		s.reconcileCursor = ""
		s.connectionsMu.Unlock()
		return nil
	}

	s.connectionsMu.Lock()
	start := sort.SearchStrings(userIDs, s.reconcileCursor)
	if start < len(userIDs) && userIDs[start] <= s.reconcileCursor {
		start++
	}
	if start >= len(userIDs) {
		start = 0
	}
	end := min(start+disconnectReconcileBatchSize, len(userIDs))
	batch := userIDs[start:end]
	s.connectionsMu.Unlock()

	if err := s.reconcileInactiveUsers(ctx, batch); err != nil {
		return err
	}
	s.connectionsMu.Lock()
	if end == len(userIDs) {
		s.reconcileCursor = ""
	} else {
		s.reconcileCursor = batch[len(batch)-1]
	}
	s.connectionsMu.Unlock()
	return nil
}

func (s *Server) connectedUserIDs() []string {
	s.connectionsMu.Lock()
	defer s.connectionsMu.Unlock()
	userIDs := make([]string, 0, len(s.connections))
	for userID := range s.connections {
		userIDs = append(userIDs, userID)
	}
	sort.Strings(userIDs)
	return userIDs
}

func (s *Server) reconcileInactiveUsers(ctx context.Context, userIDs []string) error {
	if len(userIDs) == 0 {
		return nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, disconnectReconcileTimeout)
	defer cancel()
	activeIDs := make(map[string]struct{}, len(userIDs))
	for start := 0; start < len(userIDs); start += disconnectReconcileBatchSize {
		end := min(start+disconnectReconcileBatchSize, len(userIDs))
		rows, err := s.db.Pool.Query(queryCtx,
			`SELECT "id" FROM "User" WHERE "id" = ANY($1::text[]) AND "isActive" = true`,
			userIDs[start:end])
		if err != nil {
			return fmt.Errorf("load active realtime recipients: %w", err)
		}
		for rows.Next() {
			var userID string
			if err := rows.Scan(&userID); err != nil {
				rows.Close()
				return fmt.Errorf("scan active realtime recipient: %w", err)
			}
			activeIDs[userID] = struct{}{}
		}
		rowsErr := rows.Err()
		rows.Close()
		if rowsErr != nil {
			return fmt.Errorf("iterate active realtime recipients: %w", rowsErr)
		}
	}

	for _, userID := range userIDs {
		if _, active := activeIDs[userID]; !active {
			s.disconnectLocalUser(userID)
		}
	}
	return nil
}

func (s *Server) WaitReady(ctx context.Context) error {
	if s.disconnects == nil {
		return nil
	}
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for realtime disconnect subscription: %w", ctx.Err())
	}
}

const realtimeRetryDelay = 250 * time.Millisecond

func waitForRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *Server) DisconnectUser(ctx context.Context, userID string) error {
	if userID == "" {
		return errors.New("user id is required for realtime disconnect")
	}
	s.disconnectLocalUser(userID)
	if s.disconnects == nil {
		return errors.New("realtime disconnect bus is unavailable")
	}
	return s.disconnects.PublishUserDisconnect(ctx, userID)
}

func (s *Server) canDeliverToUser(userID string) bool {
	if s.db == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var active bool
	if err := s.db.Pool.QueryRow(ctx, `SELECT "isActive" FROM "User" WHERE "id" = $1`, userID).Scan(&active); err != nil {
		s.logger.Warn("realtime delivery denied: account status unavailable", "userId", userID, "error", err.Error())
		return false
	}
	return active
}

// GetSocketIOServer returns the underlying gsocketio server for advanced usage.
func (s *Server) GetSocketIOServer() *sio.Server {
	return s.sio
}
