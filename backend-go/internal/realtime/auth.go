package realtime

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/identity"

	sio "github.com/shishir1290/gsocketio"
)

// AuthHandler holds the dependencies for Socket.IO authentication.
type AuthHandler struct {
	tokenService *auth.TokenService
	verifier     identity.Verifier
	logger       *slog.Logger
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(tokenService *auth.TokenService, cfg config.Config, logger *slog.Logger, databases ...*database.DB) *AuthHandler {
	verifier := identity.Verifier(tokenService)
	if len(databases) > 0 {
		verifier = auth.NewActiveAccountVerifier(tokenService, databases[0])
	}
	return &AuthHandler{
		tokenService: tokenService,
		verifier:     verifier,
		logger:       logger,
	}
}

// getTokenFromHandshake extracts the token from the Socket.IO handshake auth.
func getTokenFromHandshake(ctx any) (string, bool) {
	if ctx == nil {
		return "", false
	}

	// The context in OnConnect contains the auth object sent by the client
	// It can be a map[string]any or json.RawMessage
	data, err := json.Marshal(ctx)
	if err != nil {
		return "", false
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return "", false
	}

	// Check auth.token first (Socket.IO client sends auth as {token: "..."})
	if token, ok := m["token"].(string); ok && token != "" {
		return token, true
	}

	return "", false
}

// VerifyConnection verifies the Socket.IO connection auth.
// Returns the user ID if valid, empty string if should reject.
func (h *AuthHandler) VerifyConnection(c sio.Conn, _ any) (string, error) {
	// Extract token from handshake auth
	token, ok := getTokenFromHandshake(c.Context())
	if !ok || token == "" {
		h.logger.Debug("rejected socket connection: no token")
		return "", fmt.Errorf("no token")
	}

	// Verify JWT
	principal, err := h.verifier.VerifyAccessToken(token)
	if err != nil {
		h.logger.Debug("rejected socket connection: invalid token", "error", err)
		return "", fmt.Errorf("invalid token")
	}

	// Require sub and jti (already enforced by VerifyAccessToken)
	if principal.Subject == "" || principal.JTI == "" {
		h.logger.Debug("rejected socket connection: missing sub or jti")
		return "", fmt.Errorf("invalid token claims")
	}

	return principal.Subject, nil
}

// ContextWithUserID stores the user ID in the connection context for later use.
func ContextWithUserID(userID string) any {
	return map[string]string{"userId": userID}
}

// UserIDFromContext extracts the user ID from the connection context.
func UserIDFromContext(ctx any) (string, bool) {
	if ctx == nil {
		return "", false
	}
	data, ok := ctx.(map[string]string)
	if !ok {
		return "", false
	}
	userID, ok := data["userId"]
	return userID, ok
}
