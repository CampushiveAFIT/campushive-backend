package push

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/identity"

	"github.com/go-chi/chi/v5"
)

func TestVapidPublicKeyEndpoint(t *testing.T) {
	svc := NewService(nil, config.WebPushCfg{
		PublicKey:  "BEl62iUYgUivxIkv69yViEuiBIa-Ib9-SkvMeAtA3LFgDzkrxZJjSgSnfckjBJuBkr3qBUYIHBQFLXYp5Nksh8U",
		PrivateKey: "test-private-key",
		Subject:    "mailto:test@campushive.com",
	}, nil)
	h := NewHandler(svc)

	r := chi.NewRouter()
	h.Register(r)

	req := httptest.NewRequest(http.MethodGet, "/vapid-public-key", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var envelope struct {
		Success bool `json:"success"`
		Data    struct {
			Enabled   bool   `json:"enabled"`
			PublicKey string `json:"publicKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !envelope.Success || !envelope.Data.Enabled || envelope.Data.PublicKey == "" {
		t.Fatalf("unexpected vapid response: %+v", envelope)
	}
}

func TestSubscribeValidationRejectsInvalidEndpoint(t *testing.T) {
	svc := NewService(nil, config.WebPushCfg{}, nil)
	h := NewHandler(svc)

	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := identity.WithPrincipal(r.Context(), identity.Principal{Subject: "u-1"})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	h.Register(r)

	body := bytes.NewBufferString(`{"endpoint":"ftp://invalid","keys":{"p256dh":"","auth":""}}`)
	req := httptest.NewRequest(http.MethodPost, "/subscriptions", body)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid subscription, got %d", rec.Code)
	}
}
