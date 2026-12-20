package routes

import (
	"time"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/communities"
	"campus-hive/backend-go/internal/email"
	"campus-hive/backend-go/internal/events"
	"campus-hive/backend-go/internal/feed"
	"campus-hive/backend-go/internal/graph"
	"campus-hive/backend-go/internal/httpserver"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/media"
	"campus-hive/backend-go/internal/messaging"
	"campus-hive/backend-go/internal/moderation"
	"campus-hive/backend-go/internal/notifications"
	"campus-hive/backend-go/internal/openapi"
	"campus-hive/backend-go/internal/posts"
	"campus-hive/backend-go/internal/push"
	"campus-hive/backend-go/internal/routex"
	"campus-hive/backend-go/internal/search"
	"campus-hive/backend-go/internal/universities"
	"campus-hive/backend-go/internal/users"

	"github.com/go-chi/chi/v5"
)

func Register(api chi.Router, deps httpserver.Dependencies, document *openapi.Document) {
	tokens := auth.NewTokenService(deps.Config.JWT)
	sender := email.NewLoggerSender(deps.Config.Email, deps.Logger)
	authService := auth.NewService(deps.DB, tokens, sender, deps.Config, deps.Logger)
	authHandler := auth.NewHandler(authService, auth.NewLimiter(deps.Limiter, deps.Logger))
	mediaStorage := deps.MediaStorage
	if mediaStorage == nil {
		var storageErr error
		mediaStorage, storageErr = media.NewStorage(deps.Config.Media)
		if storageErr != nil {
			deps.Logger.Error("media storage is not configured", "error", storageErr.Error())
		}
	}
	mediaService := media.NewService(deps.DB, mediaStorage, deps.Config.Media, deps.Logger)
	mediaHandler := media.NewHandler(mediaService, deps.Limiter)
	userHandler := users.NewHandler(users.NewService(deps.DB,
		users.WithMediaPublicBase(mediaService.PublicBaseURL()),
		users.WithMediaCleanupRetention(time.Duration(mediaService.Config().CleanupRetentionSec)*time.Second),
	))
	univHandler := universities.NewHandler(deps.DB)
	commHandler := communities.NewHandler(deps.DB)
	graphHandler := graph.NewHandler(deps.DB)
	postsHandler := posts.NewHandler(deps.DB,
		posts.WithMediaPublicBase(mediaService.PublicBaseURL()),
		posts.WithMediaSigningSecret(mediaService.Config().SigningSecret),
		posts.WithMediaCleanupRetention(time.Duration(mediaService.Config().CleanupRetentionSec)*time.Second),
	)
	pushService := push.NewService(deps.DB, deps.Config.WebPush, deps.Logger)
	pushHandler := push.NewHandler(pushService)
	notifHandler := notifications.NewHandler(deps.DB, deps.Realtime, pushService)
	msgHandler := messaging.NewHandler(deps.DB, deps.Limiter)
	eventsHandler := events.NewHandler(deps.DB)
	feedHandler := feed.NewHandler(deps.DB)
	searchHandler := search.NewHandler(deps.DB, posts.MediaURLConfig{
		BaseURL:       mediaService.PublicBaseURL(),
		SigningSecret: mediaService.Config().SigningSecret,
	})
	var userSocketDisconnector moderation.UserSocketDisconnector
	if candidate, ok := deps.Realtime.(moderation.UserSocketDisconnector); ok {
		userSocketDisconnector = candidate
	}
	moderationHandler := moderation.NewHandler(moderation.NewService(deps.DB, userSocketDisconnector))

	// Every controller below is guarded by JwtAccessGuard in the legacy
	// reference, so each shared prefix is mounted once with its guard.
	guard := identity.Authenticate(auth.NewActiveAccountVerifier(tokens, deps.DB))
	usersAPI := routex.Authed(api, "/users", guard)
	mediaAPI := routex.Authed(api, "/media", guard)
	universitiesAPI := routex.Authed(api, "/universities", guard)
	communitiesAPI := routex.Authed(api, "/communities", guard)
	postsAPI := routex.Authed(api, "/posts", guard)
	commentsAPI := routex.Authed(api, "/comments", guard)
	eventsAPI := routex.Authed(api, "/events", guard)
	ticketsAPI := routex.Authed(api, "/tickets", guard)
	notificationsAPI := routex.Authed(api, "/notifications", guard)
	pushAPI := routex.Authed(api, "/push", guard)
	conversationsAPI := routex.Authed(api, "/conversations", guard)
	messagesAPI := routex.Authed(api, "/messages", guard)
	feedAPI := routex.Authed(api, "/feed", guard)
	searchAPI := routex.Authed(api, "/search", guard)
	hashtagsAPI := routex.Authed(api, "/hashtags", guard)
	reportsAPI := routex.Authed(api, "/reports", guard)
	moderationAPI := routex.Authed(api, "/moderation", guard, moderation.RequireCurrentModerator(deps.DB))

	authHandler.Register(api, tokens)
	userHandler.Register(usersAPI)
	mediaHandler.RegisterAvatar(usersAPI)
	mediaHandler.RegisterMedia(mediaAPI)
	mediaHandler.RegisterPublic(api, mediaStorage)
	univHandler.Register(universitiesAPI, usersAPI)
	commHandler.Register(communitiesAPI)
	graphHandler.Register(usersAPI)
	postsHandler.Register(postsAPI, commentsAPI, usersAPI, universitiesAPI, communitiesAPI, hashtagsAPI)
	notifHandler.Register(notificationsAPI, usersAPI)
	pushHandler.Register(pushAPI)
	msgHandler.Register(conversationsAPI, messagesAPI)
	eventsHandler.Register(eventsAPI, ticketsAPI, usersAPI, universitiesAPI, communitiesAPI)
	feedHandler.Register(feedAPI)
	searchHandler.Register(searchAPI)
	moderationHandler.Register(reportsAPI, moderationAPI)

	documentAuthPaths(document)
	documentUserPaths(document)
	documentUniversityPaths(document)
	documentModerationPaths(document)
	documentMediaPaths(document)
}
