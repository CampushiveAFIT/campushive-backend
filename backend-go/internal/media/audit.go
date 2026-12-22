package media

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"campus-hive/backend-go/internal/database"

	"github.com/google/uuid"
)

func writeMediaAudit(ctx context.Context, db *database.DB, actorID, action, mediaID string, metadata map[string]any, logger *slog.Logger) {
	if db == nil {
		return
	}
	payload := []byte("{}")
	if metadata != nil {
		if encoded, err := json.Marshal(metadata); err == nil {
			payload = encoded
		}
	}
	if _, err := db.Pool.Exec(ctx, `
		INSERT INTO "AuditLog" ("id","actorId","action","targetType","targetId","metadata","createdAt")
		VALUES ($1,$2,$3,'MEDIA',$4,$5::jsonb,$6)`,
		uuid.NewString(), actorID, action, mediaID, payload, time.Now().UTC()); err != nil && logger != nil {
		logger.Warn("media audit write failed", "action", action, "mediaId", mediaID, "error", err.Error())
	}
}
