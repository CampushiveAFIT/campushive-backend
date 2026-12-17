package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/logging"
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
}

func (m *mockConn) Context() any {
	return m.ctx
}

func (m *mockConn) ID() string {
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
	return nil
}
