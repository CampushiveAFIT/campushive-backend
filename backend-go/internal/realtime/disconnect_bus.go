package realtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"
)

const userDisconnectChannel = "campus-hive:realtime:user-disconnect:v1"

type DisconnectBus interface {
	PublishUserDisconnect(ctx context.Context, userID string) error
	SubscribeUserDisconnects(ctx context.Context) (<-chan string, error)
}

type redisDisconnectBus struct {
	client redis.UniversalClient
}

func NewRedisDisconnectBus(client redis.UniversalClient) DisconnectBus {
	if client == nil {
		return nil
	}
	return &redisDisconnectBus{client: client}
}

func (b *redisDisconnectBus) PublishUserDisconnect(ctx context.Context, userID string) error {
	if userID == "" {
		return errors.New("user id is required for realtime disconnect")
	}
	if err := b.client.Publish(ctx, userDisconnectChannel, userID).Err(); err != nil {
		return fmt.Errorf("publish realtime user disconnect: %w", err)
	}
	return nil
}

func (b *redisDisconnectBus) SubscribeUserDisconnects(ctx context.Context) (<-chan string, error) {
	pubsub := b.client.Subscribe(ctx, userDisconnectChannel)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, fmt.Errorf("subscribe to realtime user disconnects: %w", err)
	}
	messages := make(chan string)
	go func() {
		defer close(messages)
		defer func() { _ = pubsub.Close() }()
		for message := range pubsub.Channel() {
			select {
			case messages <- message.Payload:
			case <-ctx.Done():
				return
			}
		}
	}()
	return messages, nil
}
