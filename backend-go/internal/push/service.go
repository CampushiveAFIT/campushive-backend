package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
)

// Payload is the JSON structure delivered to the browser Service Worker.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	URL   string `json:"url,omitempty"`
	Tag   string `json:"tag,omitempty"`
}

// SubscribeRequest represents a browser PushSubscription JSON object.
type SubscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// UnsubscribeRequest identifies a subscription endpoint to remove.
type UnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

// SubscriptionRecord is a stored browser push endpoint for a user.
type SubscriptionRecord struct {
	ID        string
	UserID    string
	Endpoint  string
	P256dh    string
	Auth      string
	CreatedAt time.Time
}

// Service manages Web Push subscriptions and VAPID delivery.
type Service struct {
	db     *database.DB
	cfg    config.WebPushCfg
	logger *slog.Logger
	now    func() time.Time
}

// NewService constructs a Web Push Service.
func NewService(db *database.DB, cfg config.WebPushCfg, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:     db,
		cfg:    cfg,
		logger: logger,
		now:    time.Now,
	}
}

// Enabled reports whether VAPID keys are configured.
func (s *Service) Enabled() bool {
	return s.cfg.Enabled()
}

// PublicKey returns the configured VAPID public key.
func (s *Service) PublicKey() string {
	return s.cfg.PublicKey
}

// Subscribe upserts a browser push subscription for userID.
func (s *Service) Subscribe(ctx context.Context, userID string, req SubscribeRequest, userAgent string) (string, error) {
	endpoint := strings.TrimSpace(req.Endpoint)
	p256dh := strings.TrimSpace(req.Keys.P256dh)
	auth := strings.TrimSpace(req.Keys.Auth)

	var errs []string
	if endpoint == "" || (!strings.HasPrefix(endpoint, "https://") && !strings.HasPrefix(endpoint, "http://localhost")) {
		errs = append(errs, "endpoint must be a valid https URL.")
	}
	if p256dh == "" {
		errs = append(errs, "keys.p256dh is required.")
	}
	if auth == "" {
		errs = append(errs, "keys.auth is required.")
	}
	if len(errs) > 0 {
		return "", httpx.ValidationError(errs)
	}

	now := s.now()
	id := uuid.NewString()
	var ua *string
	if trimmed := strings.TrimSpace(userAgent); trimmed != "" {
		if len(trimmed) > 500 {
			trimmed = trimmed[:500]
		}
		ua = &trimmed
	}

	var storedID string
	err := s.db.Pool.QueryRow(ctx,
		`INSERT INTO "PushSubscription" ("id","userId","endpoint","p256dh","auth","userAgent","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,$7)
		ON CONFLICT ("endpoint") DO UPDATE
		SET "userId" = EXCLUDED."userId",
		    "p256dh" = EXCLUDED."p256dh",
		    "auth" = EXCLUDED."auth",
		    "userAgent" = EXCLUDED."userAgent",
		    "updatedAt" = EXCLUDED."updatedAt"
		RETURNING "id"`,
		id, userID, endpoint, p256dh, auth, ua, now).Scan(&storedID)
	if err != nil {
		return "", fmt.Errorf("upsert push subscription: %w", err)
	}
	return storedID, nil
}

// Unsubscribe deletes the push subscription matching userID and endpoint.
func (s *Service) Unsubscribe(ctx context.Context, userID, endpoint string) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return httpx.ValidationError([]string{"endpoint is required."})
	}
	_, err := s.db.Pool.Exec(ctx,
		`DELETE FROM "PushSubscription" WHERE "userId" = $1 AND "endpoint" = $2`,
		userID, endpoint)
	if err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}

// SendToUser delivers a Web Push notification to every active device registered
// for userID. It returns transient delivery errors so an outbox caller can retry
// and removes expired endpoints (HTTP 404/410).
func (s *Service) SendToUser(ctx context.Context, userID string, payload Payload) error {
	if !s.cfg.Enabled() || s.db == nil || s.db.Pool == nil {
		return nil
	}

	rows, err := s.db.Pool.Query(ctx,
		`SELECT "id","endpoint","p256dh","auth" FROM "PushSubscription" WHERE "userId" = $1`,
		userID)
	if err != nil {
		s.logger.Warn("webpush query subscriptions failed", "userId", userID, "error", err)
		return fmt.Errorf("query push subscriptions: %w", err)
	}

	var subs []SubscriptionRecord
	for rows.Next() {
		var rec SubscriptionRecord
		if err := rows.Scan(&rec.ID, &rec.Endpoint, &rec.P256dh, &rec.Auth); err != nil {
			s.logger.Warn("webpush scan subscription failed", "userId", userID, "error", err)
			rows.Close()
			return fmt.Errorf("scan push subscription: %w", err)
		}
		subs = append(subs, rec)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate push subscriptions: %w", err)
	}
	rows.Close()
	if len(subs) == 0 {
		return nil
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		s.logger.Warn("webpush marshal payload failed", "error", err)
		return fmt.Errorf("marshal push payload: %w", err)
	}

	opts := &webpush.Options{
		Subscriber:      s.cfg.Subject,
		VAPIDPublicKey:  s.cfg.PublicKey,
		VAPIDPrivateKey: s.cfg.PrivateKey,
		TTL:             300,
	}

	var deliveryErr error
	for _, sub := range subs {
		resp, err := webpush.SendNotificationWithContext(ctx, raw, &webpush.Subscription{
			Endpoint: sub.Endpoint,
			Keys: webpush.Keys{
				P256dh: sub.P256dh,
				Auth:   sub.Auth,
			},
		}, opts)
		if err != nil {
			s.logger.Warn("webpush send failed", "userId", userID, "subscriptionId", sub.ID, "error", err)
			deliveryErr = errors.Join(deliveryErr, fmt.Errorf("send push to subscription %s: %w", sub.ID, err))
			continue
		}
		if resp.Body != nil {
			_ = resp.Body.Close()
		}

		// 404 Not Found or 410 Gone means the browser revoked the subscription.
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			if _, err := s.db.Pool.Exec(ctx, `DELETE FROM "PushSubscription" WHERE "id" = $1`, sub.ID); err != nil {
				deliveryErr = errors.Join(deliveryErr, fmt.Errorf("remove expired push subscription %s: %w", sub.ID, err))
			}
		} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			deliveryErr = errors.Join(deliveryErr, fmt.Errorf("push provider returned HTTP %d for subscription %s", resp.StatusCode, sub.ID))
		}
	}
	return deliveryErr
}
