package posts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/media"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func postMentionIDs(ctx context.Context, tx pgx.Tx, postID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT "userId" FROM "PostMention" WHERE "postId" = $1 ORDER BY "userId"`, postID)
	if err != nil {
		return nil, fmt.Errorf("load post mentions: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan post mention: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func insertPostDomainEvent(ctx context.Context, tx pgx.Tx, eventType, postID, actorID string, payload any, now time.Time) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s event payload: %w", eventType, err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","actorId","payload","status","attempts","availableAt","createdAt","updatedAt")
		VALUES ($1,$2,'Post',$3,$4,$5::jsonb,'PENDING',0,$6,$6,$6)`,
		uuid.NewString(), eventType, postID, actorID, data, now)
	if err != nil {
		return fmt.Errorf("insert %s domain event: %w", eventType, err)
	}
	return nil
}

type Option func(*Service)

func WithMediaPublicBase(base string) Option {
	return func(s *Service) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base != "" {
			s.mediaBase = base
		}
	}
}

func WithMediaSigningSecret(secret string) Option {
	return func(s *Service) {
		if strings.TrimSpace(secret) != "" {
			s.mediaSigningSecret = secret
		}
	}
}

func WithMediaCleanupRetention(retention time.Duration) Option {
	return func(s *Service) {
		s.cleanupRetention = retention
	}
}

type Service struct {
	db                 *database.DB
	now                func() time.Time
	mediaBase          string
	mediaSigningSecret string
	cleanupRetention   time.Duration
}

func NewService(db *database.DB, opts ...Option) *Service {
	s := &Service{
		db:                 db,
		now:                time.Now,
		mediaBase:          "http://localhost:3000/api/v1/media-files",
		mediaSigningSecret: media.DevelopmentSigningSecret,
		cleanupRetention:   24 * time.Hour,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *Service) mediaURL(key string) string {
	return strings.TrimRight(s.mediaBase, "/") + "/" + key
}

func (s *Service) mediaURLConfig() MediaURLConfig {
	return MediaURLConfig{BaseURL: s.mediaBase, SigningSecret: s.mediaSigningSecret}
}

// ------------------------------------------------------------------ helpers

func (s *Service) activeUserOrThrow(ctx context.Context, userID string) error {
	var isActive bool
	err := s.db.Pool.QueryRow(ctx, `SELECT "isActive" FROM "User" WHERE "id" = $1`, userID).Scan(&isActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
		}
		return fmt.Errorf("lookup user: %w", err)
	}
	if !isActive {
		return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
	}
	return nil
}

func (s *Service) myActiveMembership(ctx context.Context, userID string) (struct {
	UniversityID     string
	UniversityActive bool
}, error) {
	var m struct {
		UniversityID     string
		UniversityActive bool
	}
	err := s.db.Pool.QueryRow(ctx, `
		SELECT um."universityId", u."isActive"
		FROM "UniversityMembership" um
		JOIN "University" u ON u."id" = um."universityId"
		WHERE um."userId" = $1 AND um."status" = 'ACTIVE'
		ORDER BY um."updatedAt" DESC
		LIMIT 1`, userID).Scan(&m.UniversityID, &m.UniversityActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return m, nil // empty = no membership
		}
		return m, fmt.Errorf("get active membership: %w", err)
	}
	return m, nil
}

// gate enforces the post visibility gate: 404 if missing, deleted, or invisible.
func (s *Service) gate(ctx context.Context, viewerID, postID string) (postRow, ViewerContext, error) {
	row := s.db.Pool.QueryRow(ctx, `
		SELECT `+postColumns+`
		`+postJoins+`
		WHERE p."id" = $1`, postID)
	p, err := scanPostRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return postRow{}, ViewerContext{}, httpx.NotFoundMessage("Post not found.")
		}
		return postRow{}, ViewerContext{}, fmt.Errorf("get post: %w", err)
	}
	if p.DeletedAt != nil {
		return postRow{}, ViewerContext{}, httpx.NotFoundMessage("Post not found.")
	}
	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return postRow{}, ViewerContext{}, err
	}
	access := PostAccess{
		AuthorID: p.AuthorID, UniversityID: p.UniversityID,
		CommunityID: p.CommunityID, Visibility: p.Visibility, DeletedAt: p.DeletedAt,
	}
	if !CanViewPost(vctx, access) {
		return postRow{}, ViewerContext{}, httpx.NotFoundMessage("Post not found.")
	}
	return p, vctx, nil
}

func (s *Service) likedBy(ctx context.Context, viewerID, postID string) (bool, error) {
	var count int
	err := s.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM "Like" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID).Scan(&count)
	return count > 0, err
}

// pagedPosts runs a paginated post list applying the visibility filter.
type CreatePostRequest struct {
	Content     string
	Visibility  string
	CommunityID *string
	EventID     *string
	Media       []MediaInput
}

type UpdatePostRequest struct {
	Content    *string
	Visibility *string
	Media      *[]MediaInput // nil = leave unchanged; non-nil replaces (may be empty)
}

// loadPostRow re-reads a post with its author and gated event summary.
func (s *Service) loadPostRow(ctx context.Context, postID string) (postRow, error) {
	row := s.db.Pool.QueryRow(ctx, `
		SELECT `+postColumns+`
		`+postJoins+`
		WHERE p."id" = $1`, postID)
	p, err := scanPostRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return postRow{}, httpx.NotFoundMessage("Post not found.")
		}
		return postRow{}, fmt.Errorf("get post: %w", err)
	}
	return p, nil
}

// ------------------------------------------------------------------ Create

func (s *Service) Create(ctx context.Context, authorID string, req CreatePostRequest) (PostView, error) {
	membership, err := s.myActiveMembership(ctx, authorID)
	if err != nil {
		return PostView{}, err
	}
	if membership.UniversityID == "" || !membership.UniversityActive {
		return PostView{}, httpx.Forbidden("Join an active university before posting.")
	}

	var communityID *string
	if req.CommunityID != nil {
		var universityID string
		var isActive bool
		switch err := s.db.Pool.QueryRow(ctx,
			`SELECT "universityId","isActive" FROM "Community" WHERE "id" = $1`,
			*req.CommunityID).Scan(&universityID, &isActive); {
		case errors.Is(err, pgx.ErrNoRows):
			return PostView{}, httpx.NotFoundMessage("Community not found.")
		case err != nil:
			return PostView{}, fmt.Errorf("get community: %w", err)
		case !isActive:
			return PostView{}, httpx.NotFoundMessage("Community not found.")
		case universityID != membership.UniversityID:
			return PostView{}, httpx.Forbidden("Communities must belong to your own university.")
		}
		var status string
		switch err := s.db.Pool.QueryRow(ctx,
			`SELECT "status" FROM "CommunityMembership" WHERE "userId" = $1 AND "communityId" = $2`,
			authorID, *req.CommunityID).Scan(&status); {
		case errors.Is(err, pgx.ErrNoRows):
			return PostView{}, httpx.Forbidden("Join the community before posting into it.")
		case err != nil:
			return PostView{}, fmt.Errorf("get community membership: %w", err)
		case status != "ACTIVE":
			return PostView{}, httpx.Forbidden("Join the community before posting into it.")
		}
		communityID = req.CommunityID
	}

	visibility := req.Visibility
	if visibility == "" {
		visibility = "UNIVERSITY"
	}
	if visibility == "COMMUNITY" && communityID == nil {
		return PostView{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError,
			"Community posts require a community.")
	}

	eventID, err := s.resolveEvent(ctx, authorID, membership.UniversityID, req.EventID)
	if err != nil {
		return PostView{}, err
	}

	now := s.now()
	postID := uuid.NewString()
	if err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO "Post" ("id","authorId","universityId","communityId","content","visibility","eventId","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)
			RETURNING "id"`,
			postID, authorID, membership.UniversityID, communityID, req.Content, visibility, eventID, now,
		).Scan(&postID); err != nil {
			return fmt.Errorf("insert post: %w", err)
		}
		if err := s.syncPostTags(ctx, tx, postID, membership.UniversityID, req.Content); err != nil {
			return err
		}
		if err := s.syncPostMedia(ctx, tx, postID, authorID, req.Media); err != nil {
			return err
		}
		if err := insertPostDomainEvent(ctx, tx, "post.created", postID, authorID, map[string]string{"postId": postID}, now); err != nil {
			return err
		}
		mentions, err := postMentionIDs(ctx, tx, postID)
		if err != nil {
			return err
		}
		for _, userID := range mentions {
			payload := map[string]string{"postId": postID, "userId": userID}
			if err := insertPostDomainEvent(ctx, tx, "user.mentioned", postID, authorID, payload, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return PostView{}, err
	}

	created, err := s.loadPostRow(ctx, postID)
	if err != nil {
		return PostView{}, err
	}
	vctx, err := LoadViewerContext(ctx, s.db, authorID)
	if err != nil {
		return PostView{}, err
	}
	views := []PostView{toPostView(created, false, false, vctx)}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, views, s.mediaURLConfig()); err != nil {
		return PostView{}, err
	}
	return views[0], nil
}

// eventRefRow is the slice of an Event row needed to validate a reference.
type eventRefRow struct {
	ID           string
	OrganizerID  string
	UniversityID string
	CommunityID  *string
	Status       string
}

// resolveEvent validates an optional event reference, returning the stored id.
func (s *Service) resolveEvent(ctx context.Context, authorID, universityID string, eventID *string) (*string, error) {
	if eventID == nil {
		return nil, nil
	}
	var e eventRefRow
	switch err := s.db.Pool.QueryRow(ctx, `
		SELECT "id","organizerId","universityId","communityId","status" FROM "Event" WHERE "id" = $1`,
		*eventID).Scan(&e.ID, &e.OrganizerID, &e.UniversityID, &e.CommunityID, &e.Status); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, httpx.NotFoundMessage("Event not found.")
	case err != nil:
		return nil, fmt.Errorf("get event: %w", err)
	}
	if e.Status != "PUBLISHED" {
		return nil, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError,
			"Only published events can be referenced.")
	}
	if e.UniversityID != universityID {
		return nil, httpx.Forbidden("Events must belong to your own university.")
	}
	if e.CommunityID != nil {
		var status string
		switch err := s.db.Pool.QueryRow(ctx,
			`SELECT "status" FROM "CommunityMembership" WHERE "userId" = $1 AND "communityId" = $2`,
			authorID, *e.CommunityID).Scan(&status); {
		case errors.Is(err, pgx.ErrNoRows):
			return nil, httpx.Forbidden("Community events require community membership.")
		case err != nil:
			return nil, fmt.Errorf("get event community membership: %w", err)
		case status != "ACTIVE":
			return nil, httpx.Forbidden("Community events require community membership.")
		}
	}
	var blocked int
	if err := s.db.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM "Block"
		WHERE ("blockerId" = $1 AND "blockedId" = $2) OR ("blockerId" = $2 AND "blockedId" = $1)`,
		authorID, e.OrganizerID).Scan(&blocked); err != nil {
		return nil, fmt.Errorf("check event block: %w", err)
	}
	if blocked > 0 {
		return nil, httpx.Forbidden("You cannot reference this event.")
	}
	return &e.ID, nil
}

// ------------------------------------------------------------------ Detail

func (s *Service) Detail(ctx context.Context, viewerID, postID string) (PostView, error) {
	p, vctx, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	liked, err := s.likedBy(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	bookmarked, err := s.bookmarkedBy(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	views := []PostView{toPostView(p, liked, bookmarked, vctx)}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, views, s.mediaURLConfig()); err != nil {
		return PostView{}, err
	}
	return views[0], nil
}

// ------------------------------------------------------------------ Update

func (s *Service) Update(ctx context.Context, viewerID, postID string, req UpdatePostRequest) (PostView, error) {
	p, vctx, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	if p.AuthorID != viewerID {
		return PostView{}, httpx.Forbidden("Only the author can update this post.")
	}
	sets := make([]string, 0, 2)
	args := []any{postID}
	if req.Content != nil {
		args = append(args, *req.Content)
		sets = append(sets, fmt.Sprintf(`"content" = $%d`, len(args)))
	}
	if req.Visibility != nil {
		if *req.Visibility == "COMMUNITY" && p.CommunityID == nil {
			return PostView{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError,
				"Community posts require a community.")
		}
		args = append(args, *req.Visibility)
		sets = append(sets, fmt.Sprintf(`"visibility" = $%d`, len(args)))
	}
	// Media-only updates still need the write path (no Post column changes).
	if len(sets) == 0 && req.Media == nil {
		liked, err := s.likedBy(ctx, viewerID, postID)
		if err != nil {
			return PostView{}, err
		}
		bookmarked, err := s.bookmarkedBy(ctx, viewerID, postID)
		if err != nil {
			return PostView{}, err
		}
		views := []PostView{toPostView(p, liked, bookmarked, vctx)}
		if err := decorateWithTagsAndMedia(ctx, s.db, vctx, views, s.mediaURLConfig()); err != nil {
			return PostView{}, err
		}
		return views[0], nil
	}
	args = append(args, s.now())
	sets = append(sets, fmt.Sprintf(`"updatedAt" = $%d`, len(args)))
	if err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE "Post" SET `+strings.Join(sets, ", ")+` WHERE "id" = $1`, args...); err != nil {
			return fmt.Errorf("update post: %w", err)
		}
		if req.Content != nil {
			oldMentions, err := postMentionIDs(ctx, tx, postID)
			if err != nil {
				return err
			}
			if err := s.syncPostTags(ctx, tx, postID, p.UniversityID, *req.Content); err != nil {
				return err
			}
			old := make(map[string]struct{}, len(oldMentions))
			for _, userID := range oldMentions {
				old[userID] = struct{}{}
			}
			newMentions, err := postMentionIDs(ctx, tx, postID)
			if err != nil {
				return err
			}
			for _, userID := range newMentions {
				if _, existed := old[userID]; existed {
					continue
				}
				payload := map[string]string{"postId": postID, "userId": userID}
				if err := insertPostDomainEvent(ctx, tx, "user.mentioned", postID, viewerID, payload, s.now()); err != nil {
					return err
				}
			}
		}
		if req.Media != nil {
			return s.syncPostMedia(ctx, tx, postID, viewerID, *req.Media)
		}
		return nil
	}); err != nil {
		return PostView{}, err
	}
	updated, err := s.loadPostRow(ctx, postID)
	if err != nil {
		return PostView{}, err
	}
	liked, err := s.likedBy(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	bookmarked, err := s.bookmarkedBy(ctx, viewerID, postID)
	if err != nil {
		return PostView{}, err
	}
	views := []PostView{toPostView(updated, liked, bookmarked, vctx)}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, views, s.mediaURLConfig()); err != nil {
		return PostView{}, err
	}
	return views[0], nil
}

// ------------------------------------------------------------------ Remove

func (s *Service) Remove(ctx context.Context, viewerID, postID string) (map[string]bool, error) {
	p, _, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return nil, err
	}
	if p.AuthorID != viewerID {
		return nil, httpx.Forbidden("Only the author can delete this post.")
	}
	now := s.now()
	if err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT "mediaId" FROM "PostMedia" WHERE "postId" = $1 AND "mediaId" IS NOT NULL FOR UPDATE`, postID)
		if err != nil {
			return fmt.Errorf("load post media for deletion: %w", err)
		}
		var mediaIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return fmt.Errorf("scan post media for deletion: %w", err)
			}
			mediaIDs = append(mediaIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate post media for deletion: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE "Post" SET "deletedAt" = $1 WHERE "id" = $2`, now, postID); err != nil {
			return fmt.Errorf("delete post: %w", err)
		}
		for _, mediaID := range mediaIDs {
			if err := media.ScheduleDeleteTx(ctx, tx, mediaID, now, s.cleanupRetention); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM "PostMedia" WHERE "postId" = $1`, postID); err != nil {
			return fmt.Errorf("delete post media: %w", err)
		}
		if p.SharedPostID != nil {
			if _, err := tx.Exec(ctx,
				`UPDATE "Post" SET "shareCount" = GREATEST("shareCount" - 1, 0) WHERE "id" = $1`,
				*p.SharedPostID); err != nil {
				return fmt.Errorf("decrement share count: %w", err)
			}
		}
		if _, err := tx.Exec(ctx,
			`UPDATE "Post" SET "sharedPostId" = NULL WHERE "sharedPostId" = $1`, postID); err != nil {
			return fmt.Errorf("detach shares of deleted post: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]bool{"deleted": true}, nil
}

// ------------------------------------------------------------------ Lists

func (s *Service) ListByAuthor(ctx context.Context, viewerID, authorID string, page httpx.Page) (httpx.PageResult[PostView], error) {
	if err := s.activeUserOrThrow(ctx, authorID); err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	if viewerID != authorID {
		if contains(vctx.BlockedIDs, authorID) {
			return httpx.PageResult[PostView]{Items: []PostView{}}, nil
		}
		return s.pagedPosts(ctx, viewerID, vctx, ` AND p."authorId" = $1`, []any{authorID}, page)
	}
	return s.pagedPostsOwn(ctx, authorID, vctx, page)
}

// buildVisOR renders the visibility OR branches, appending their arguments to
// existingArgs and numbering placeholders from len(existingArgs).
func buildVisOR(vctx ViewerContext, existingArgs []any) (string, []any) {
	args := existingArgs
	clause := `(p."visibility" = 'PUBLIC'`
	if len(vctx.UniversityIDs) > 0 {
		clause += ` OR (p."visibility" = 'UNIVERSITY' AND p."universityId" IN (`
		for i, id := range vctx.UniversityIDs {
			args = append(args, id)
			if i > 0 {
				clause += ","
			}
			clause += fmt.Sprintf("$%d", len(args))
		}
		clause += `))`
	}
	if len(vctx.CommunityIDs) > 0 {
		clause += ` OR (p."visibility" = 'COMMUNITY' AND p."communityId" IN (`
		for i, id := range vctx.CommunityIDs {
			args = append(args, id)
			if i > 0 {
				clause += ","
			}
			clause += fmt.Sprintf("$%d", len(args))
		}
		clause += `))`
	}
	if len(vctx.FollowingIDs) > 0 {
		clause += ` OR (p."visibility" = 'FOLLOWERS' AND p."authorId" IN (`
		for i, id := range vctx.FollowingIDs {
			args = append(args, id)
			if i > 0 {
				clause += ","
			}
			clause += fmt.Sprintf("$%d", len(args))
		}
		clause += `))`
	}
	clause += `)`
	return clause, args
}

func (s *Service) pagedPosts(ctx context.Context, viewerID string, vctx ViewerContext,
	extraWhere string, extraArgs []any, page httpx.Page) (httpx.PageResult[PostView], error) {

	args := append([]any{}, extraArgs...)
	visOr, args := buildVisOR(vctx, args)

	blockedWhere := ""
	if len(vctx.BlockedIDs) > 0 {
		blockedWhere = ` AND p."authorId" NOT IN (`
		for i, id := range vctx.BlockedIDs {
			if i > 0 {
				blockedWhere += ","
			}
			args = append(args, id)
			blockedWhere += fmt.Sprintf("$%d", len(args))
		}
		blockedWhere += `)`
	}

	cursorWhere := ""
	if page.Cursor != nil {
		args = append(args, page.Cursor.CreatedAt, page.Cursor.ID)
		n := len(args)
		cursorWhere = fmt.Sprintf(` AND (p."createdAt" < $%d OR (p."createdAt" = $%d AND p."id" < $%d))`, n-1, n-1, n)
	}

	args = append(args, page.Limit+1)
	limitN := fmt.Sprintf("$%d", len(args))

	query := `SELECT ` + postColumns + `
		` + postJoins + `
		WHERE p."deletedAt" IS NULL` + extraWhere + blockedWhere + ` AND ` + visOr + cursorWhere +
		` ORDER BY p."createdAt" DESC, p."id" DESC LIMIT ` + limitN

	rows, err := s.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("list posts: %w", err)
	}
	defer rows.Close()

	var prows []postRow
	for rows.Next() {
		p, err := scanPostRow(rows)
		if err != nil {
			return httpx.PageResult[PostView]{}, fmt.Errorf("scan post: %w", err)
		}
		prows = append(prows, p)
	}
	if err := rows.Err(); err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("iterate posts: %w", err)
	}

	paged := httpx.BuildPage(prows, page.Limit, func(p postRow) (time.Time, string) {
		return p.CreatedAt, p.ID
	})

	if len(paged.Items) == 0 {
		return httpx.PageResult[PostView]{Items: []PostView{}}, nil
	}
	liked, err := s.likedByPage(ctx, viewerID, paged.Items)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	bookmarked, err := s.bookmarkedByPage(ctx, viewerID, paged.Items)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}

	items := make([]PostView, 0, len(paged.Items))
	for _, p := range paged.Items {
		items = append(items, toPostView(p, liked[p.ID], bookmarked[p.ID], vctx))
	}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, items, s.mediaURLConfig()); err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	return httpx.PageResult[PostView]{Items: items, NextCursor: paged.NextCursor}, nil
}

func (s *Service) pagedPostsOwn(ctx context.Context, authorID string, vctx ViewerContext, page httpx.Page) (httpx.PageResult[PostView], error) {
	args := []any{authorID}
	cursorWhere := ""
	if page.Cursor != nil {
		args = append(args, page.Cursor.CreatedAt, page.Cursor.ID)
		cursorWhere = ` AND (p."createdAt" < $2 OR (p."createdAt" = $2 AND p."id" < $3))`
	}
	args = append(args, page.Limit+1)

	query := `SELECT ` + postColumns + `
		` + postJoins + `
		WHERE p."authorId" = $1 AND p."deletedAt" IS NULL` + cursorWhere +
		fmt.Sprintf(` ORDER BY p."createdAt" DESC, p."id" DESC LIMIT $%d`, len(args))

	rows, err := s.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("list own posts: %w", err)
	}
	defer rows.Close()
	var prows []postRow
	for rows.Next() {
		p, err := scanPostRow(rows)
		if err != nil {
			return httpx.PageResult[PostView]{}, fmt.Errorf("scan post: %w", err)
		}
		prows = append(prows, p)
	}
	if err := rows.Err(); err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("iterate posts: %w", err)
	}

	paged := httpx.BuildPage(prows, page.Limit, func(p postRow) (time.Time, string) {
		return p.CreatedAt, p.ID
	})
	if len(paged.Items) == 0 {
		return httpx.PageResult[PostView]{Items: []PostView{}}, nil
	}
	liked, err := s.likedByPage(ctx, vctx.UserID, paged.Items)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	bookmarked, err := s.bookmarkedByPage(ctx, vctx.UserID, paged.Items)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	items := make([]PostView, 0, len(paged.Items))
	for _, p := range paged.Items {
		items = append(items, toPostView(p, liked[p.ID], bookmarked[p.ID], vctx))
	}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, items, s.mediaURLConfig()); err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	return httpx.PageResult[PostView]{Items: items, NextCursor: paged.NextCursor}, nil
}

// likedByPage reports, for one page of posts, which ones the viewer has liked.
func (s *Service) likedByPage(ctx context.Context, viewerID string, rows []postRow) (map[string]bool, error) {
	if len(rows) == 0 {
		return map[string]bool{}, nil
	}
	args := make([]any, 0, len(rows)+1)
	args = append(args, viewerID)
	in := ""
	for i, p := range rows {
		if i > 0 {
			in += ","
		}
		args = append(args, p.ID)
		in += fmt.Sprintf("$%d", len(args))
	}
	qrows, err := s.db.Pool.Query(ctx,
		`SELECT "postId" FROM "Like" WHERE "userId" = $1 AND "postId" IN (`+in+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("load likes: %w", err)
	}
	defer qrows.Close()
	liked := map[string]bool{}
	for qrows.Next() {
		var pid string
		if err := qrows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("scan like: %w", err)
		}
		liked[pid] = true
	}
	return liked, qrows.Err()
}

// ------------------------------------------------------------------ List by university

func (s *Service) ListByUniversity(ctx context.Context, viewerID, slug string, page httpx.Page) (httpx.PageResult[PostView], error) {
	var uniID string
	var uniActive bool
	err := s.db.Pool.QueryRow(ctx,
		`SELECT "id","isActive" FROM "University" WHERE "slug" = $1`, slug).Scan(&uniID, &uniActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("University not found.")
		}
		return httpx.PageResult[PostView]{}, fmt.Errorf("get university: %w", err)
	}
	if !uniActive {
		return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("University not found.")
	}

	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	if !contains(vctx.UniversityIDs, uniID) {
		return httpx.PageResult[PostView]{}, httpx.Forbidden("University posts are restricted to its members.")
	}

	extraArgs := []any{uniID}
	return s.pagedPosts(ctx, viewerID, vctx, ` AND p."universityId" = $1`, extraArgs, page)
}

// ------------------------------------------------------------------ List by community

func (s *Service) ListByCommunity(ctx context.Context, viewerID, communityID string, page httpx.Page) (httpx.PageResult[PostView], error) {
	var comVis string
	var comActive bool
	err := s.db.Pool.QueryRow(ctx,
		`SELECT "visibility","isActive" FROM "Community" WHERE "id" = $1`, communityID).Scan(&comVis, &comActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("Community not found.")
		}
		return httpx.PageResult[PostView]{}, fmt.Errorf("get community: %w", err)
	}
	if !comActive {
		return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("Community not found.")
	}

	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	if comVis == "PRIVATE" && !contains(vctx.CommunityIDs, communityID) {
		return httpx.PageResult[PostView]{}, httpx.Forbidden("This community is private.")
	}

	extraArgs := []any{communityID}
	return s.pagedPosts(ctx, viewerID, vctx, ` AND p."communityId" = $1`, extraArgs, page)
}

// ------------------------------------------------------------------ Like

func (s *Service) Like(ctx context.Context, viewerID, postID string) (map[string]any, error) {
	p, _, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return nil, err
	}

	// Idempotent: already liked?
	var count int
	if err := s.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM "Like" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID).Scan(&count); err != nil {
		return nil, fmt.Errorf("check like: %w", err)
	}
	if count > 0 {
		return map[string]any{"liked": true, "likeCount": p.LikeCount}, nil
	}

	now := s.now()
	likeID := uuid.NewString()
	eventID := uuid.NewString()
	var newLikeCount int

	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO "Like" ("id","userId","postId","createdAt")
			VALUES ($1,$2,$3,$4)`,
			likeID, viewerID, postID, now)
		if err != nil {
			if database.IsUniqueViolation(err) {
				return errDuplicateLike
			}
			return fmt.Errorf("insert like: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			UPDATE "Post" SET "likeCount" = "likeCount" + 1 WHERE "id" = $1 RETURNING "likeCount"`,
			postID).Scan(&newLikeCount); err != nil {
			return fmt.Errorf("increment like count: %w", err)
		}
		payload := fmt.Sprintf(`{"postId":%q,"likeId":%q}`, postID, likeID)
		_, err = tx.Exec(ctx, `
			INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","actorId","payload","status","attempts","availableAt","createdAt","updatedAt")
			VALUES ($1,'post.liked','Post',$2,$3,$4::jsonb,'PENDING',0,$5,$5,$5)`,
			eventID, postID, viewerID, payload, now)
		return err
	})
	if err != nil {
		if errors.Is(err, errDuplicateLike) {
			// Concurrent double-like: the transaction above is aborted, so read
			// the winner's state on a fresh connection, as the reference does.
			if err := s.db.Pool.QueryRow(ctx,
				`SELECT "likeCount" FROM "Post" WHERE "id" = $1`, postID).Scan(&newLikeCount); err != nil {
				return nil, fmt.Errorf("read like count: %w", err)
			}
			return map[string]any{"liked": true, "likeCount": newLikeCount}, nil
		}
		return nil, err
	}
	return map[string]any{"liked": true, "likeCount": newLikeCount}, nil
}

var errDuplicateLike = errors.New("duplicate like")

// ------------------------------------------------------------------ Unlike

func (s *Service) Unlike(ctx context.Context, viewerID, postID string) (map[string]any, error) {
	_, _, err := s.gate(ctx, viewerID, postID)
	if err != nil {
		return nil, err
	}

	var likeID string
	err = s.db.Pool.QueryRow(ctx,
		`SELECT "id" FROM "Like" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID).Scan(&likeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var lc int
			_ = s.db.Pool.QueryRow(ctx, `SELECT "likeCount" FROM "Post" WHERE "id" = $1`, postID).Scan(&lc)
			return map[string]any{"liked": false, "likeCount": lc}, nil
		}
		return nil, fmt.Errorf("get like: %w", err)
	}

	var newLikeCount int
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM "Like" WHERE "id" = $1`, likeID); err != nil {
			return fmt.Errorf("delete like: %w", err)
		}
		return tx.QueryRow(ctx, `
			UPDATE "Post" SET "likeCount" = GREATEST(0, "likeCount" - 1) WHERE "id" = $1 RETURNING "likeCount"`,
			postID).Scan(&newLikeCount)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"liked": false, "likeCount": newLikeCount}, nil
}

func commentViewOf(c commentRow) CommentView {
	return CommentView{
		ID:        c.ID,
		PostID:    c.PostID,
		AuthorID:  c.AuthorID,
		Author:    PostAuthor{ID: c.AuthorID, DisplayName: c.DisplayName, AvatarURL: c.AvatarURL},
		Content:   c.Content,
		DeletedAt: c.DeletedAt,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
}

// ------------------------------------------------------------------ Create comment

type CreateCommentRequest struct {
	Content string
}

func (s *Service) CreateComment(ctx context.Context, viewerID, postID string, req CreateCommentRequest) (CommentView, error) {
	p, _, err := s.gate(ctx, viewerID, postID)
	_ = p
	if err != nil {
		return CommentView{}, err
	}

	now := s.now()
	commentID := uuid.NewString()
	eventID := uuid.NewString()

	var c commentRow
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO "Comment" ("id","postId","authorId","content","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,$5)
			RETURNING "id","postId","authorId","content","deletedAt","createdAt","updatedAt",
			          (SELECT "displayName" FROM "User" WHERE "id" = $3),
			          (SELECT "avatarUrl" FROM "User" WHERE "id" = $3)`,
			commentID, postID, viewerID, req.Content, now,
		).Scan(&c.ID, &c.PostID, &c.AuthorID, &c.Content, &c.DeletedAt, &c.CreatedAt, &c.UpdatedAt, &c.DisplayName, &c.AvatarURL)
		if err != nil {
			return fmt.Errorf("insert comment: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE "Post" SET "commentCount" = "commentCount" + 1 WHERE "id" = $1`, postID); err != nil {
			return fmt.Errorf("increment comment count: %w", err)
		}
		payload := fmt.Sprintf(`{"postId":%q,"commentId":%q}`, postID, commentID)
		_, err = tx.Exec(ctx, `
			INSERT INTO "DomainEvent" ("id","type","aggregateType","aggregateId","actorId","payload","status","attempts","availableAt","createdAt","updatedAt")
			VALUES ($1,'post.commented','Post',$2,$3,$4::jsonb,'PENDING',0,$5,$5,$5)`,
			eventID, postID, viewerID, payload, now)
		if err != nil {
			return err
		}
		return syncCommentHashtags(ctx, tx, commentID, req.Content)
	})
	if err != nil {
		return CommentView{}, err
	}
	view := commentViewOf(c)
	view.Hashtags = sortedHashtags(extractHashtags(req.Content))
	return view, nil
}

// ------------------------------------------------------------------ List comments

func (s *Service) ListComments(ctx context.Context, viewerID, postID string, page httpx.Page) (httpx.PageResult[CommentView], error) {
	if _, _, err := s.gate(ctx, viewerID, postID); err != nil {
		return httpx.PageResult[CommentView]{}, err
	}

	args := []any{postID}
	cursorWhere := ""
	if page.Cursor != nil {
		args = append(args, page.Cursor.CreatedAt, page.Cursor.ID)
		cursorWhere = ` AND (c."createdAt" > $2 OR (c."createdAt" = $2 AND c."id" > $3))`
	}
	args = append(args, page.Limit+1)

	query := `SELECT c."id", c."postId", c."authorId", c."content", c."deletedAt", c."createdAt", c."updatedAt",
	                 u."displayName", u."avatarUrl"
	          FROM "Comment" c
	          JOIN "User" u ON u."id" = c."authorId"
	          WHERE c."postId" = $1 AND c."deletedAt" IS NULL` + cursorWhere +
		fmt.Sprintf(` ORDER BY c."createdAt" ASC, c."id" ASC LIMIT $%d`, len(args))

	rows, err := s.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return httpx.PageResult[CommentView]{}, fmt.Errorf("list comments: %w", err)
	}
	defer rows.Close()

	var crows []commentRow
	for rows.Next() {
		var c commentRow
		if err := rows.Scan(&c.ID, &c.PostID, &c.AuthorID, &c.Content, &c.DeletedAt, &c.CreatedAt, &c.UpdatedAt, &c.DisplayName, &c.AvatarURL); err != nil {
			return httpx.PageResult[CommentView]{}, fmt.Errorf("scan comment: %w", err)
		}
		crows = append(crows, c)
	}
	if err := rows.Err(); err != nil {
		return httpx.PageResult[CommentView]{}, fmt.Errorf("iterate comments: %w", err)
	}

	paged := httpx.BuildPage(crows, page.Limit, func(c commentRow) (time.Time, string) {
		return c.CreatedAt, c.ID
	})
	items := make([]CommentView, 0, len(paged.Items))
	for _, c := range paged.Items {
		items = append(items, commentViewOf(c))
	}
	commentIDs := make([]string, 0, len(items))
	for _, it := range items {
		commentIDs = append(commentIDs, it.ID)
	}
	hashes, err := commentHashtagsFor(ctx, s.db, commentIDs)
	if err != nil {
		return httpx.PageResult[CommentView]{}, err
	}
	for i := range items {
		if items[i].Hashtags == nil {
			items[i].Hashtags = []string{}
		}
		if h := hashes[items[i].ID]; len(h) > 0 {
			items[i].Hashtags = h
		}
	}
	return httpx.PageResult[CommentView]{Items: items, NextCursor: paged.NextCursor}, nil
}

// ------------------------------------------------------------------ Update comment

type UpdateCommentRequest struct {
	Content string
}

func (s *Service) UpdateComment(ctx context.Context, viewerID, commentID string, req UpdateCommentRequest) (CommentView, error) {
	var c commentRow
	err := s.db.Pool.QueryRow(ctx,
		`SELECT "id","postId","authorId","content","deletedAt","createdAt","updatedAt" FROM "Comment" WHERE "id" = $1`,
		commentID).Scan(&c.ID, &c.PostID, &c.AuthorID, &c.Content, &c.DeletedAt, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CommentView{}, httpx.NotFoundMessage("Comment not found.")
		}
		return CommentView{}, fmt.Errorf("get comment: %w", err)
	}
	if c.DeletedAt != nil || c.AuthorID != viewerID {
		return CommentView{}, httpx.NotFoundMessage("Comment not found.")
	}

	now := s.now()
	var updated commentRow
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			UPDATE "Comment" SET "content" = $1, "updatedAt" = $2 WHERE "id" = $3
			RETURNING "id","postId","authorId","content","deletedAt","createdAt","updatedAt",
			          (SELECT "displayName" FROM "User" WHERE "id" = "authorId"),
			          (SELECT "avatarUrl" FROM "User" WHERE "id" = "authorId")`,
			req.Content, now, commentID,
		).Scan(&updated.ID, &updated.PostID, &updated.AuthorID, &updated.Content, &updated.DeletedAt, &updated.CreatedAt, &updated.UpdatedAt, &updated.DisplayName, &updated.AvatarURL); err != nil {
			return fmt.Errorf("update comment: %w", err)
		}
		return syncCommentHashtags(ctx, tx, commentID, req.Content)
	})
	if err != nil {
		return CommentView{}, err
	}
	view := commentViewOf(updated)
	view.Hashtags = sortedHashtags(extractHashtags(req.Content))
	return view, nil
}

// ------------------------------------------------------------------ Delete comment

func (s *Service) DeleteComment(ctx context.Context, viewerID, commentID string) (map[string]bool, error) {
	var c commentRow
	err := s.db.Pool.QueryRow(ctx,
		`SELECT "id","postId","authorId","deletedAt" FROM "Comment" WHERE "id" = $1`,
		commentID).Scan(&c.ID, &c.PostID, &c.AuthorID, &c.DeletedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFoundMessage("Comment not found.")
		}
		return nil, fmt.Errorf("get comment: %w", err)
	}
	if c.DeletedAt != nil {
		return nil, httpx.NotFoundMessage("Comment not found.")
	}

	// Get post author for permission check.
	var postAuthorID string
	if err := s.db.Pool.QueryRow(ctx,
		`SELECT "authorId" FROM "Post" WHERE "id" = $1`, c.PostID).Scan(&postAuthorID); err != nil {
		return nil, fmt.Errorf("get post author: %w", err)
	}

	isCommentAuthor := c.AuthorID == viewerID
	isPostOwner := postAuthorID == viewerID
	if !isCommentAuthor && !isPostOwner {
		return nil, httpx.Forbidden("Only the author or the post owner can delete this comment.")
	}

	now := s.now()
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE "Comment" SET "deletedAt" = $1 WHERE "id" = $2`, now, commentID); err != nil {
			return fmt.Errorf("soft-delete comment: %w", err)
		}
		_, err := tx.Exec(ctx,
			`UPDATE "Post" SET "commentCount" = GREATEST(0, "commentCount" - 1) WHERE "id" = $1`, c.PostID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]bool{"deleted": true}, nil
}

// ------------------------------------------------------------------ Search by content

// SearchVisiblePosts returns up to limit non-deleted posts whose content
// matches q (case-insensitive substring), filtered by vctx visibility and
// blocks, with likedByMe populated for vctx.UserID. Used by the search API.
func SearchVisiblePosts(ctx context.Context, db *database.DB, vctx ViewerContext, q string, limit int, mediaConfigs ...MediaURLConfig) ([]PostView, error) {
	rows, err := db.Pool.Query(ctx, `
		SELECT `+postColumns+`
		`+postJoins+`
		WHERE p."deletedAt" IS NULL AND p."content" ILIKE '%' || $1 || '%'
		ORDER BY p."createdAt" DESC, p."id" DESC
		LIMIT $2`, q, limit)
	if err != nil {
		return nil, fmt.Errorf("search posts: %w", err)
	}
	defer rows.Close()

	var matched []postRow
	for rows.Next() {
		p, err := scanPostRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan post: %w", err)
		}
		if !CanViewPost(vctx, PostAccess{
			AuthorID:     p.AuthorID,
			UniversityID: p.UniversityID,
			CommunityID:  p.CommunityID,
			Visibility:   p.Visibility,
			DeletedAt:    p.DeletedAt,
		}) {
			continue
		}
		matched = append(matched, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate posts: %w", err)
	}
	if len(matched) == 0 {
		return []PostView{}, nil
	}

	liked, err := viewerFlagByPost(ctx, db, vctx.UserID, matched, "Like")
	if err != nil {
		return nil, err
	}
	bookmarked, err := viewerFlagByPost(ctx, db, vctx.UserID, matched, "Bookmark")
	if err != nil {
		return nil, err
	}

	out := make([]PostView, 0, len(matched))
	for _, p := range matched {
		out = append(out, toPostView(p, liked[p.ID], bookmarked[p.ID], vctx))
	}
	if err := decorateWithTagsAndMedia(ctx, db, vctx, out, mediaConfigs...); err != nil {
		return nil, err
	}
	return out, nil
}

// viewerFlagByPost loads which of the given posts the viewer has in tableName
// ("Like" or "Bookmark"). Returns an empty map when viewerID is empty.
func viewerFlagByPost(ctx context.Context, db *database.DB, viewerID string, rows []postRow, tableName string) (map[string]bool, error) {
	flagged := map[string]bool{}
	if viewerID == "" || len(rows) == 0 {
		return flagged, nil
	}
	switch tableName {
	case "Like", "Bookmark":
	default:
		return nil, fmt.Errorf("unsupported flag table %q", tableName)
	}
	args := make([]any, 0, len(rows)+1)
	args = append(args, viewerID)
	in := ""
	for i, p := range rows {
		if i > 0 {
			in += ","
		}
		args = append(args, p.ID)
		in += fmt.Sprintf("$%d", len(args))
	}
	qrows, err := db.Pool.Query(ctx,
		`SELECT "postId" FROM "`+tableName+`" WHERE "userId" = $1 AND "postId" IN (`+in+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", tableName, err)
	}
	defer qrows.Close()
	for qrows.Next() {
		var pid string
		if err := qrows.Scan(&pid); err != nil {
			return nil, fmt.Errorf("scan %s: %w", tableName, err)
		}
		flagged[pid] = true
	}
	return flagged, qrows.Err()
}

// ------------------------------------------------------------------ Bookmarks

func (s *Service) bookmarkedBy(ctx context.Context, viewerID, postID string) (bool, error) {
	var count int
	err := s.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM "Bookmark" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID).Scan(&count)
	return count > 0, err
}

func (s *Service) bookmarkedByPage(ctx context.Context, viewerID string, rows []postRow) (map[string]bool, error) {
	return viewerFlagByPost(ctx, s.db, viewerID, rows, "Bookmark")
}

// Bookmark is idempotent: bookmarking an already-bookmarked post is a no-op.
func (s *Service) Bookmark(ctx context.Context, viewerID, postID string) (map[string]any, error) {
	if _, _, err := s.gate(ctx, viewerID, postID); err != nil {
		return nil, err
	}
	var count int
	if err := s.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM "Bookmark" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID).Scan(&count); err != nil {
		return nil, fmt.Errorf("check bookmark: %w", err)
	}
	if count > 0 {
		return map[string]any{"bookmarked": true}, nil
	}
	bookmarkID := uuid.NewString()
	if _, err := s.db.Pool.Exec(ctx, `
		INSERT INTO "Bookmark" ("id","userId","postId","createdAt")
		VALUES ($1,$2,$3,$4)`,
		bookmarkID, viewerID, postID, s.now()); err != nil {
		if database.IsUniqueViolation(err) {
			return map[string]any{"bookmarked": true}, nil
		}
		return nil, fmt.Errorf("insert bookmark: %w", err)
	}
	return map[string]any{"bookmarked": true}, nil
}

// Unbookmark is idempotent: unbookmarking a post that is not bookmarked succeeds.
// Ownership is the viewer's own Bookmark row — no post-visibility gate — so a
// viewer can always clean up a bookmark even after the post becomes invisible
// or soft-deleted (the response does not reveal whether the post exists).
func (s *Service) Unbookmark(ctx context.Context, viewerID, postID string) (map[string]any, error) {
	if _, err := s.db.Pool.Exec(ctx,
		`DELETE FROM "Bookmark" WHERE "userId" = $1 AND "postId" = $2`,
		viewerID, postID); err != nil {
		return nil, fmt.Errorf("delete bookmark: %w", err)
	}
	return map[string]any{"bookmarked": false}, nil
}

// ListBookmarks returns the viewer's bookmarked posts, newest bookmark first,
// applying the same visibility rules as other post lists. The cursor keys are
// the Bookmark row's createdAt/id (not the post's).
func (s *Service) ListBookmarks(ctx context.Context, viewerID string, page httpx.Page) (httpx.PageResult[PostView], error) {
	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}

	args := []any{viewerID}
	cursorWhere := ""
	if page.Cursor != nil {
		args = append(args, page.Cursor.CreatedAt, page.Cursor.ID)
		cursorWhere = ` AND (b."createdAt" < $2 OR (b."createdAt" = $2 AND b."id" < $3))`
	}
	args = append(args, page.Limit+1)
	limitN := fmt.Sprintf("$%d", len(args))

	query := `SELECT ` + postColumns + `,
			b."createdAt", b."id"
		` + postJoins + `
		JOIN "Bookmark" b ON b."postId" = p."id" AND b."userId" = $1
		WHERE p."deletedAt" IS NULL` + cursorWhere + `
		ORDER BY b."createdAt" DESC, b."id" DESC LIMIT ` + limitN

	rows, err := s.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("list bookmarks: %w", err)
	}
	defer rows.Close()

	type bookmarkRow struct {
		post      postRow
		createdAt time.Time
		id        string
	}
	var brows []bookmarkRow
	for rows.Next() {
		var br bookmarkRow
		err := rows.Scan(
			&br.post.ID, &br.post.AuthorID, &br.post.UniversityID, &br.post.CommunityID, &br.post.Content,
			&br.post.Visibility, &br.post.LikeCount, &br.post.CommentCount, &br.post.DeletedAt, &br.post.CreatedAt, &br.post.UpdatedAt,
			&br.post.SharedPostID, &br.post.ShareCount,
			&br.post.AuthorDisplayName, &br.post.AuthorAvatarURL,
			&br.post.EventID, &br.post.EventOrganizerID, &br.post.EventUniversityID, &br.post.EventCommunityID, &br.post.EventTitle,
			&br.post.EventStartsAt, &br.post.EventEndsAt, &br.post.EventLocation, &br.post.EventStatus, &br.post.EventVisibility,
			&br.createdAt, &br.id,
		)
		if err != nil {
			return httpx.PageResult[PostView]{}, fmt.Errorf("scan bookmark: %w", err)
		}
		brows = append(brows, br)
	}
	if err := rows.Err(); err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("iterate bookmarks: %w", err)
	}

	more := len(brows) > page.Limit
	if more {
		brows = brows[:page.Limit]
	}

	prows := make([]postRow, 0, len(brows))
	for _, br := range brows {
		prows = append(prows, br.post)
	}
	liked, err := s.likedByPage(ctx, viewerID, prows)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}

	items := make([]PostView, 0, len(prows))
	for _, p := range prows {
		// Re-check visibility: a post may have become invisible since it was
		// bookmarked (visibility tightened, author blocked viewer, etc.).
		if !CanViewPost(vctx, PostAccess{
			AuthorID:     p.AuthorID,
			UniversityID: p.UniversityID,
			CommunityID:  p.CommunityID,
			Visibility:   p.Visibility,
			DeletedAt:    p.DeletedAt,
		}) {
			continue
		}
		items = append(items, toPostView(p, liked[p.ID], true, vctx))
	}
	if err := decorateWithTagsAndMedia(ctx, s.db, vctx, items, s.mediaURLConfig()); err != nil {
		return httpx.PageResult[PostView]{}, err
	}

	result := httpx.PageResult[PostView]{Items: items}
	if more && len(brows) > 0 {
		last := brows[len(brows)-1]
		enc := httpx.EncodeCursor(last.createdAt, last.id)
		result.NextCursor = &enc
	}
	return result, nil
}

// ------------------------------------------------------------------ Hashtags

// HashtagView is a hashtag suggestion/search result.
type HashtagView struct {
	Name      string `json:"name"`
	PostCount int    `json:"postCount"`
}

// normalizeHashtagName lowercases and strips a leading #.
func normalizeHashtagName(raw string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
}

// SearchHashtags returns hashtags matching q (prefix), most-used first.
func (s *Service) SearchHashtags(ctx context.Context, q string, limit int) ([]HashtagView, error) {
	name := normalizeHashtagName(q)
	if name == "" {
		return []HashtagView{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.db.Pool.Query(ctx, `
		SELECT h."name", (
			SELECT COUNT(*)
			FROM "PostHashtag" ph
			JOIN "Post" p ON p."id" = ph."postId" AND p."deletedAt" IS NULL
			WHERE ph."hashtagId" = h."id"
		)
		FROM "Hashtag" h
		WHERE h."name" LIKE $1 || '%'
		ORDER BY 2 DESC, h."name" ASC
		LIMIT $2`, name, limit)
	if err != nil {
		return nil, fmt.Errorf("search hashtags: %w", err)
	}
	defer rows.Close()
	out := make([]HashtagView, 0, limit)
	for rows.Next() {
		var hv HashtagView
		if err := rows.Scan(&hv.Name, &hv.PostCount); err != nil {
			return nil, fmt.Errorf("scan hashtag: %w", err)
		}
		out = append(out, hv)
	}
	return out, rows.Err()
}

// ListByHashtag returns visible posts carrying the hashtag (name without #).
func (s *Service) ListByHashtag(ctx context.Context, viewerID, rawName string, page httpx.Page) (httpx.PageResult[PostView], error) {
	name := normalizeHashtagName(rawName)
	if name == "" || len(name) > maxHashtagNameLen {
		return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("Hashtag not found.")
	}
	var exists bool
	if err := s.db.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM "Hashtag" WHERE "name" = $1)`, name).Scan(&exists); err != nil {
		return httpx.PageResult[PostView]{}, fmt.Errorf("get hashtag: %w", err)
	}
	if !exists {
		return httpx.PageResult[PostView]{}, httpx.NotFoundMessage("Hashtag not found.")
	}

	vctx, err := LoadViewerContext(ctx, s.db, viewerID)
	if err != nil {
		return httpx.PageResult[PostView]{}, err
	}
	extra := ` AND EXISTS (
		SELECT 1 FROM "PostHashtag" ph
		JOIN "Hashtag" h ON h."id" = ph."hashtagId"
		WHERE ph."postId" = p."id" AND h."name" = $1)`
	return s.pagedPosts(ctx, viewerID, vctx, extra, []any{name}, page)
}

// ------------------------------------------------------------------ Trending

// TrendingHashtag is a hashtag ranked by recent post activity.
type TrendingHashtag struct {
	Name       string    `json:"name"`
	PostCount  int       `json:"postCount"`  // posts in the window
	TotalCount int       `json:"totalCount"` // all-time non-deleted posts
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// TrendingHashtags returns hashtags ordered by how many non-deleted posts
// carried them within the lookback window (default 7d, max 90d).
func (s *Service) TrendingHashtags(ctx context.Context, window time.Duration, limit int) ([]TrendingHashtag, error) {
	if window <= 0 {
		window = 7 * 24 * time.Hour
	}
	if window > 90*24*time.Hour {
		window = 90 * 24 * time.Hour
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	since := s.now().Add(-window)
	rows, err := s.db.Pool.Query(ctx, `
		SELECT h."name",
			COUNT(*) FILTER (WHERE p."createdAt" >= $1)::int,
			COUNT(*)::int,
			COALESCE(MAX(p."createdAt"), h."createdAt")
		FROM "Hashtag" h
		JOIN "PostHashtag" ph ON ph."hashtagId" = h."id"
		JOIN "Post" p ON p."id" = ph."postId" AND p."deletedAt" IS NULL
		GROUP BY h."id", h."name", h."createdAt"
		HAVING COUNT(*) FILTER (WHERE p."createdAt" >= $1) > 0
		ORDER BY 2 DESC, 3 DESC, h."name" ASC
		LIMIT $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("trending hashtags: %w", err)
	}
	defer rows.Close()
	out := make([]TrendingHashtag, 0, limit)
	for rows.Next() {
		var th TrendingHashtag
		if err := rows.Scan(&th.Name, &th.PostCount, &th.TotalCount, &th.LastUsedAt); err != nil {
			return nil, fmt.Errorf("scan trending hashtag: %w", err)
		}
		out = append(out, th)
	}
	return out, rows.Err()
}
