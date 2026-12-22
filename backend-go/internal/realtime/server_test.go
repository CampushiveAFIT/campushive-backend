package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/logging"
	"campus-hive/backend-go/internal/moderation"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

func TestAuthHandler_VerifyConnection_ValidToken(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)
	handler := NewAuthHandler(tokenService, cfg, logger)

	userID := uuid.NewString()
	token, err := tokenService.SignAccessToken(userID, "user")
	if err != nil {
		t.Fatalf("failed to sign token: %v", err)
	}

	// Create a mock connection with auth in context
	authData := map[string]any{"token": token}
	mockConn := &mockConn{ctx: authData, namespace: "/"}

	result, err := handler.VerifyConnection(mockConn, nil)
	if err != nil {
		t.Fatalf("expected valid token to pass, got error: %v", err)
	}
	if result != userID {
		t.Errorf("expected userID %s, got %s", userID, result)
	}
}

func TestAuthHandler_VerifyConnection_RejectsSuspendedUser(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	cfg := testutil.TestConfig(t)
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)
	handler := NewAuthHandler(tokenService, cfg, logger, db)

	userID := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "User" ("id","email","passwordHash","role","verificationStatus","isActive","createdAt","updatedAt")
		VALUES ($1,$2,'hash','STUDENT','UNVERIFIED',false,$3,$3)`,
		userID, userID+"@test.local", now); err != nil {
		t.Fatalf("seed suspended user: %v", err)
	}
	token, err := tokenService.SignAccessToken(userID, "STUDENT")
	if err != nil {
		t.Fatalf("sign access token: %v", err)
	}
	mockConn := &mockConn{ctx: map[string]any{"token": token}, namespace: "/"}
	if _, err := handler.VerifyConnection(mockConn, nil); err == nil {
		t.Fatal("suspended user Socket.IO connection remained valid")
	}
}

func TestSuspensionDisconnectsSocketsAcrossInstancesAndRejectsReconnect(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokenService := auth.NewTokenService(cfg.JWT)
	token, err := tokenService.SignAccessToken(userID, "STUDENT")
	if err != nil {
		t.Fatalf("issue access token: %v", err)
	}

	bus := &memoryDisconnectBus{}
	instanceA := NewServerWithDisconnectBus(cfg, tokenService, testutil.TestLogger(t), db, bus)
	instanceB := NewServerWithDisconnectBus(cfg, tokenService, testutil.TestLogger(t), db, bus)
	connA := &mockConn{id: "socket-a", ctx: ContextWithUserID(userID), closed: make(chan struct{})}
	connB := &mockConn{id: "socket-b", ctx: ContextWithUserID(userID), closed: make(chan struct{})}
	instanceA.registerConnection(userID, connA)
	instanceB.registerConnection(userID, connB)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go instanceA.listenForUserDisconnects(ctx)
	go instanceB.listenForUserDisconnects(ctx)
	waitForSubscribers(t, bus, 2)

	var delivered atomic.Int32
	instanceA.SetEmitFunc(func(string, any) { delivered.Add(1) })
	instanceB.SetEmitFunc(func(string, any) { delivered.Add(1) })

	service := moderation.NewService(db, instanceA)
	if err := service.SuspendUser(ctx, moderatorID, userID, "Test suspension"); err != nil {
		t.Fatalf("SuspendUser: %v", err)
	}
	awaitClosed(t, connA.closed)
	awaitClosed(t, connB.closed)

	if _, err := instanceB.auth.VerifyConnection(&mockConn{ctx: map[string]any{"token": token}}, nil); err == nil {
		t.Fatal("suspended user reconnected with a previously issued token")
	}
	instanceA.EmitToUser(userID, map[string]string{"event": "notification"})
	instanceA.EmitMessageCreated([]string{userID}, map[string]string{"event": "message"})
	instanceB.EmitMessageUpdated([]string{userID}, map[string]string{"event": "message"})
	instanceB.EmitMessageDeleted([]string{userID}, map[string]string{"event": "message"})
	if got := delivered.Load(); got != 0 {
		t.Fatalf("delivered %d events to suspended user, want none", got)
	}
}

func seedRealtimeUser(t *testing.T, db *database.DB, role string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "User" ("id","email","passwordHash","role","verificationStatus","createdAt","updatedAt")
		VALUES ($1,$2,'hash',$3,'UNVERIFIED',$4,$4)`,
		id, id+"@test.local", role, now); err != nil {
		t.Fatalf("seed realtime user: %v", err)
	}
	return id
}

type memoryDisconnectBus struct {
	mu                sync.Mutex
	subscribers       []chan string
	publishErr        error
	subscribeErr      error
	subscribeFailures int
	successfulSubs    int
	dropPublishes     bool
}

func (b *memoryDisconnectBus) PublishUserDisconnect(ctx context.Context, userID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.publishErr != nil {
		return b.publishErr
	}
	if b.dropPublishes {
		return nil
	}
	for _, subscriber := range b.subscribers {
		select {
		case subscriber <- userID:
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	return nil
}

func (b *memoryDisconnectBus) SubscribeUserDisconnects(ctx context.Context) (<-chan string, error) {
	channel := make(chan string, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subscribeErr != nil {
		return nil, b.subscribeErr
	}
	if b.subscribeFailures > 0 {
		b.subscribeFailures--
		return nil, errors.New("temporary subscriber failure")
	}
	b.subscribers = append(b.subscribers, channel)
	b.successfulSubs++
	return channel, nil
}

func (b *memoryDisconnectBus) closeSubscribersAndFailNextSubscribe() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, subscriber := range b.subscribers {
		close(subscriber)
	}
	b.subscribers = nil
	b.subscribeFailures++
}

func TestRedisDisconnectFailureKeepsSuspensionGateAndLocalDisconnect(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokens := auth.NewTokenService(cfg.JWT)
	bus := &memoryDisconnectBus{publishErr: errors.New("redis unavailable")}
	server := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	closed := make(chan struct{})
	conn := &mockConn{id: "local-socket", ctx: ContextWithUserID(userID), closed: closed}
	server.registerConnection(userID, conn)

	err := moderation.NewService(db, server).SuspendUser(context.Background(), moderatorID, userID, "test outage")
	if err == nil {
		t.Fatal("SuspendUser should report the Redis disconnect publish failure")
	}
	awaitClosed(t, closed)
	var active bool
	if err := db.Pool.QueryRow(context.Background(), `SELECT "isActive" FROM "User" WHERE "id"=$1`, userID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active {
		t.Fatal("Redis failure must not roll back committed suspension")
	}
	if err := server.EmitNotificationToUser(context.Background(), userID, map[string]string{"id": "n1"}); !errors.Is(err, ErrNotificationRecipientInactive) {
		t.Fatalf("checked realtime delivery error=%v, want ErrNotificationRecipientInactive", err)
	}
}

func TestReconciliationClosesSocketAfterMissedDisconnectEvent(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokens := auth.NewTokenService(cfg.JWT)
	bus := &memoryDisconnectBus{dropPublishes: true}

	remote := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	remote.reconcileEvery = 20 * time.Millisecond
	publisher := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	closed := make(chan struct{})
	remote.registerConnection(userID, &mockConn{id: "missed-event-socket", ctx: ContextWithUserID(userID), closed: closed})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go remote.listenForUserDisconnects(ctx)
	waitForSubscribers(t, bus, 1)

	err := moderation.NewService(db, publisher).SuspendUser(ctx, moderatorID, userID, "missed event")
	if err != nil {
		t.Fatalf("SuspendUser: %v", err)
	}
	awaitClosed(t, closed)
}

func TestFailedDisconnectPublishEventuallyReconcilesRemoteSocket(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokens := auth.NewTokenService(cfg.JWT)
	bus := &memoryDisconnectBus{publishErr: errors.New("redis unavailable")}

	remote := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	remote.reconcileEvery = 20 * time.Millisecond
	publisher := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	closed := make(chan struct{})
	remote.registerConnection(userID, &mockConn{id: "publish-failure-socket", ctx: ContextWithUserID(userID), closed: closed})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go remote.listenForUserDisconnects(ctx)
	waitForSubscribers(t, bus, 1)

	err := moderation.NewService(db, publisher).SuspendUser(ctx, moderatorID, userID, "publish failure")
	if err == nil {
		t.Fatal("SuspendUser should report the failed Pub/Sub publish")
	}
	awaitClosed(t, closed)
	var active bool
	if err := db.Pool.QueryRow(ctx, `SELECT "isActive" FROM "User" WHERE "id"=$1`, userID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active {
		t.Fatal("failed disconnect publish rolled back suspension")
	}
}

func TestSubscriberRecoveryReconcilesSocketsAfterMissedDisconnect(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokens := auth.NewTokenService(cfg.JWT)
	bus := &memoryDisconnectBus{dropPublishes: true}

	remote := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	remote.reconcileEvery = time.Hour
	publisher := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, bus)
	closed := make(chan struct{})
	remote.registerConnection(userID, &mockConn{id: "recovery-socket", ctx: ContextWithUserID(userID), closed: closed})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go remote.listenForUserDisconnects(ctx)
	waitForSubscribers(t, bus, 1)

	if err := moderation.NewService(db, publisher).SuspendUser(ctx, moderatorID, userID, "subscriber recovery"); err != nil {
		t.Fatalf("SuspendUser: %v", err)
	}
	select {
	case <-closed:
		t.Fatal("missed Pub/Sub event unexpectedly disconnected remote socket")
	default:
	}

	bus.closeSubscribersAndFailNextSubscribe()
	waitForSubscriptionCount(t, bus, 2)
	awaitClosed(t, closed)
}

func TestCheckedNotificationEmitHoldsAccountLockThroughEmit(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()
	userID := seedRealtimeUser(t, db, "STUDENT")
	moderatorID := seedRealtimeUser(t, db, "MODERATOR")
	cfg := testutil.TestConfig(t)
	tokens := auth.NewTokenService(cfg.JWT)
	server := NewServerWithDisconnectBus(cfg, tokens, testutil.TestLogger(t), db, &memoryDisconnectBus{})
	emitEntered := make(chan struct{})
	finishEmit := make(chan struct{})
	server.SetEmitFunc(func(string, any) {
		close(emitEntered)
		<-finishEmit
	})

	emitDone := make(chan error, 1)
	go func() {
		emitDone <- server.EmitNotificationToUser(context.Background(), userID, map[string]string{"id": "n1"})
	}()
	select {
	case <-emitEntered:
	case <-time.After(time.Second):
		t.Fatal("notification emit did not start")
	}

	suspendDone := make(chan error, 1)
	go func() {
		suspendDone <- moderation.NewService(db, server).SuspendUser(context.Background(), moderatorID, userID, "lock test")
	}()
	select {
	case err := <-suspendDone:
		t.Fatalf("suspension completed while checked emit held the account lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(finishEmit)
	if err := <-emitDone; err != nil {
		t.Fatalf("checked emit: %v", err)
	}
	if err := <-suspendDone; err != nil {
		t.Fatalf("suspension after emit: %v", err)
	}
}

func TestCheckedNotificationEmitReturnsDatabaseErrorsAsTransient(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	userID := seedRealtimeUser(t, db, "STUDENT")
	cfg := testutil.TestConfig(t)
	server := NewServerWithDisconnectBus(cfg, auth.NewTokenService(cfg.JWT), testutil.TestLogger(t), db, nil)
	db.Close()
	err := server.EmitNotificationToUser(context.Background(), userID, map[string]string{"id": "n1"})
	if err == nil {
		t.Fatal("closed database should fail checked notification delivery")
	}
	if errors.Is(err, ErrNotificationRecipientInactive) {
		t.Fatalf("database error was misclassified as permanent inactivity: %v", err)
	}
}

func TestDisconnectSubscriberReportsRedisFailure(t *testing.T) {
	wantErr := errors.New("redis subscribe unavailable")
	bus := &memoryDisconnectBus{subscribeErr: wantErr}
	if _, err := bus.SubscribeUserDisconnects(context.Background()); !errors.Is(err, wantErr) {
		t.Fatalf("SubscribeUserDisconnects error=%v, want %v", err, wantErr)
	}
}

func waitForSubscribers(t *testing.T, bus *memoryDisconnectBus, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		bus.mu.Lock()
		count := len(bus.subscribers)
		bus.mu.Unlock()
		if count == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("disconnect subscribers did not reach %d", want)
}

func waitForSubscriptionCount(t *testing.T, bus *memoryDisconnectBus, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		bus.mu.Lock()
		count := bus.successfulSubs
		bus.mu.Unlock()
		if count >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("disconnect subscriber did not recover to %d successful subscriptions", want)
}

func awaitClosed(t *testing.T, closed <-chan struct{}) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("socket was not disconnected")
	}
}

func TestServerEmitToUserKeepsBestEffortPanicBehavior(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()
	userID := seedRealtimeUser(t, db, "STUDENT")
	cfg := testutil.TestConfig(t)
	server := NewServerWithDisconnectBus(cfg, auth.NewTokenService(cfg.JWT), testutil.TestLogger(t), db, nil)
	called := false
	server.SetEmitFunc(func(string, any) {
		called = true
		panic("simulated local emit panic")
	})
	server.EmitToUser(userID, map[string]string{"id": "best-effort"})
	if !called {
		t.Fatal("active recipient was not sent through the best-effort emitter")
	}
}

func TestAuthHandler_VerifyConnection_InvalidToken(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)
	handler := NewAuthHandler(tokenService, cfg, logger)

	authData := map[string]any{"token": "invalid-token"}
	mockConn := &mockConn{ctx: authData, namespace: "/"}

	_, err := handler.VerifyConnection(mockConn, nil)
	if err == nil {
		t.Fatal("expected invalid token to fail")
	}
}

func TestAuthHandler_VerifyConnection_MissingToken(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)
	handler := NewAuthHandler(tokenService, cfg, logger)

	// No auth in context
	mockConn := &mockConn{ctx: nil, namespace: "/"}

	_, err := handler.VerifyConnection(mockConn, nil)
	if err == nil {
		t.Fatal("expected missing token to fail")
	}
}

func TestAuthHandler_VerifyConnection_EmptyToken(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)
	handler := NewAuthHandler(tokenService, cfg, logger)

	authData := map[string]any{"token": ""}
	mockConn := &mockConn{ctx: authData, namespace: "/"}

	_, err := handler.VerifyConnection(mockConn, nil)
	if err == nil {
		t.Fatal("expected empty token to fail")
	}
}

func TestServer_OriginCheck_Allowed(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173", "http://example.com"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)

	rt := NewServer(cfg, tokenService, logger)

	// Create a test request with allowed origin
	req := httptest.NewRequest("GET", "/socket.io/", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()

	// The ServeHTTP will check origin and then delegate to gsocketio
	// Since we're not upgrading to WebSocket, gsocketio will return 400
	rt.ServeHTTP(w, req)

	// Origin check passed (no 403), gsocketio returns 400 for non-WebSocket request
	if w.Code == http.StatusForbidden {
		t.Errorf("expected allowed origin to pass, got 403")
	}
}

func TestServer_OriginCheck_Denied(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)

	rt := NewServer(cfg, tokenService, logger)

	req := httptest.NewRequest("GET", "/socket.io/", nil)
	req.Header.Set("Origin", "http://evil.com")
	w := httptest.NewRecorder()

	rt.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected forbidden for denied origin, got %d", w.Code)
	}
}

func TestServer_OriginCheck_NoCORSConfigured(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{}, // Empty = allow all
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)

	rt := NewServer(cfg, tokenService, logger)

	req := httptest.NewRequest("GET", "/socket.io/", nil)
	req.Header.Set("Origin", "http://any-origin.com")
	w := httptest.NewRecorder()

	rt.ServeHTTP(w, req)

	// Should not be forbidden when CORS origins is empty
	if w.Code == http.StatusForbidden {
		t.Errorf("expected empty CORS origins to allow all, got 403")
	}
}

func TestServer_EmitToUser(t *testing.T) {
	cfg := config.Config{
		JWT: config.JWTCfg{
			AccessSecret:  "test-secret",
			RefreshSecret: "test-refresh-secret",
			AccessTTLSec:  900,
			RefreshTTLDay: 30,
		},
		CORSOrigins: []string{"http://localhost:5173"},
	}
	logger := logging.New("debug")
	tokenService := auth.NewTokenService(cfg.JWT)

	rt := NewServer(cfg, tokenService, logger)

	// Start the gsocketio server
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go rt.Start(ctx)
	defer rt.GetSocketIOServer().Close()

	time.Sleep(100 * time.Millisecond)

	// Emit to user (should not panic even if no one is connected)
	userID := uuid.NewString()
	notification := map[string]any{
		"id":        uuid.NewString(),
		"type":      "LIKE",
		"title":     "Test",
		"body":      "Body",
		"data":      map[string]string{},
		"actor":     nil,
		"isRead":    false,
		"readAt":    nil,
		"createdAt": time.Now(),
	}

	// This should not panic
	rt.EmitToUser(userID, notification)
}

func TestUserRoom(t *testing.T) {
	userID := "user-123"
	room := UserRoom(userID)
	expected := "user:user-123"
	if room != expected {
		t.Errorf("expected %s, got %s", expected, room)
	}
}

func TestConstants(t *testing.T) {
	if NotificationCreatedEvent != "notification.created" {
		t.Errorf("NotificationCreatedEvent = %q, want %q", NotificationCreatedEvent, "notification.created")
	}
	if DefaultNamespace != "/" {
		t.Errorf("DefaultNamespace = %q, want %q", DefaultNamespace, "/")
	}
}

// mockConn implements the minimal sio.Conn interface for testing
type mockConn struct {
	ctx       any
	namespace string
	id        string
	closed    chan struct{}
	closeOnce sync.Once
}

func (m *mockConn) Context() any {
	return m.ctx
}

func (m *mockConn) ID() string {
	if m.id != "" {
		return m.id
	}
	return "mock-conn-id"
}

func (m *mockConn) Namespace() string {
	return m.namespace
}

func (m *mockConn) Join(room string) {
}

func (m *mockConn) Leave(room string) {
}

func (m *mockConn) Rooms() []string {
	return nil
}

func (m *mockConn) SetContext(ctx any) {
	m.ctx = ctx
}

func (m *mockConn) Emit(event string, args ...any) error {
	return nil
}

func (m *mockConn) Close() error {
	if m.closed != nil {
		m.closeOnce.Do(func() { close(m.closed) })
	}
	return nil
}
