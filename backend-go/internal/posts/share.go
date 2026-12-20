package posts

import (
	"context"
	"errors"
	"fmt"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SharePostRequest is the caption attached to a share.
type SharePostRequest struct {
	Content string `json:"content"`
}

// Share creates a share of an existing post. A share is a post of its own:
// university-scoped (UNIVERSITY visibility) in the original's university,
// carrying only a caption, and referencing the original via sharedPostId.
// Shares of shares are rejected; visibility of the original is enforced by
// gate(). The original's shareCount is incremented in the same transaction.
func (s *Service) Share(ctx context.Context, viewerID, postID string, req SharePostRequest) (PostView, error) {
	p, vctx, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	if p.SharedPostID != nil {
		return PostView{}, httpx.ValidationMessage("Shares cannot be shared again.")
	}
	var status string
	err = s.db.Pool.QueryRow(ctx,
		`SELECT "status" FROM "UniversityMembership" WHERE "userId" = $1 AND "universityId" = $2`,
		viewerID, p.UniversityID).Scan(&status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return PostView{}, httpx.Forbidden("Join the university before sharing this post.")
	case err != nil:
		return PostView{}, fmt.Errorf("share membership: %w", err)
	case status != "ACTIVE":
		return PostView{}, httpx.Forbidden("Join the university before sharing this post.")
	}

	shareID := uuid.NewString()
	now := s.now()
	if err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO "Post" ("id","authorId","universityId","content","visibility","sharedPostId","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,'UNIVERSITY',$5,$6,$6)`,
			shareID, viewerID, p.UniversityID, req.Content, postID, now); err != nil {
			return fmt.Errorf("insert share: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE "Post" SET "shareCount" = "shareCount" + 1 WHERE "id" = $1`, postID); err != nil {
			return fmt.Errorf("increment share count: %w", err)
		}
		return insertPostDomainEvent(ctx, tx, "post.created", shareID, viewerID,
			map[string]string{"postId": shareID}, now)
	}); err != nil {
		return PostView{}, err
	}

	created, err := s.loadPostRow(ctx, shareID)
	if err != nil {
		return PostView{}, err
	}
	views := []PostView{toPostView(created, false, false, vctx)}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, views, s.mediaURLConfig()); err != nil {
		return PostView{}, err
	}
	return views[0], nil
}

// sharedPostViewOf renders the depth-1 nested original. Event and
// viewer-scoped flags are intentionally omitted.
func sharedPostViewOf(p postRow) *SharedPostView {
	return &SharedPostView{
		ID:           p.ID,
		AuthorID:     p.AuthorID,
		Author:       PostAuthor{ID: p.AuthorID, DisplayName: p.AuthorDisplayName, AvatarURL: p.AuthorAvatarURL},
		UniversityID: p.UniversityID,
		CommunityID:  p.CommunityID,
		Content:      p.Content,
		Visibility:   p.Visibility,
		LikeCount:    p.LikeCount,
		CommentCount: p.CommentCount,
		Hashtags:     []string{},
		Media:        []MediaAttachmentView{},
		DeletedAt:    p.DeletedAt,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
}

// DecorateShares sets ShareCount/SharedPostID on every item and hydrates
// SharedPost for items that share an original the viewer may view. The nested
// original is rendered only when it is not deleted and CanViewPost passes;
// otherwise SharedPost stays null while the share itself remains visible.
func DecorateShares(ctx context.Context, db *database.DB, vctx ViewerContext, items []PostView, configs ...MediaURLConfig) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	meta := make(map[string]struct {
		SharedPostID *string
		ShareCount   int
	}, len(ids))
	rows, err := db.Pool.Query(ctx,
		`SELECT "id","sharedPostId","shareCount" FROM "Post" WHERE "id" = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("load share metadata: %w", err)
	}
	for rows.Next() {
		var id string
		var spid *string
		var count int
		if err := rows.Scan(&id, &spid, &count); err != nil {
			rows.Close()
			return fmt.Errorf("scan share metadata: %w", err)
		}
		meta[id] = struct {
			SharedPostID *string
			ShareCount   int
		}{spid, count}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate share metadata: %w", err)
	}

	origIDs := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for i := range items {
		m := meta[items[i].ID]
		items[i].ShareCount = m.ShareCount
		items[i].SharedPostID = m.SharedPostID
		items[i].SharedPost = nil
		if m.SharedPostID == nil {
			continue
		}
		if _, dup := seen[*m.SharedPostID]; !dup {
			seen[*m.SharedPostID] = struct{}{}
			origIDs = append(origIDs, *m.SharedPostID)
		}
	}
	if len(origIDs) == 0 {
		return nil
	}

	origRows, err := db.Pool.Query(ctx,
		`SELECT `+postColumns+postJoins+` WHERE p."id" = ANY($1)`, origIDs)
	if err != nil {
		return fmt.Errorf("load shared originals: %w", err)
	}
	defer origRows.Close()
	originals := make(map[string]postRow, len(origIDs))
	for origRows.Next() {
		p, err := scanPostRow(origRows)
		if err != nil {
			return fmt.Errorf("scan shared original: %w", err)
		}
		originals[p.ID] = p
	}
	if err := origRows.Err(); err != nil {
		return fmt.Errorf("iterate shared originals: %w", err)
	}

	for i := range items {
		spid := items[i].SharedPostID
		if spid == nil {
			continue
		}
		orig, ok := originals[*spid]
		if !ok || orig.DeletedAt != nil {
			continue
		}
		if !CanViewPost(vctx, PostAccess{
			AuthorID: orig.AuthorID, UniversityID: orig.UniversityID,
			CommunityID: orig.CommunityID, Visibility: orig.Visibility, DeletedAt: orig.DeletedAt,
		}) {
			continue
		}
		shared := sharedPostViewOf(orig)
		hashes, err := hashtagsForPosts(ctx, db, []string{orig.ID})
		if err != nil {
			return err
		}
		shared.Hashtags = hashes[orig.ID]
		if shared.Hashtags == nil {
			shared.Hashtags = []string{}
		}
		mediaView := []PostView{{ID: orig.ID}}
		if err := DecorateMedia(ctx, db, mediaView, configs...); err != nil {
			return err
		}
		shared.Media = mediaView[0].Media
		items[i].SharedPost = shared
	}
	return nil
}
