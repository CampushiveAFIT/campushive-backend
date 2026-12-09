package push

import (
	"encoding/json"
	"net/http"

	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"

	"github.com/go-chi/chi/v5"
)

// Handler exposes HTTP endpoints for Web Push subscription management.
type Handler struct {
	service *Service
}

// NewHandler constructs a push Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Register mounts the push endpoints under the authenticated /push router.
func (h *Handler) Register(r chi.Router) {
	r.Get("/vapid-public-key", h.vapidPublicKey)
	r.Post("/subscriptions", h.subscribe)
	r.Delete("/subscriptions", h.unsubscribe)
}

func (h *Handler) vapidPublicKey(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":   h.service.Enabled(),
		"publicKey": h.service.PublicKey(),
	})
}

func (h *Handler) subscribe(w http.ResponseWriter, r *http.Request) {
	var req SubscribeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, httpx.ValidationError([]string{"invalid JSON body."}))
		return
	}
	userID := identity.PrincipalFromRequest(r).Subject
	id, err := h.service.Subscribe(r.Context(), userID, req, r.UserAgent())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"subscribed": true,
		"id":         id,
	})
}

func (h *Handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var req UnsubscribeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, httpx.ValidationError([]string{"invalid JSON body."}))
		return
	}
	userID := identity.PrincipalFromRequest(r).Subject
	if err := h.service.Unsubscribe(r.Context(), userID, req.Endpoint); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"unsubscribed": true,
	})
}
