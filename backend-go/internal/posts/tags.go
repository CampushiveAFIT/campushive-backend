package posts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"campus-hive/backend-go/internal/database"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Limits keep content parsing bounded and predictable.
const (
	maxHashtagsPerPost = 10
	maxMentionsPerPost = 10
	maxHashtagNameLen  = 50
	maxMentionTokenLen = 64
)

var (
	hashtagPattern = regexp.MustCompile(`#([A-Za-z0-9_]{1,50})`)
	// Mention tokens follow Kilo's username charset (lowercase alphanumerics,
	// underscore, dash) plus whatever the user typed; extraction lowercases
	// before lookup, matching Kilo's lowercase-normalized storage.
	mentionPattern = regexp.MustCompile(`@([A-Za-z0-9_-]{1,64})`)
)

// MentionView is the public projection of a resolved mention on a post.
type MentionView struct {
	UserID      string  `json:"userId"`
	DisplayName *string `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl"`
}

// extractHashtags returns unique, lowercased hashtag names (without #),
// in first-seen order, capped at maxHashtagsPerPost.
func extractHashtags(content string) []string {
	seen := make(map[string]struct{}, maxHashtagsPerPost)
	out := make([]string, 0, maxHashtagsPerPost)
	for _, m := range hashtagPattern.FindAllStringSubmatch(content, -1) {
		name := strings.ToLower(m[1])
		if len(name) > maxHashtagNameLen {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if len(out) >= maxHashtagsPerPost {
			break
		}
	}
	return out
}

// sortedHashtags returns a sorted copy so comment API responses share the
// alphabetical order used by list loaders and post views.
func sortedHashtags(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// extractMentionTokens returns unique mention tokens (without @),
// in first-seen order, capped at maxMentionsPerPost.
func extractMentionTokens(content string) []string {
	seen := make(map[string]struct{}, maxMentionsPerPost)
	out := make([]string, 0, maxMentionsPerPost)
	for _, m := range mentionPattern.FindAllStringSubmatch(content, -1) {
		token := strings.ToLower(m[1])
		if len(token) > maxMentionTokenLen {
			continue
		}
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		out = append(out, token)
		if len(out) >= maxMentionsPerPost {
			break
		}
	}
	return out
}

// hasUsernameColumn reports whether User.username is present in the schema.
// The column is owned by Kilo's Identity migration (20261217020000); it may
// not be integrated yet, so mention resolution degrades to display-name
// matching until it lands. See the username lookup contract in the PR notes.
func hasUsernameColumn(ctx context.Context, tx pgx.Tx) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = current_schema()
			  AND table_name = 'User'
			  AND column_name = 'username'
		)`).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("probe User.username column: %w", err)
	}
	return exists, nil
}

// syncPostTags replaces the post's hashtag and mention links to match content.
// Hashtag names are global; mention tokens resolve to at most one active user
// in the post's university by priority: exact normalized username (when
// User.username is available), then displayName (exact or space-stripped,
// case-insensitive). Unresolved or ambiguous tokens are left unlinked.
// Only stable user UUIDs are persisted in PostMention.
func (s *Service) syncPostTags(ctx context.Context, tx pgx.Tx, postID, universityID, content string) error {
	if _, err := tx.Exec(ctx,
		`DELETE FROM "PostHashtag" WHERE "postId" = $1`, postID); err != nil {
		return fmt.Errorf("clear post hashtags: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM "PostMention" WHERE "postId" = $1`, postID); err != nil {
		return fmt.Errorf("clear post mentions: %w", err)
	}

	for _, name := range extractHashtags(content) {
		var hashtagID string
		err := tx.QueryRow(ctx, `
			INSERT INTO "Hashtag" ("id","name","createdAt")
			VALUES ($1,$2,NOW())
			ON CONFLICT ("name") DO UPDATE SET "name" = EXCLUDED."name"
			RETURNING "id"`,
			uuid.NewString(), name).Scan(&hashtagID)
		if err != nil {
			return fmt.Errorf("upsert hashtag %q: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO "PostHashtag" ("postId","hashtagId","createdAt")
			VALUES ($1,$2,NOW())
			ON CONFLICT DO NOTHING`,
			postID, hashtagID); err != nil {
			return fmt.Errorf("link hashtag %q: %w", name, err)
		}
	}

	hasUsername, err := hasUsernameColumn(ctx, tx)
	if err != nil {
		return err
	}
	for _, token := range extractMentionTokens(content) {
		userID, _, _, ok, err := resolveMentionToken(ctx, tx, universityID, token, hasUsername)
		if err != nil {
			return fmt.Errorf("resolve mention %q: %w", token, err)
		}
		if !ok {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO "PostMention" ("postId","userId","createdAt")
			VALUES ($1,$2,NOW())
			ON CONFLICT DO NOTHING`,
			postID, userID); err != nil {
			return fmt.Errorf("link mention %q: %w", token, err)
		}
	}
	return nil
}

// resolveMentionToken finds at most one active user in universityID for token.
// Priority (canonical identity contract):
//  1. Exact normalized username match — LOWER(User.username) = token, where
//     token is already lowercase; username is globally unique (Kilo's
//     case-insensitive unique index), so this yields zero or one row.
//  2. Display-name fallback — exact or space-stripped, case-insensitive;
//     only accepted when the match is unique (ambiguous → skipped).
//
// Both branches are scoped to an ACTIVE membership in universityID and
// require isActive = true. ok is false when nothing (or nothing unique)
// matches. The returned id is always the stable User UUID.
func resolveMentionToken(ctx context.Context, tx pgx.Tx, universityID, token string, hasUsername bool) (id string, displayName, avatarURL *string, ok bool, err error) {
	if hasUsername {
		var uid string
		var dn, av *string
		err := tx.QueryRow(ctx, `
			SELECT u."id", u."displayName", u."avatarUrl"
			FROM "User" u
			JOIN "UniversityMembership" m ON m."userId" = u."id"
				AND m."universityId" = $1 AND m."status" = 'ACTIVE'
			WHERE u."isActive" = true
			  AND LOWER(u."username") = $2`,
			universityID, token).Scan(&uid, &dn, &av)
		switch {
		case err == nil:
			return uid, dn, av, true, nil
		case errors.Is(err, pgx.ErrNoRows):
			// No username match — fall through to display-name fallback.
		default:
			return "", nil, nil, false, fmt.Errorf("lookup username %q: %w", token, err)
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT u."id", u."displayName", u."avatarUrl"
		FROM "User" u
		JOIN "UniversityMembership" m ON m."userId" = u."id" AND m."universityId" = $1 AND m."status" = 'ACTIVE'
		WHERE u."isActive" = true
		  AND (
			LOWER(COALESCE(u."displayName", '')) = $2
			OR LOWER(REPLACE(COALESCE(u."displayName", ''), ' ', '')) = $2
		  )`, universityID, token)
	if err != nil {
		return "", nil, nil, false, err
	}
	defer rows.Close()

	var (
		ids   []string
		names []*string
		avs   []*string
	)
	for rows.Next() {
		var uid string
		var dn, av *string
		if err := rows.Scan(&uid, &dn, &av); err != nil {
			return "", nil, nil, false, err
		}
		ids = append(ids, uid)
		names = append(names, dn)
		avs = append(avs, av)
	}
	if err := rows.Err(); err != nil {
		return "", nil, nil, false, err
	}
	if len(ids) != 1 {
		return "", nil, nil, false, nil
	}
	return ids[0], names[0], avs[0], true, nil
}

// hashtagsForPosts batch-loads hashtag names for a page of posts.
func hashtagsForPosts(ctx context.Context, db *database.DB, postIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := db.Pool.Query(ctx, `
		SELECT ph."postId", h."name"
		FROM "PostHashtag" ph
		JOIN "Hashtag" h ON h."id" = ph."hashtagId"
		WHERE ph."postId" = ANY($1)
		ORDER BY h."name"`, postIDs)
	if err != nil {
		return nil, fmt.Errorf("load hashtags: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pid, name string
		if err := rows.Scan(&pid, &name); err != nil {
			return nil, fmt.Errorf("scan hashtag: %w", err)
		}
		out[pid] = append(out[pid], name)
	}
	return out, rows.Err()
}

// syncCommentHashtags replaces a comment's hashtag links to match content.
// Comment hashtags are discovery-only: they never feed trending or
// Hashtag.postCount (both read PostHashtag exclusively).
func syncCommentHashtags(ctx context.Context, tx pgx.Tx, commentID, content string) error {
	if _, err := tx.Exec(ctx,
		`DELETE FROM "CommentHashtag" WHERE "commentId" = $1`, commentID); err != nil {
		return fmt.Errorf("clear comment hashtags: %w", err)
	}
	for _, name := range extractHashtags(content) {
		var hashtagID string
		err := tx.QueryRow(ctx, `
			INSERT INTO "Hashtag" ("id","name","createdAt")
			VALUES ($1,$2,NOW())
			ON CONFLICT ("name") DO UPDATE SET "name" = EXCLUDED."name"
			RETURNING "id"`,
			uuid.NewString(), name).Scan(&hashtagID)
		if err != nil {
			return fmt.Errorf("upsert comment hashtag %q: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO "CommentHashtag" ("commentId","hashtagId","createdAt")
			VALUES ($1,$2,NOW())
			ON CONFLICT DO NOTHING`,
			commentID, hashtagID); err != nil {
			return fmt.Errorf("link comment hashtag %q: %w", name, err)
		}
	}
	return nil
}

// commentHashtagsFor batch-loads hashtag names for a page of comments.
func commentHashtagsFor(ctx context.Context, db *database.DB, commentIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(commentIDs))
	if len(commentIDs) == 0 {
		return out, nil
	}
	rows, err := db.Pool.Query(ctx, `
		SELECT ch."commentId", h."name"
		FROM "CommentHashtag" ch
		JOIN "Hashtag" h ON h."id" = ch."hashtagId"
		WHERE ch."commentId" = ANY($1)
		ORDER BY h."name"`, commentIDs)
	if err != nil {
		return nil, fmt.Errorf("load comment hashtags: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, name string
		if err := rows.Scan(&cid, &name); err != nil {
			return nil, fmt.Errorf("scan comment hashtag: %w", err)
		}
		out[cid] = append(out[cid], name)
	}
	return out, rows.Err()
}

// mentionsForPosts batch-loads resolved mentions for a page of posts.
func mentionsForPosts(ctx context.Context, db *database.DB, postIDs []string) (map[string][]MentionView, error) {
	out := make(map[string][]MentionView, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := db.Pool.Query(ctx, `
		SELECT pm."postId", u."id", u."displayName", u."avatarUrl"
		FROM "PostMention" pm
		JOIN "User" u ON u."id" = pm."userId"
		WHERE pm."postId" = ANY($1)
		ORDER BY u."displayName"`, postIDs)
	if err != nil {
		return nil, fmt.Errorf("load mentions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var pid, uid string
		var dn, av *string
		if err := rows.Scan(&pid, &uid, &dn, &av); err != nil {
			return nil, fmt.Errorf("scan mention: %w", err)
		}
		out[pid] = append(out[pid], MentionView{UserID: uid, DisplayName: dn, AvatarURL: av})
	}
	return out, rows.Err()
}

// DecorateTags sets Hashtags and Mentions on each PostView (batch-loaded).
func DecorateTags(ctx context.Context, db *database.DB, items []PostView) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	hashes, err := hashtagsForPosts(ctx, db, ids)
	if err != nil {
		return err
	}
	mentions, err := mentionsForPosts(ctx, db, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if h := hashes[items[i].ID]; h != nil {
			items[i].Hashtags = h
		} else {
			items[i].Hashtags = []string{}
		}
		if m := mentions[items[i].ID]; m != nil {
			items[i].Mentions = m
		} else {
			items[i].Mentions = []MentionView{}
		}
	}
	return nil
}
