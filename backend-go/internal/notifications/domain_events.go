package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// DomainEvent is the notification-relevant projection of an outbox event.
type DomainEvent struct {
	ID      string
	Type    string
	ActorID *string
	Payload json.RawMessage
}

type eventPayload map[string]any

func (p eventPayload) string(key string) (string, error) {
	v, ok := p[key].(string)
	if !ok || strings.TrimSpace(v) == "" {
		return "", fmt.Errorf("domain event payload %q must be a non-empty string", key)
	}
	return strings.TrimSpace(v), nil
}

// HandleDomainEvent resolves recipients, applies notification preferences, and
// persists notification plus delivery intents atomically. Dedupe keys make it
// safe to retry when the worker dies after this transaction commits.
func (s *Service) HandleDomainEvent(ctx context.Context, event DomainEvent) error {
	var payload eventPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		return fmt.Errorf("decode %s payload: %w", event.Type, err)
	}
	switch event.Type {
	case "post.created":
		// This event is intentionally not a user notification. Social feed and
		// discovery consumers own its downstream effects.
		return nil
	case "post.liked":
		return s.onPostLiked(ctx, event, payload)
	case "post.commented":
		return s.onPostCommented(ctx, event, payload)
	case "user.followed":
		return s.onUserFollowed(ctx, event, payload)
	case "event.cancelled":
		return s.onEventCancelled(ctx, event, payload)
	case "user.mentioned":
		return s.onUserMentioned(ctx, event, payload)
	default:
		return fmt.Errorf("unsupported notification event type %q", event.Type)
	}
}

func (s *Service) onUserMentioned(ctx context.Context, event DomainEvent, p eventPayload) error {
	postID, err := p.string("postId")
	if err != nil {
		return err
	}
	recipient, err := p.string("userId")
	if err != nil {
		return err
	}
	if event.ActorID != nil && recipient == *event.ActorID {
		return nil
	}
	var exists bool
	var deletedAt *string
	err = s.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "PostMention" WHERE "postId"=$1 AND "userId"=$2), "deletedAt"::text FROM "Post" WHERE "id"=$1`, postID, recipient).Scan(&exists, &deletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("verify post mention: %w", err)
	}
	if !exists || deletedAt != nil {
		return nil
	}
	actorID, actorName, err := s.actorName(ctx, event.ActorID)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"postId": postID, "userId": recipient})
	_, err = s.Create(ctx, CreateInput{RecipientID: recipient, ActorID: actorID, Type: "MENTION", Title: actorName + " mentioned you in a post", Data: data, DedupeKey: "mention:" + postID + ":" + recipient})
	return err
}

func (s *Service) onPostLiked(ctx context.Context, event DomainEvent, p eventPayload) error {
	postID, err := p.string("postId")
	if err != nil {
		return err
	}
	likeID, err := p.string("likeId")
	if err != nil {
		return err
	}
	var recipient string
	var deletedAt *string
	err = s.db.Pool.QueryRow(ctx, `SELECT "authorId", "deletedAt"::text FROM "Post" WHERE "id" = $1`, postID).Scan(&recipient, &deletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("load liked post: %w", err)
	}
	if deletedAt != nil || (event.ActorID != nil && recipient == *event.ActorID) {
		return nil
	}
	enabled, err := s.preference(ctx, recipient, "likesEnabled")
	if err != nil || !enabled {
		return err
	}
	actorID, actorName, err := s.actorName(ctx, event.ActorID)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"postId": postID})
	_, err = s.Create(ctx, CreateInput{RecipientID: recipient, ActorID: actorID, Type: "LIKE", Title: actorName + " liked your post", Data: data, DedupeKey: "like:" + likeID})
	return err
}

func (s *Service) onPostCommented(ctx context.Context, event DomainEvent, p eventPayload) error {
	postID, err := p.string("postId")
	if err != nil {
		return err
	}
	commentID, err := p.string("commentId")
	if err != nil {
		return err
	}
	var recipient string
	var postDeleted, commentDeleted *string
	var content string
	err = s.db.Pool.QueryRow(ctx, `
		SELECT p."authorId", p."deletedAt"::text, c."content", c."deletedAt"::text
		FROM "Post" p JOIN "Comment" c ON c."postId" = p."id"
		WHERE p."id" = $1 AND c."id" = $2`, postID, commentID).Scan(&recipient, &postDeleted, &content, &commentDeleted)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("load commented post and comment: %w", err)
	}
	if postDeleted != nil || commentDeleted != nil || (event.ActorID != nil && recipient == *event.ActorID) {
		return nil
	}
	enabled, err := s.preference(ctx, recipient, "commentsEnabled")
	if err != nil || !enabled {
		return err
	}
	actorID, actorName, err := s.actorName(ctx, event.ActorID)
	if err != nil {
		return err
	}
	contentRunes := []rune(content)
	if len(contentRunes) > 140 {
		content = string(contentRunes[:140]) + "…"
	}
	data, _ := json.Marshal(map[string]string{"postId": postID, "commentId": commentID})
	body := content
	_, err = s.Create(ctx, CreateInput{RecipientID: recipient, ActorID: actorID, Type: "COMMENT", Title: actorName + " commented on your post", Body: &body, Data: data, DedupeKey: "comment:" + commentID})
	return err
}

func (s *Service) onUserFollowed(ctx context.Context, event DomainEvent, p eventPayload) error {
	followerID, err := p.string("followerId")
	if err != nil {
		return err
	}
	followingID, err := p.string("followingId")
	if err != nil {
		return err
	}
	followID, err := p.string("followId")
	if err != nil {
		return err
	}
	enabled, err := s.preference(ctx, followingID, "followsEnabled")
	if err != nil || !enabled {
		return err
	}
	var exists bool
	if err := s.db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM "Follow" WHERE "id" = $1 AND "followerId" = $2 AND "followingId" = $3)`, followID, followerID, followingID).Scan(&exists); err != nil {
		return fmt.Errorf("check active follow: %w", err)
	}
	if !exists {
		return nil
	}
	actorID, actorName, err := s.actorName(ctx, &followerID)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"userId": followerID})
	_, err = s.Create(ctx, CreateInput{RecipientID: followingID, ActorID: actorID, Type: "FOLLOW", Title: actorName + " started following you", Data: data, DedupeKey: "follow:" + followID})
	return err
}

func (s *Service) onEventCancelled(ctx context.Context, event DomainEvent, p eventPayload) error {
	eventID, err := p.string("eventId")
	if err != nil {
		return err
	}
	title, err := p.string("title")
	if err != nil {
		return err
	}
	var status string
	if err := s.db.Pool.QueryRow(ctx, `SELECT "status"::text FROM "Event" WHERE "id" = $1`, eventID).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("load cancelled event: %w", err)
	}
	if status != "CANCELLED" {
		return nil
	}
	rows, err := s.db.Pool.Query(ctx, `SELECT "userId" FROM "Ticket" WHERE "eventId" = $1 AND "status" = 'ACTIVE'`, eventID)
	if err != nil {
		return fmt.Errorf("list event ticket holders: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var recipient string
		if err := rows.Scan(&recipient); err != nil {
			return err
		}
		enabled, err := s.preference(ctx, recipient, "eventUpdatesEnabled")
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		body := "An event you registered for was cancelled by the organizer."
		data, _ := json.Marshal(map[string]string{"eventId": eventID})
		_, err = s.Create(ctx, CreateInput{RecipientID: recipient, Type: "EVENT_CANCELLED", Title: "Event cancelled: " + title, Body: &body, Data: data, DedupeKey: "event-cancelled:" + eventID + ":" + recipient})
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Service) preference(ctx context.Context, userID, column string) (bool, error) {
	// column is selected from the fixed internal preference keys above.
	var enabled bool
	err := s.db.Pool.QueryRow(ctx, `SELECT "`+column+`" FROM "NotificationPreference" WHERE "userId" = $1`, userID).Scan(&enabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return true, nil
		}
		return false, fmt.Errorf("load notification preference: %w", err)
	}
	return enabled, nil
}

func (s *Service) actorName(ctx context.Context, actorID *string) (*string, string, error) {
	if actorID == nil {
		return nil, "Someone", nil
	}
	var displayName, email *string
	err := s.db.Pool.QueryRow(ctx, `SELECT "displayName", "email" FROM "User" WHERE "id" = $1`, *actorID).Scan(&displayName, &email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "Someone", nil
		}
		return nil, "", fmt.Errorf("load notification actor: %w", err)
	}
	if displayName != nil && strings.TrimSpace(*displayName) != "" {
		return actorID, *displayName, nil
	}
	if email != nil && *email != "" {
		return actorID, *email, nil
	}
	return actorID, "Someone", nil
}
