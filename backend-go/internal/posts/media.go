package posts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"campus-hive/backend-go/internal/database"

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
	ID        string `json:"id"`
	URL       string `json:"url"`
	Type      string `json:"type"`
	SortOrder int    `json:"sortOrder"`
	Width     *int   `json:"width"`
	Height    *int   `json:"height"`
}

// MediaInput is one attachment supplied by the client (already hosted URL).
type MediaInput struct {
	URL    string `json:"url"`
	Type   string `json:"type"`
	Width  *int   `json:"width"`
	Height *int   `json:"height"`
}

// ParseMediaInput decodes a media array from a raw JSON property.
// nil raw → nil (absent). Empty array → empty non-nil slice.
// Invalid JSON → error for the handler to map to 400.
func ParseMediaInput(raw json.RawMessage) ([]MediaInput, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []MediaInput
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("media must be an array of {url, type?}")
	}
	return items, nil
}

// ValidateMediaInputs enforces HTTPS-only URLs, known types, and count/size caps.
// Returns a list of human-readable error messages (empty when valid).
func ValidateMediaInputs(items []MediaInput) []string {
	var msgs []string
	if len(items) == 0 {
		return msgs
	}
	if len(items) > maxMediaPerPost {
		msgs = append(msgs, fmt.Sprintf("media must have at most %d attachments.", maxMediaPerPost))
	}
	for i, m := range items {
		prefix := fmt.Sprintf("media[%d]", i)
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

// NormalizeMedia returns cleaned inputs ready for persistence.
func NormalizeMedia(items []MediaInput) []MediaInput {
	out := make([]MediaInput, 0, len(items))
	for _, m := range items {
		typ := strings.ToUpper(strings.TrimSpace(m.Type))
		if typ == "" {
			typ = MediaTypeImage
		}
		out = append(out, MediaInput{
			URL:    strings.TrimSpace(m.URL),
			Type:   typ,
			Width:  m.Width,
			Height: m.Height,
		})
	}
	return out
}

// syncPostMedia replaces the post's media rows. Pass nil/empty to clear.
func (s *Service) syncPostMedia(ctx context.Context, tx pgx.Tx, postID string, items []MediaInput) error {
	if _, err := tx.Exec(ctx,
		`DELETE FROM "PostMedia" WHERE "postId" = $1`, postID); err != nil {
		return fmt.Errorf("clear post media: %w", err)
	}
	for i, m := range items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO "PostMedia" ("id","postId","url","type","sortOrder","width","height","createdAt")
			VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())`,
			uuid.NewString(), postID, m.URL, m.Type, i, m.Width, m.Height); err != nil {
			return fmt.Errorf("insert media %d: %w", i, err)
		}
	}
	return nil
}

// mediaForPosts batch-loads attachments for a page of posts, ordered by sortOrder.
func mediaForPosts(ctx context.Context, db *database.DB, postIDs []string) (map[string][]MediaAttachmentView, error) {
	out := make(map[string][]MediaAttachmentView, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := db.Pool.Query(ctx, `
		SELECT pm."postId", pm."id", pm."url", pm."type", pm."sortOrder", pm."width", pm."height"
		FROM "PostMedia" pm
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
		if err := rows.Scan(&pid, &id, &url, &typ, &sortOrder, &width, &height); err != nil {
			return nil, fmt.Errorf("scan media: %w", err)
		}
		out[pid] = append(out[pid], MediaAttachmentView{
			ID:        id,
			URL:       url,
			Type:      typ,
			SortOrder: sortOrder,
			Width:     width,
			Height:    height,
		})
	}
	return out, rows.Err()
}

// DecorateMedia sets Media on each PostView (batch-loaded; empty slice when none).
func DecorateMedia(ctx context.Context, db *database.DB, items []PostView) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	byPost, err := mediaForPosts(ctx, db, ids)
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

// decorateWithTagsAndMedia runs both batch loaders.
func decorateWithTagsAndMedia(ctx context.Context, db *database.DB, items []PostView) error {
	if err := DecorateTags(ctx, db, items); err != nil {
		return err
	}
	return DecorateMedia(ctx, db, items)
}
