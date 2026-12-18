package moderation

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"

	"github.com/jackc/pgx/v5"
)

type scopeQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type moderatorScope struct {
	global       bool
	universityID map[string]struct{}
}

func RequireCurrentModerator(db *database.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := identity.PrincipalFrom(r.Context())
			if !ok || principal.Subject == "" {
				httpx.WriteError(w, httpx.Unauthorized(httpx.CodeInvalidCredentials, "Authentication required."))
				return
			}
			if db == nil || db.Pool == nil {
				httpx.WriteError(w, httpx.Internal(errors.New("moderator role verification database is unavailable")))
				return
			}

			scope, err := loadModeratorScope(r.Context(), db.Pool, principal.Subject)
			if err != nil {
				httpx.WriteError(w, httpx.Internal(fmt.Errorf("verify current moderator permissions: %w", err)))
				return
			}
			if !scope.global && len(scope.universityID) == 0 {
				httpx.WriteError(w, httpx.Forbidden("You do not have permission to perform this action."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func loadModeratorScope(ctx context.Context, q scopeQuerier, actorID string) (moderatorScope, error) {
	scope := moderatorScope{universityID: make(map[string]struct{})}
	var role string
	var active bool
	err := q.QueryRow(ctx,
		`SELECT "role", "isActive" FROM "User" WHERE "id" = $1 FOR SHARE`,
		actorID,
	).Scan(&role, &active)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !active {
		return scope, nil
	}
	if err != nil {
		return moderatorScope{}, err
	}
	if role == "MODERATOR" {
		scope.global = true
		return scope, nil
	}

	rows, err := q.Query(ctx, `
		SELECT "universityId"
		FROM "UniversityMembership"
		WHERE "userId" = $1
		  AND "status" = 'ACTIVE'
		  AND "role" IN ('STAFF', 'ADMIN', 'MODERATOR')
		FOR SHARE`, actorID)
	if err != nil {
		return moderatorScope{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var universityID string
		if err := rows.Scan(&universityID); err != nil {
			return moderatorScope{}, err
		}
		scope.universityID[universityID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return moderatorScope{}, err
	}
	return scope, nil
}

func (s moderatorScope) allowsUniversity(universityID string) bool {
	if s.global {
		return true
	}
	_, ok := s.universityID[universityID]
	return ok
}

func targetUniversityIDs(ctx context.Context, q scopeQuerier, targetType, targetID string) ([]string, error) {
	query := ""
	switch targetType {
	case "USER":
		query = `
			SELECT m."universityId"
			FROM "UniversityMembership" m
			JOIN "User" u ON u."id" = m."userId"
			WHERE m."userId" = $1 AND m."status" = 'ACTIVE' AND u."isActive" = true
			FOR SHARE OF m, u`
	case "POST":
		query = `SELECT "universityId" FROM "Post" WHERE "id" = $1`
	case "COMMENT":
		query = `SELECT p."universityId" FROM "Comment" c JOIN "Post" p ON p."id" = c."postId" WHERE c."id" = $1`
	case "COMMUNITY":
		query = `SELECT "universityId" FROM "Community" WHERE "id" = $1`
	case "EVENT":
		query = `SELECT "universityId" FROM "Event" WHERE "id" = $1`
	case "MESSAGE":
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported moderation target type %q", targetType)
	}

	rows, err := q.Query(ctx, query, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	universityIDs := make([]string, 0)
	for rows.Next() {
		var universityID string
		if err := rows.Scan(&universityID); err != nil {
			return nil, err
		}
		universityIDs = append(universityIDs, universityID)
	}
	return universityIDs, rows.Err()
}

func scopeCanModerateTarget(ctx context.Context, q scopeQuerier, scope moderatorScope, targetType, targetID string) (bool, error) {
	if scope.global {
		return true, nil
	}
	universityIDs, err := targetUniversityIDs(ctx, q, targetType, targetID)
	if err != nil {
		return false, err
	}
	for _, universityID := range universityIDs {
		if scope.allowsUniversity(universityID) {
			return true, nil
		}
	}
	return false, nil
}
