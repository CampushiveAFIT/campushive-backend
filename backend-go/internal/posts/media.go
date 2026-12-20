package posts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/media"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Media attachment limits: metadata only, no upload handling.
const (
	maxMediaPerPost = 9
	maxMediaURLLen  = 2048
)

// Media kinds accepted on PostMedia.type.
const (
	MediaTypeImage = "IMAGE"
	MediaTypeVideo = "VIDEO"
)

// MediaAttachmentView is the public projection of a PostMedia row.
type MediaAttachmentView struct {
	ID        string  `json:"id"`
	URL       string  `json:"url"`
	Type      string  `json:"type"`
	SortOrder int     `json:"sortOrder"`
	Width     *int    `json:"width"`
	Height    *int    `json:"height"`
	MediaID   *string `json:"mediaId,omitempty"`
}

// MediaInput is one attachment supplied by the client. New clients send a
// mediaId from the upload flow; legacy clients may still send an HTTPS URL.
type MediaInput struct {
	MediaID *string `json:"mediaId,omitempty"`
	URL     string  `json:"url,omitempty"`
	Type    string  `json:"type,omitempty"`
	Width   *int    `json:"width,omitempty"`
	Height  *int    `json:"height,omitempty"`
}

type MediaURLConfig struct {
	BaseURL       string
	SigningSecret string
}

func ParseMediaInput(raw json.RawMessage) ([]MediaInput, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []MediaInput
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("media must be an array of {mediaId, url, type?}")
	}
	return items, nil
}

func ValidateMediaInputs(items []MediaInput) []string {
	var msgs []string
	if len(items) == 0 {
		return msgs
	}
	if len(items) > maxMediaPerPost {
		msgs = append(msgs, fmt.Sprintf("media must have at most %d attachments.", maxMediaPerPost))
	}
	seenMediaIDs := make(map[string]struct{}, len(items))
	for i, m := range items {
		prefix := fmt.Sprintf("media[%d]", i)
		hasMediaID := m.MediaID != nil
		mediaID := ""
		if hasMediaID {
			mediaID = strings.TrimSpace(*m.MediaID)
			if mediaID == "" {
				msgs = append(msgs, prefix+".mediaId must not be empty.")
			} else if _, err := uuid.Parse(mediaID); err != nil {
				msgs = append(msgs, prefix+".mediaId must be a UUID.")
			} else if _, duplicate := seenMediaIDs[mediaID]; duplicate {
				msgs = append(msgs, prefix+".mediaId must not be duplicated.")
			} else {
				seenMediaIDs[mediaID] = struct{}{}
			}
			if strings.TrimSpace(m.URL) != "" {
				msgs = append(msgs, prefix+".url must not be provided with mediaId.")
			}
			switch strings.ToUpper(strings.TrimSpace(m.Type)) {
			case "", MediaTypeImage, MediaTypeVideo:
			default:
				msgs = append(msgs, prefix+".type must be IMAGE or VIDEO.")
			}
			continue
		}
		u := strings.TrimSpace(m.URL)
		if u == "" {
			msgs = append(msgs, prefix+".url must not be empty.")
			continue
		}
		if len(u) > maxMediaURLLen {
			msgs = append(msgs, prefix+".url must be shorter than or equal to 2048 characters.")
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			msgs = append(msgs, prefix+".url must be a valid URL address.")
			continue
		}
		if !strings.EqualFold(parsed.Scheme, "https") {
			msgs = append(msgs, prefix+".url must use https.")
			continue
		}
		if parsed.User != nil {
			msgs = append(msgs, prefix+".url must not contain credentials.")
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(m.Type)) {
		case "", MediaTypeImage, MediaTypeVideo:
		default:
			msgs = append(msgs, prefix+".type must be IMAGE or VIDEO.")
		}
		if m.Width != nil && (*m.Width < 0 || *m.Width > 100000) {
			msgs = append(msgs, prefix+".width must be between 0 and 100000.")
		}
		if m.Height != nil && (*m.Height < 0 || *m.Height > 100000) {
			msgs = append(msgs, prefix+".height must be between 0 and 100000.")
		}
	}
	return msgs
}

func NormalizeMedia(items []MediaInput) []MediaInput {
	out := make([]MediaInput, 0, len(items))
	for _, m := range items {
		typ := strings.ToUpper(strings.TrimSpace(m.Type))
		var mediaID *string
		if m.MediaID != nil {
			trimmed := strings.TrimSpace(*m.MediaID)
			mediaID = &trimmed
		} else if typ == "" {
			typ = MediaTypeImage
		}
		out = append(out, MediaInput{
			MediaID: mediaID,
			URL:     strings.TrimSpace(m.URL),
			Type:    typ,
			Width:   m.Width,
			Height:  m.Height,
		})
	}
	return out
}

type resolvedMediaRow struct {
	URL     string
	Type    string
	Width   *int
	Height  *int
	MediaID *string
}

func (s *Service) syncPostMedia(ctx context.Context, tx pgx.Tx, postID, authorID string, items []MediaInput) error {
	oldRows, err := tx.Query(ctx, `
		SELECT "mediaId" FROM "PostMedia"
		WHERE "postId" = $1 AND "mediaId" IS NOT NULL
		FOR UPDATE`, postID)
	if err != nil {
		return fmt.Errorf("load existing post media: %w", err)
	}
	var oldMediaIDs []string
	for oldRows.Next() {
		var id string
		if err := oldRows.Scan(&id); err != nil {
			oldRows.Close()
			return fmt.Errorf("scan existing post media: %w", err)
		}
		oldMediaIDs = append(oldMediaIDs, id)
	}
	oldRows.Close()
	if err := oldRows.Err(); err != nil {
		return fmt.Errorf("iterate existing post media: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM "PostMedia" WHERE "postId" = $1`, postID); err != nil {
		return fmt.Errorf("clear post media: %w", err)
	}

	resolved := make([]resolvedMediaRow, 0, len(items))
	newMediaIDs := make(map[string]struct{}, len(items))
	for i, m := range items {
		row := resolvedMediaRow{MediaID: m.MediaID, URL: m.URL, Type: m.Type, Width: m.Width, Height: m.Height}
		if m.MediaID != nil {
			mediaID := strings.TrimSpace(*m.MediaID)
			row.MediaID = &mediaID
			if _, duplicate := newMediaIDs[mediaID]; duplicate {
				return httpx.ValidationMessage(fmt.Sprintf("media[%d].mediaId must not be duplicated.", i))
			}
			var ownerID, purpose, status string
			var outputKey, contentType *string
			var assetWidth, assetHeight *int
			var assetUUID string
			err := tx.QueryRow(ctx, `
				SELECT a."id", a."ownerId", a."purpose", a."status", a."outputKey", a."contentType", a."width", a."height"
				FROM "MediaAsset" a
				WHERE a."id" = $1 AND a."purgedAt" IS NULL
				FOR UPDATE`, mediaID).Scan(&assetUUID, &ownerID, &purpose, &status, &outputKey, &contentType, &assetWidth, &assetHeight)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found.")
			}
			if err != nil {
				return fmt.Errorf("load post media %d: %w", i, err)
			}
			if ownerID != authorID {
				return httpx.Forbidden("You do not have permission to use this media.")
			}
			if status != "READY" || outputKey == nil {
				return httpx.ValidationMessage(fmt.Sprintf("media[%d].mediaId must reference a READY media upload.", i))
			}
			assetType := MediaTypeImage
			if purpose == media.PurposePostVideo {
				assetType = MediaTypeVideo
			} else if purpose != media.PurposePostImage {
				return httpx.ValidationMessage(fmt.Sprintf("media[%d].mediaId cannot be attached to a post.", i))
			}
			if row.Type == "" {
				row.Type = assetType
			}
			if row.Type != assetType {
				return httpx.ValidationMessage(fmt.Sprintf("media[%d].type does not match the uploaded media.", i))
			}
			var attachedElsewhere bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS(SELECT 1 FROM "PostMedia" WHERE "mediaId" = $1 AND "postId" <> $2)`,
				mediaID, postID).Scan(&attachedElsewhere); err != nil {
				return fmt.Errorf("check media usage: %w", err)
			}
			if attachedElsewhere {
				return httpx.NewError(http.StatusConflict, httpx.CodeConflict, "Media is already attached to another post.")
			}
			row.URL = s.mediaURL(*outputKey)
			row.Width = assetWidth
			row.Height = assetHeight
			newMediaIDs[mediaID] = struct{}{}
			_ = contentType
			_ = assetUUID
		}
		resolved = append(resolved, row)
	}
	for i, m := range resolved {
		if _, err := tx.Exec(ctx, `
			INSERT INTO "PostMedia" ("id","postId","url","type","sortOrder","width","height","mediaId","createdAt")
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW())`,
			uuid.NewString(), postID, m.URL, m.Type, i, m.Width, m.Height, m.MediaID); err != nil {
			return fmt.Errorf("insert media %d: %w", i, err)
		}
	}
	for _, oldID := range oldMediaIDs {
		if _, kept := newMediaIDs[oldID]; kept {
			continue
		}
		if err := media.ScheduleDeleteTx(ctx, tx, oldID, s.now(), s.cleanupRetention); err != nil {
			return err
		}
	}
	return nil
}

func mediaForPosts(ctx context.Context, db *database.DB, postIDs []string, urlConfig MediaURLConfig, privatePosts map[string]bool) (map[string][]MediaAttachmentView, error) {
	out := make(map[string][]MediaAttachmentView, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := db.Pool.Query(ctx, `
		SELECT pm."postId", pm."id", pm."url", pm."type", pm."sortOrder", pm."width", pm."height", pm."mediaId", a."outputKey"
		FROM "PostMedia" pm
		LEFT JOIN "MediaAsset" a ON a."id" = pm."mediaId"
		WHERE pm."postId" = ANY($1)
		ORDER BY pm."postId", pm."sortOrder" ASC, pm."id" ASC`, postIDs)
	if err != nil {
		return nil, fmt.Errorf("load media: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pid, id, url, typ string
		var sortOrder int
		var width, height *int
		var mediaID, outputKey *string
		if err := rows.Scan(&pid, &id, &url, &typ, &sortOrder, &width, &height, &mediaID, &outputKey); err != nil {
			return nil, fmt.Errorf("scan media: %w", err)
		}
		if privatePosts[pid] && mediaID != nil && outputKey != nil && urlConfig.SigningSecret != "" {
			url = media.SignedURL(urlConfig.BaseURL, *outputKey, urlConfig.SigningSecret, time.Now().Add(media.SignedURLTTL))
		}
		out[pid] = append(out[pid], MediaAttachmentView{
			ID:        id,
			URL:       url,
			Type:      typ,
			SortOrder: sortOrder,
			Width:     width,
			Height:    height,
			MediaID:   mediaID,
		})
	}
	return out, rows.Err()
}

func DecorateMedia(ctx context.Context, db *database.DB, items []PostView, configs ...MediaURLConfig) error {
	if len(items) == 0 {
		return nil
	}
	var urlConfig MediaURLConfig
	if len(configs) > 0 {
		urlConfig = configs[0]
	}
	ids := make([]string, 0, len(items))
	privatePosts := make(map[string]bool, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
		privatePosts[it.ID] = it.Visibility != "PUBLIC"
	}
	byPost, err := mediaForPosts(ctx, db, ids, urlConfig, privatePosts)
	if err != nil {
		return err
	}
	for i := range items {
		if m := byPost[items[i].ID]; m != nil {
			items[i].Media = m
		} else {
			items[i].Media = []MediaAttachmentView{}
		}
	}
	return nil
}

func decorateWithTagsAndMedia(ctx context.Context, db *database.DB, vctx ViewerContext, items []PostView, configs ...MediaURLConfig) error {
	if err := DecorateTags(ctx, db, items); err != nil {
		return err
	}
	if err := DecorateMedia(ctx, db, items, configs...); err != nil {
		return err
	}
	return DecorateShares(ctx, db, vctx, items, configs...)
}
