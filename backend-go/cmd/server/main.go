package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpserver"
	"campus-hive/backend-go/internal/logging"
	"campus-hive/backend-go/internal/media"
	"campus-hive/backend-go/internal/migrations"
	"campus-hive/backend-go/internal/outbox"
	"campus-hive/backend-go/internal/push"
	"campus-hive/backend-go/internal/ratelimit"
	"campus-hive/backend-go/internal/realtime"
	"campus-hive/backend-go/internal/redisx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := logging.New(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx = logging.WithLogger(ctx, logger)

	rootCtx, cancelRoot := context.WithCancel(ctx)
	defer cancelRoot()

	if cfg.AutoMigrate {
		version, err := migrations.Up(rootCtx, cfg.DatabaseURL)
		if err != nil {
			return fmt.Errorf("auto-migrate: %w", err)
		}
		logger.Info("migrations applied", "version", version)
	}

	db, err := database.Open(rootCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	redisClient, err := redisx.New(rootCtx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := redisClient.Close(); closeErr != nil {
			logger.Warn("redis close failed", "error", closeErr.Error())
		}
	}()

	limiter := ratelimit.New(redisClient.Redis(), logger)

	mediaStorage, err := media.NewStorage(cfg.Media)
	if err != nil {
		return fmt.Errorf("init media storage: %w", err)
	}
	mediaProcessor := media.NewProcessor(db, mediaStorage, cfg.Media, logger)

	// Create token service for JWT verification
	tokenService := auth.NewTokenService(cfg.JWT)

	// Create realtime (Socket.IO) server
	realtimeServer := realtime.NewServerWithDisconnectBus(
		cfg, tokenService, logger, db, realtime.NewRedisDisconnectBus(redisClient.Redis()),
	)

	// Share Web Push delivery with the notification outbox processor.
	pushService := push.NewService(db, cfg.WebPush, logger)
	outboxProcessor := outbox.NewProcessor(db, realtimeServer, logger, pushService)

	server := httpserver.New(httpserver.Options{
		Config:         cfg,
		Logger:         logger,
		DB:             db,
		Redis:          redisClient,
		Limiter:        limiter,
		RegisterRoutes: registerRoutes,
		Realtime:       realtimeServer,
		MediaStorage:   mediaStorage,
	})

	// Start realtime server background goroutine
	go realtimeServer.Start(rootCtx)
	if err := realtimeServer.WaitReady(rootCtx); err != nil {
		return fmt.Errorf("start realtime disconnect subscriber: %w", err)
	}

	// Start outbox processor background goroutine
	pollInterval := time.Duration(cfg.OutboxPollInterval) * time.Millisecond
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}
	go outboxProcessor.Run(rootCtx, pollInterval, 100)
	go mediaProcessor.Run(rootCtx, time.Second)

	return server.Run(rootCtx)
}
