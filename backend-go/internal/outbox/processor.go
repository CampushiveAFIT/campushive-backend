package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/notifications"
	"campus-hive/backend-go/internal/realtime"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DomainEventRow represents a row in the DomainEvent table.
type DomainEventRow struct {
	ID            string
	Type          string
	AggregateType string
	AggregateID   string
	ActorID       *string
	Payload       json.RawMessage
	Status        string
	Attempts      int
	AvailableAt   time.Time
	LastError     *string
	CreatedAt     time.Time
	ProcessedAt   *time.Time
}

// Processor processes domain events from the outbox.
type Processor struct {
	db            *database.DB
	realtime      realtime.Emitter
	logger        *slog.Logger
	now           func() time.Time
	handlers      map[string]EventHandler
	notifications *notifications.Service
}

const (
	claimLease    = time.Minute
	maxAttempts   = 10
	maxRetryDelay = 15 * time.Minute
)

var errClaimLost = errors.New("outbox event claim was lost")

// EventHandler handles a specific domain event type.
type EventHandler func(ctx context.Context, event DomainEventRow) error

// NewProcessor creates a new outbox processor.

func NewProcessor(db *database.DB, rt realtime.Emitter, logger *slog.Logger, pushers ...notifications.Pusher) *Processor {
	notificationService := notifications.NewService(db).WithRealtime(rt)
	if len(pushers) > 0 && pushers[0] != nil {
		notificationService.WithPush(pushers[0])
	}
	p := &Processor{
		db:            db,
		realtime:      rt,
		logger:        logger,
		now:           time.Now,
		handlers:      make(map[string]EventHandler),
		notifications: notificationService,
	}
	p.registerDefaultHandlers()
	return p
}

// registerDefaultHandlers registers the built-in event handlers.
func (p *Processor) registerDefaultHandlers() {
	p.handlers["message.created"] = p.handleMessageCreated
	p.handlers["message.updated"] = p.handleMessageUpdated
	p.handlers["message.deleted"] = p.handleMessageDeleted
	for _, eventType := range []string{"post.created", "post.liked", "post.commented", "user.followed", "event.cancelled", "user.mentioned"} {
		p.handlers[eventType] = func(ctx context.Context, event DomainEventRow) error {
			return p.notifications.HandleDomainEvent(ctx, notifications.DomainEvent{
				ID: event.ID, Type: event.Type, ActorID: event.ActorID, Payload: event.Payload,
			})
		}
	}
	p.handlers["notification.realtime"] = p.handleNotificationRealtime
	p.handlers["notification.push"] = p.handleNotificationPush
}

// RegisterHandler registers a custom event handler.
func (p *Processor) RegisterHandler(eventType string, handler EventHandler) {
	p.handlers[eventType] = handler
}

// ProcessBatch processes a batch of pending domain events.
func (p *Processor) ProcessBatch(ctx context.Context, batchSize int) (int, error) {
	if batchSize <= 0 {
		return 0, nil
	}
	events, err := p.claimBatch(ctx, batchSize)
	if err != nil {
		return 0, err
	}

	if len(events) == 0 {
		return 0, nil
	}

	processed := 0
	var batchErr error
	for _, e := range events {
		if err := p.processEvent(ctx, e); err != nil {
			if errors.Is(err, realtime.ErrNotificationRecipientInactive) {
				p.logger.Info("notification delivery permanently suppressed", "eventId", e.ID, "type", e.Type)
				if markErr := p.markUndeliverable(ctx, e, err.Error()); markErr != nil {
					batchErr = errors.Join(batchErr, markErr)
				}
				continue
			}
			p.logger.Error("failed to process domain event", "eventId", e.ID, "type", e.Type, "error", err)
			stateCtx := ctx
			var cancel context.CancelFunc
			if ctx.Err() != nil {
				// A canceled worker context must not prevent persisting the retry.
				// The event's lease remains the crash-recovery fallback if DB is down.
				stateCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			}
			markErr := p.markFailed(stateCtx, e, err.Error())
			if cancel != nil {
				cancel()
			}
			if markErr != nil {
				batchErr = errors.Join(batchErr, markErr)
			}
		} else {
			if err := p.markDone(ctx, e); err != nil {
				batchErr = errors.Join(batchErr, err)
			} else {
				processed++
			}
		}
	}

	return processed, batchErr
}

// markUndeliverable records a confirmed permanent delivery suppression without
// consuming retry attempts. Infrastructure errors continue through markFailed.
func (p *Processor) markUndeliverable(ctx context.Context, event DomainEventRow, reason string) error {
	tag, err := p.db.Pool.Exec(ctx, `
		UPDATE "DomainEvent"
		SET "status"='FAILED', "lastError"=$2, "availableAt"=$3
		WHERE "id"=$1 AND "status"='PROCESSING' AND "availableAt"=$4`,
		event.ID, reason, p.now(), event.AvailableAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errClaimLost
	}
	return nil
}

// claimBatch atomically leases due events. Expired PROCESSING leases are
// eligible again, so a worker crash cannot strand events indefinitely.
func (p *Processor) claimBatch(ctx context.Context, batchSize int) ([]DomainEventRow, error) {
	var events []DomainEventRow
	err := p.db.InTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH picked AS (
				SELECT "id" FROM "DomainEvent"
				WHERE "status" IN ('PENDING', 'PROCESSING') AND "availableAt" <= $1
				ORDER BY "availableAt" ASC, "createdAt" ASC
				LIMIT $2
				FOR UPDATE SKIP LOCKED
			)
			UPDATE "DomainEvent" e
			SET "status" = 'PROCESSING', "availableAt" = $3
			FROM picked
			WHERE e."id" = picked."id"
			RETURNING e."id", e."type", e."aggregateType", e."aggregateId", e."actorId", e."payload",
			          e."status", e."attempts", e."availableAt", e."lastError", e."createdAt", e."processedAt"`,
			p.now(), batchSize, p.now().Add(claimLease))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e DomainEventRow
			if err := rows.Scan(&e.ID, &e.Type, &e.AggregateType, &e.AggregateID, &e.ActorID, &e.Payload,
				&e.Status, &e.Attempts, &e.AvailableAt, &e.LastError, &e.CreatedAt, &e.ProcessedAt); err != nil {
				return err
			}
			events = append(events, e)
		}
		return rows.Err()
	})
	return events, err
}

// processEvent processes a single domain event.
func (p *Processor) processEvent(ctx context.Context, event DomainEventRow) error {
	handler, ok := p.handlers[event.Type]
	if !ok {
		p.logger.Warn("no handler for domain event type", "type", event.Type)
		return fmt.Errorf("no handler for domain event type %q", event.Type)
	}
	return handler(ctx, event)
}

type notificationDeliveryPayload struct {
	NotificationID string `json:"notificationId"`
	RecipientID    string `json:"recipientId"`
}

func decodeNotificationDelivery(payload json.RawMessage) (notificationDeliveryPayload, error) {
	var delivery notificationDeliveryPayload
	if err := json.Unmarshal(payload, &delivery); err != nil {
		return delivery, err
	}
	if delivery.NotificationID == "" || delivery.RecipientID == "" {
		return delivery, errors.New("notification delivery payload is missing notificationId or recipientId")
	}
	return delivery, nil
}

func (p *Processor) handleNotificationRealtime(ctx context.Context, event DomainEventRow) error {
	delivery, err := decodeNotificationDelivery(event.Payload)
	if err != nil {
		return err
	}
	return p.notifications.DeliverRealtime(ctx, delivery.NotificationID, delivery.RecipientID)
}

func (p *Processor) handleNotificationPush(ctx context.Context, event DomainEventRow) error {
	delivery, err := decodeNotificationDelivery(event.Payload)
	if err != nil {
		return err
	}
	return p.notifications.DeliverPush(ctx, delivery.NotificationID, delivery.RecipientID)
}

// markDone marks an event as processed.
func (p *Processor) markDone(ctx context.Context, event DomainEventRow) error {
	tag, err := p.db.Pool.Exec(ctx, `
		UPDATE "DomainEvent"
		SET "status" = 'DONE', "processedAt" = $2
		WHERE "id" = $1 AND "status" = 'PROCESSING' AND "availableAt" = $3`,
		event.ID, p.now(), event.AvailableAt,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errClaimLost
	}
	return nil
}

// markFailed marks an event as failed and increments attempts.
func (p *Processor) markFailed(ctx context.Context, event DomainEventRow, errorMsg string) error {
	attempt := event.Attempts + 1
	status := "PENDING"
	availableAt := p.now().Add(retryDelay(attempt))
	if attempt >= maxAttempts {
		status = "FAILED"
		availableAt = p.now()
	}
	tag, err := p.db.Pool.Exec(ctx, `
		UPDATE "DomainEvent"
		SET "status" = $2::"DomainEventStatus", "attempts" = $3, "lastError" = $4, "availableAt" = $5
		WHERE "id" = $1 AND "status" = 'PROCESSING' AND "availableAt" = $6`, event.ID, status, attempt, errorMsg, availableAt, event.AvailableAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errClaimLost
	}
	return nil
}

func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt >= 11 {
		return maxRetryDelay
	}
	return time.Second << (attempt - 1)
}

// Run starts the outbox processor loop.
func (p *Processor) Run(ctx context.Context, pollInterval time.Duration, batchSize int) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			p.logger.Info("outbox processor stopping")
			return
		case <-ticker.C:
			processed, err := p.ProcessBatch(ctx, batchSize)
			if err != nil {
				p.logger.Error("outbox batch processing failed", "error", err)
			} else if processed > 0 {
				p.logger.Debug("processed domain events", "count", processed)
			}
		}
	}
}

// Payload types for message events
type MessageEventPayload struct {
	MessageID      string `json:"messageId"`
	ConversationID string `json:"conversationId"`
}

// handleMessageCreated handles message.created events.
func (p *Processor) handleMessageCreated(ctx context.Context, event DomainEventRow) error {
	var payload MessageEventPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	// Fetch the message to get the full view and conversation members
	msg, err := p.fetchMessage(ctx, payload.MessageID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil // Message vanished; nothing to deliver
		}
		return err
	}

	// Get conversation members
	members, err := p.fetchConversationMembers(ctx, payload.ConversationID)
	if err != nil {
		return err
	}

	// Emit to both members
	userIDs := make([]string, len(members))
	for i, m := range members {
		userIDs[i] = m.UserID
	}

	p.realtime.EmitMessageCreated(userIDs, msg)
	return nil
}

// handleMessageUpdated handles message.updated events.
func (p *Processor) handleMessageUpdated(ctx context.Context, event DomainEventRow) error {
	var payload MessageEventPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	msg, err := p.fetchMessage(ctx, payload.MessageID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}

	members, err := p.fetchConversationMembers(ctx, payload.ConversationID)
	if err != nil {
		return err
	}

	userIDs := make([]string, len(members))
	for i, m := range members {
		userIDs[i] = m.UserID
	}

	p.realtime.EmitMessageUpdated(userIDs, msg)
	return nil
}

// handleMessageDeleted handles message.deleted events.
func (p *Processor) handleMessageDeleted(ctx context.Context, event DomainEventRow) error {
	var payload MessageEventPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	// For deleted messages, we still emit the event with the message ID
	// The client can use the message ID to remove it from UI
	msg := map[string]any{
		"id":             payload.MessageID,
		"conversationId": payload.ConversationID,
		"isDeleted":      true,
		"deletedAt":      p.now(),
	}

	members, err := p.fetchConversationMembers(ctx, payload.ConversationID)
	if err != nil {
		return err
	}

	userIDs := make([]string, len(members))
	for i, m := range members {
		userIDs[i] = m.UserID
	}

	p.realtime.EmitMessageDeleted(userIDs, msg)
	return nil
}

// fetchMessage fetches a message by ID.
func (p *Processor) fetchMessage(ctx context.Context, messageID string) (map[string]any, error) {
	row := p.db.Pool.QueryRow(ctx, `
		SELECT "id", "conversationId", "senderId", "clientMessageId", "body",
		       "deletedAt", "createdAt", "updatedAt"
		FROM "Message"
		WHERE "id" = $1`, messageID)

	var msg messageRow
	err := row.Scan(
		&msg.ID, &msg.ConversationID, &msg.SenderID, &msg.ClientMessageID,
		&msg.Body, &msg.DeletedAt, &msg.CreatedAt, &msg.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return messageToMap(msg), nil
}

// fetchConversationMembers fetches all members of a conversation.
func (p *Processor) fetchConversationMembers(ctx context.Context, conversationID string) ([]ConversationMember, error) {
	rows, err := p.db.Pool.Query(ctx, `
		SELECT "userId" FROM "ConversationMember" WHERE "conversationId" = $1`,
		conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []ConversationMember
	for rows.Next() {
		var m ConversationMember
		if err := rows.Scan(&m.UserID); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

// ConversationMember represents a conversation member.
type ConversationMember struct {
	UserID string
}

// messageRow is the internal row representation for Message.
type messageRow struct {
	ID              string
	ConversationID  string
	SenderID        string
	ClientMessageID string
	Body            string
	DeletedAt       *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// messageToMap converts a messageRow to a map for JSON serialization.
func messageToMap(m messageRow) map[string]any {
	deleted := m.DeletedAt != nil
	var body *string
	if !deleted {
		b := m.Body
		body = &b
	}
	return map[string]any{
		"id":              m.ID,
		"conversationId":  m.ConversationID,
		"senderId":        m.SenderID,
		"clientMessageId": m.ClientMessageID,
		"body":            body,
		"deletedAt":       m.DeletedAt,
		"isDeleted":       deleted,
		"createdAt":       m.CreatedAt,
		"updatedAt":       m.UpdatedAt,
	}
}

// SetClock sets a custom clock function for testing.
func (p *Processor) SetClock(now func() time.Time) {
	p.now = now
	p.notifications.SetClock(now)
}

// sqlNullString converts a string pointer to sql.NullString.
func sqlNullString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: *s, Valid: true}
}

// pgtypeTimestamp converts a time.Time pointer to pgtype.Timestamp.
func pgtypeTimestamp(t *time.Time) pgtype.Timestamp {
	if t == nil {
		return pgtype.Timestamp{Valid: false}
	}
	return pgtype.Timestamp{Time: *t, Valid: true}
}
