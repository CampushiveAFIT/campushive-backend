package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"time"

	"campus-hive/backend-go/internal/database"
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
	db       *database.DB
	realtime realtime.Emitter
	logger   *slog.Logger
	now      func() time.Time
	handlers map[string]EventHandler
}

// EventHandler handles a specific domain event type.
type EventHandler func(ctx context.Context, event DomainEventRow) error

// NewProcessor creates a new outbox processor.
func NewProcessor(db *database.DB, rt realtime.Emitter, logger *slog.Logger) *Processor {
	p := &Processor{
		db:       db,
		realtime: rt,
		logger:   logger,
		now:      time.Now,
		handlers: make(map[string]EventHandler),
	}
	p.registerDefaultHandlers()
	return p
}

// registerDefaultHandlers registers the built-in event handlers.
func (p *Processor) registerDefaultHandlers() {
	p.handlers["message.created"] = p.handleMessageCreated
	p.handlers["message.updated"] = p.handleMessageUpdated
	p.handlers["message.deleted"] = p.handleMessageDeleted
}

// RegisterHandler registers a custom event handler.
func (p *Processor) RegisterHandler(eventType string, handler EventHandler) {
	p.handlers[eventType] = handler
}

// ProcessBatch processes a batch of pending domain events.
func (p *Processor) ProcessBatch(ctx context.Context, batchSize int) (int, error) {
	// Fetch pending events that are available for processing.
	rows, err := p.db.Pool.Query(ctx, `
		SELECT "id", "type", "aggregateType", "aggregateId", "actorId", "payload",
		       "status", "attempts", "availableAt", "lastError", "createdAt", "processedAt"
		FROM "DomainEvent"
		WHERE "status" = 'PENDING' AND "availableAt" <= $1
		ORDER BY "availableAt" ASC, "createdAt" ASC
		LIMIT $2
		FOR UPDATE SKIP LOCKED`,
		p.now(), batchSize,
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var events []DomainEventRow
	for rows.Next() {
		var e DomainEventRow
		var actorID *string
		var lastError *string
		var processedAt *time.Time

		err := rows.Scan(
			&e.ID, &e.Type, &e.AggregateType, &e.AggregateID, &actorID, &e.Payload,
			&e.Status, &e.Attempts, &e.AvailableAt, &lastError, &e.CreatedAt, &processedAt,
		)
		if err != nil {
			return len(events), err
		}
		e.ActorID = actorID
		e.LastError = lastError
		e.ProcessedAt = processedAt
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return len(events), err
	}

	if len(events) == 0 {
		return 0, nil
	}

	processed := 0
	for _, e := range events {
		if err := p.processEvent(ctx, e); err != nil {
			p.logger.Error("failed to process domain event", "eventId", e.ID, "type", e.Type, "error", err)
			// Mark as failed, increment attempts
			p.markFailed(ctx, e.ID, err.Error())
		} else {
			p.markDone(ctx, e.ID)
			processed++
		}
	}

	return processed, nil
}

// processEvent processes a single domain event.
func (p *Processor) processEvent(ctx context.Context, event DomainEventRow) error {
	handler, ok := p.handlers[event.Type]
	if !ok {
		p.logger.Warn("no handler for domain event type", "type", event.Type)
		return nil // Don't fail - just skip unknown types
	}
	return handler(ctx, event)
}

// markDone marks an event as processed.
func (p *Processor) markDone(ctx context.Context, eventID string) error {
	_, err := p.db.Pool.Exec(ctx, `
		UPDATE "DomainEvent"
		SET "status" = 'DONE', "processedAt" = $2
		WHERE "id" = $1`,
		eventID, p.now(),
	)
	return err
}

// markFailed marks an event as failed and increments attempts.
func (p *Processor) markFailed(ctx context.Context, eventID, errorMsg string) error {
	_, err := p.db.Pool.Exec(ctx, `
		UPDATE "DomainEvent"
		SET "status" = 'FAILED', "attempts" = "attempts" + 1, "lastError" = $2
		WHERE "id" = $1`,
		eventID, errorMsg,
	)
	return err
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
		"id":              payload.MessageID,
		"conversationId":  payload.ConversationID,
		"isDeleted":       true,
		"deletedAt":       p.now(),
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
		"id":               m.ID,
		"conversationId":   m.ConversationID,
		"senderId":         m.SenderID,
		"clientMessageId":  m.ClientMessageID,
		"body":             body,
		"deletedAt":        m.DeletedAt,
		"isDeleted":        deleted,
		"createdAt":        m.CreatedAt,
		"updatedAt":        m.UpdatedAt,
	}
}

// SetClock sets a custom clock function for testing.
func (p *Processor) SetClock(now func() time.Time) {
	p.now = now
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