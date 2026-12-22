package users

import (
	"context"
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

type Option func(*Service)

func WithMediaPublicBase(base string) Option {
	return func(s *Service) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base != "" {
			s.mediaBase = base
		}
	}
}

func WithMediaCleanupRetention(retention time.Duration) Option {
	return func(s *Service) {
		s.cleanupRetention = retention
	}
}

type Service struct {
	db               *database.DB
	now              func() time.Time
	mediaBase        string
	cleanupRetention time.Duration
}

func NewService(db *database.DB, opts ...Option) *Service {
	s := &Service{
		db:               db,
		now:              time.Now,
		mediaBase:        "http://localhost:3000/api/v1/media-files",
		cleanupRetention: 24 * time.Hour,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *Service) Me(ctx context.Context, userID string) (SafeUser, error) {
	user, err := ScanUser(s.db.Pool.QueryRow(ctx, `SELECT `+UserColumns+` FROM "User" WHERE "id" = $1`, userID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SafeUser{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
		}
		return SafeUser{}, fmt.Errorf("lookup user: %w", err)
	}
	if !user.IsActive {
		return SafeUser{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
	}
	return ToSafeUser(user), nil
}

func (s *Service) UpdateProfile(ctx context.Context, userID string, update ProfileUpdate) (SafeUser, error) {
	if update.empty() {
		return s.Me(ctx, userID)
	}
	if update.DisplayName.Present && update.DisplayName.Null {
		return SafeUser{}, httpx.Internal(errors.New("displayName may not be null"))
	}
	if update.AvatarURL.Present && update.AvatarMediaID.Present {
		return SafeUser{}, httpx.ValidationMessage("avatarUrl and avatarMediaId may not be combined.")
	}
	if update.AvatarMediaID.Present && !update.AvatarMediaID.Null {
		if _, err := uuid.Parse(strings.TrimSpace(update.AvatarMediaID.Text)); err != nil {
			return SafeUser{}, httpx.ValidationMessage("avatarMediaId must be a UUID.")
		}
		update.AvatarMediaID.Text = strings.TrimSpace(update.AvatarMediaID.Text)
	}

	// Username validation: format, reserved names, uniqueness.
	if update.Username.Present {
		if update.Username.Null {
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "username may not be null")
		}
		trimmed := strings.TrimSpace(update.Username.Text)
		if trimmed == "" {
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "username must not be empty")
		}
		if !usernamePattern.MatchString(trimmed) {
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "username must be 3-30 lowercase alphanumeric characters, underscores or dashes, and start/end with alphanumeric")
		}
		raw := strings.ToLower(trimmed)
		if reservedUsernames[raw] {
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "username is reserved")
		}
		var existingID string
		err := s.db.Pool.QueryRow(ctx,
			`SELECT "id" FROM "User" WHERE lower("username") = $1 AND "id" != $2`,
			raw, userID).Scan(&existingID)
		if err == nil {
			return SafeUser{}, httpx.NewError(http.StatusConflict, httpx.CodeConflict, "username is already taken")
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return SafeUser{}, fmt.Errorf("check username uniqueness: %w", err)
		}
		update.Username = UpdateValue{Present: true, Text: raw}
	}
	if update.MessagingPrivacy.Present {
		if update.MessagingPrivacy.Null {
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "messagingPrivacy may not be null")
		}
		switch MessagingPrivacy(update.MessagingPrivacy.Text) {
		case MessagingPrivacyAnyone, MessagingPrivacyFollowers, MessagingPrivacyUniversity:
		default:
			return SafeUser{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "messagingPrivacy must be ANYONE, FOLLOWERS, or UNIVERSITY")
		}
	}

	now := s.now()
	var result User
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		avatarChange := update.AvatarURL.Present || update.AvatarMediaID.Present
		var oldMediaID *string
		if avatarChange {
			err := tx.QueryRow(ctx, `SELECT "avatarMediaId" FROM "User" WHERE "id" = $1 FOR UPDATE`, userID).Scan(&oldMediaID)
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
			}
			if err != nil {
				return fmt.Errorf("lock user avatar: %w", err)
			}
		}
		if update.AvatarMediaID.Present {
			if update.AvatarMediaID.Null {
				update.AvatarURL = UpdateValue{Present: true, Null: true}
			} else {
				var outputKey *string
				err := tx.QueryRow(ctx, `
					SELECT "outputKey" FROM "MediaAsset"
					WHERE "id" = $1 AND "ownerId" = $2 AND "purpose" = 'AVATAR'
					  AND "status" = 'READY' AND "outputKey" IS NOT NULL AND "purgedAt" IS NULL
					FOR UPDATE`, update.AvatarMediaID.Text, userID).Scan(&outputKey)
				if errors.Is(err, pgx.ErrNoRows) || outputKey == nil {
					return httpx.ValidationMessage("avatarMediaId must reference a READY avatar upload owned by the current user.")
				}
				if err != nil {
					return fmt.Errorf("resolve avatar media: %w", err)
				}
				update.AvatarURL = UpdateValue{Present: true, Text: s.mediaBase + "/" + *outputKey}
			}
		}

		sets := make([]string, 0, 7)
		args := make([]any, 0, 7)
		if update.DisplayName.Present {
			args = append(args, nullableTrim(update.DisplayName.Text))
			sets = append(sets, fmt.Sprintf(`"displayName" = $%d`, len(args)))
		}
		if update.Bio.Present {
			args = append(args, update.Bio.pointer())
			sets = append(sets, fmt.Sprintf(`"bio" = $%d`, len(args)))
		}
		if update.AvatarURL.Present {
			args = append(args, update.AvatarURL.pointer())
			sets = append(sets, fmt.Sprintf(`"avatarUrl" = $%d`, len(args)))
		}
		if update.AvatarMediaID.Present {
			args = append(args, update.AvatarMediaID.pointer())
			sets = append(sets, fmt.Sprintf(`"avatarMediaId" = $%d`, len(args)))
		} else if update.AvatarURL.Present {
			args = append(args, nil)
			sets = append(sets, fmt.Sprintf(`"avatarMediaId" = $%d`, len(args)))
		}
		if update.Username.Present {
			args = append(args, update.Username.pointer())
			sets = append(sets, fmt.Sprintf(`"username" = $%d`, len(args)))
		}
		if update.MessagingPrivacy.Present {
			args = append(args, update.MessagingPrivacy.Text)
			sets = append(sets, fmt.Sprintf(`"messagingPrivacy" = $%d`, len(args)))
		}
		args = append(args, now)
		sets = append(sets, fmt.Sprintf(`"updatedAt" = $%d`, len(args)))
		args = append(args, userID)

		row := tx.QueryRow(ctx,
			`UPDATE "User" SET `+joinComma(sets)+` WHERE "id" = $`+fmt.Sprint(len(args))+` RETURNING `+UserColumns,
			args...)
		user, err := ScanUser(row)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
			}
			return fmt.Errorf("update profile: %w", err)
		}
		if avatarChange && oldMediaID != nil {
			var newMediaID *string
			if update.AvatarMediaID.Present && !update.AvatarMediaID.Null {
				value := update.AvatarMediaID.Text
				newMediaID = &value
			}
			if newMediaID == nil || *newMediaID != *oldMediaID {
				if err := media.ScheduleDeleteTx(ctx, tx, *oldMediaID, now, s.cleanupRetention); err != nil {
					return err
				}
			}
		}
		result = user
		return nil
	})
	if err != nil {
		return SafeUser{}, err
	}
	return ToSafeUser(result), nil
}

// SessionView is a refresh token (active session) belonging to the caller.
type SessionView struct {
	ID         string     `json:"id"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	Current    bool       `json:"current"`
}

// ListSessions returns all non-revoked refresh tokens for the user.
func (s *Service) ListSessions(ctx context.Context, userID string) ([]SessionView, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT "id", "expiresAt", "createdAt", "lastUsedAt", "revokedAt"
		FROM "RefreshToken"
		WHERE "userId" = $1 AND "revokedAt" IS NULL
		ORDER BY "createdAt" DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	var sessions []SessionView
	for rows.Next() {
		var s SessionView
		var lastUsedAt *time.Time
		if err := rows.Scan(&s.ID, &s.ExpiresAt, &s.CreatedAt, &lastUsedAt, &s.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		s.LastUsedAt = lastUsedAt
		s.Current = false
		sessions = append(sessions, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sessions: %w", err)
	}
	return sessions, nil
}

// RevokeSession revokes a single refresh token (session) belonging to the user.
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID string) error {
	tag, err := s.db.Pool.Exec(ctx, `
		UPDATE "RefreshToken" SET "revokedAt" = $1
		WHERE "id" = $2 AND "userId" = $3 AND "revokedAt" IS NULL`,
		s.now(), sessionID, userID)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Session not found.")
	}
	return nil
}

// DeactivateAccount soft-deactivates the user account and revokes all sessions.
func (s *Service) DeactivateAccount(ctx context.Context, userID string) error {
	return s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE "User" SET "isActive" = false, "updatedAt" = $1 WHERE "id" = $2`,
			s.now(), userID); err != nil {
			return fmt.Errorf("deactivate account: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE "RefreshToken" SET "revokedAt" = $1 WHERE "userId" = $2 AND "revokedAt" IS NULL`,
			s.now(), userID); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		return nil
	})
}

// UserPreferenceView is the account/privacy preferences projection.
type UserPreferenceView struct {
	UserID                 string    `json:"userId"`
	ProfileVisibility      string    `json:"profileVisibility"`
	MessagingPrivacy       string    `json:"messagingPrivacy"`
	FollowPrivacy          string    `json:"followPrivacy"`
	EmailDigestEnabled     bool      `json:"emailDigestEnabled"`
	MarketingEmailsEnabled bool      `json:"marketingEmailsEnabled"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

// GetPreferences returns the caller's preferences, creating defaults if none exist.
// messagingPrivacy is read from the User table (canonical source); the rest from UserPreference.
func (s *Service) GetPreferences(ctx context.Context, userID string) (UserPreferenceView, error) {
	var p struct {
		UserID                 string
		ProfileVisibility      string
		FollowPrivacy          string
		EmailDigestEnabled     bool
		MarketingEmailsEnabled bool
		CreatedAt              time.Time
		UpdatedAt              time.Time
	}
	err := s.db.Pool.QueryRow(ctx, `
		SELECT "userId", "profileVisibility", "followPrivacy",
		       "emailDigestEnabled", "marketingEmailsEnabled", "createdAt", "updatedAt"
		FROM "UserPreference" WHERE "userId" = $1`, userID).Scan(
		&p.UserID, &p.ProfileVisibility, &p.FollowPrivacy,
		&p.EmailDigestEnabled, &p.MarketingEmailsEnabled, &p.CreatedAt, &p.UpdatedAt,
	)
	if err == nil {
		var messagingPrivacy string
		if err := s.db.Pool.QueryRow(ctx, `SELECT "messagingPrivacy"::text FROM "User" WHERE "id" = $1`, userID).Scan(&messagingPrivacy); err != nil {
			return UserPreferenceView{}, fmt.Errorf("get messaging privacy: %w", err)
		}
		return UserPreferenceView{
			UserID:                 p.UserID,
			ProfileVisibility:      p.ProfileVisibility,
			MessagingPrivacy:       messagingPrivacy,
			FollowPrivacy:          p.FollowPrivacy,
			EmailDigestEnabled:     p.EmailDigestEnabled,
			MarketingEmailsEnabled: p.MarketingEmailsEnabled,
			CreatedAt:              p.CreatedAt,
			UpdatedAt:              p.UpdatedAt,
		}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return UserPreferenceView{}, fmt.Errorf("get preferences: %w", err)
	}
	now := s.now()
	if _, err := s.db.Pool.Exec(ctx, `
		INSERT INTO "UserPreference" ("userId","profileVisibility","followPrivacy","emailDigestEnabled","marketingEmailsEnabled","createdAt","updatedAt")
		VALUES ($1,'PUBLIC','ANYONE',true,false,$2,$2)`,
		userID, now); err != nil {
		return UserPreferenceView{}, fmt.Errorf("create default preferences: %w", err)
	}
	var messagingPrivacy string
	if err := s.db.Pool.QueryRow(ctx, `SELECT "messagingPrivacy"::text FROM "User" WHERE "id" = $1`, userID).Scan(&messagingPrivacy); err != nil {
		return UserPreferenceView{}, fmt.Errorf("get messaging privacy: %w", err)
	}
	return UserPreferenceView{
		UserID:                 userID,
		ProfileVisibility:      "PUBLIC",
		MessagingPrivacy:       messagingPrivacy,
		FollowPrivacy:          "ANYONE",
		EmailDigestEnabled:     true,
		MarketingEmailsEnabled: false,
		CreatedAt:              now,
		UpdatedAt:              now,
	}, nil
}

// UpdatePreferences updates the caller's account/privacy preferences.
func (s *Service) UpdatePreferences(ctx context.Context, userID string, prefs UserPreferenceView) (UserPreferenceView, error) {
	validVisibilities := map[string]bool{"PUBLIC": true, "UNIVERSITY": true, "FOLLOWERS": true, "PRIVATE": true}
	validFollow := map[string]bool{"ANYONE": true, "FOLLOWERS": true, "UNIVERSITY": true}

	if !validVisibilities[prefs.ProfileVisibility] {
		return UserPreferenceView{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "profileVisibility must be PUBLIC, UNIVERSITY, FOLLOWERS or PRIVATE")
	}
	if !validFollow[prefs.FollowPrivacy] {
		return UserPreferenceView{}, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "followPrivacy must be ANYONE, FOLLOWERS or UNIVERSITY")
	}

	now := s.now()
	_, err := s.db.Pool.Exec(ctx, `
		INSERT INTO "UserPreference" ("userId","profileVisibility","followPrivacy","emailDigestEnabled","marketingEmailsEnabled","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7,$7)
		ON CONFLICT ("userId") DO UPDATE SET
			"profileVisibility" = EXCLUDED."profileVisibility",
			"followPrivacy" = EXCLUDED."followPrivacy",
			"emailDigestEnabled" = EXCLUDED."emailDigestEnabled",
			"marketingEmailsEnabled" = EXCLUDED."marketingEmailsEnabled",
			"updatedAt" = EXCLUDED."updatedAt"`,
		userID, prefs.ProfileVisibility, prefs.FollowPrivacy,
		prefs.EmailDigestEnabled, prefs.MarketingEmailsEnabled, now)
	if err != nil {
		return UserPreferenceView{}, fmt.Errorf("update preferences: %w", err)
	}
	prefs.UpdatedAt = now
	return prefs, nil
}

// PublicUserView is a limited public profile projection.
type PublicUserView struct {
	ID                 string             `json:"id"`
	Username           *string            `json:"username,omitempty"`
	DisplayName        *string            `json:"displayName"`
	AvatarURL          *string            `json:"avatarUrl"`
	Bio                *string            `json:"bio"`
	Role               Role               `json:"role"`
	VerificationStatus VerificationStatus `json:"verificationStatus"`
	CreatedAt          time.Time          `json:"createdAt"`
}

// GetProfileForViewer returns a public profile respecting the target user's
// profileVisibility preference. ViewerID can be empty for unauthenticated requests.
func (s *Service) GetProfileForViewer(ctx context.Context, userID, viewerID string) (PublicUserView, error) {
	var u struct {
		ID                 string
		Username           *string
		DisplayName        *string
		AvatarURL          *string
		Bio                *string
		Role               Role
		VerificationStatus VerificationStatus
		CreatedAt          time.Time
	}
	err := s.db.Pool.QueryRow(ctx, `
		SELECT "id", "username", "displayName", "avatarUrl", "bio", "role",
		       "verificationStatus", "createdAt"
		FROM "User" WHERE "id" = $1 AND "isActive" = true`, userID).Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.AvatarURL, &u.Bio,
		&u.Role, &u.VerificationStatus, &u.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PublicUserView{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
		}
		return PublicUserView{}, fmt.Errorf("get public user: %w", err)
	}

	if viewerID == userID {
		return PublicUserView{
			ID:                 u.ID,
			Username:           u.Username,
			DisplayName:        u.DisplayName,
			AvatarURL:          u.AvatarURL,
			Bio:                u.Bio,
			Role:               u.Role,
			VerificationStatus: u.VerificationStatus,
			CreatedAt:          u.CreatedAt,
		}, nil
	}

	visibility := "PUBLIC"
	if viewerID != "" {
		var p string
		err := s.db.Pool.QueryRow(ctx, `
			SELECT "profileVisibility" FROM "UserPreference" WHERE "userId" = $1`, userID).Scan(&p)
		if err == nil {
			visibility = p
		}
	}

	allowed := false
	switch visibility {
	case "PUBLIC":
		allowed = true
	case "UNIVERSITY":
		if viewerID != "" {
			var count int
			err := s.db.Pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM "UniversityMembership" um1
				JOIN "UniversityMembership" um2 ON um2."universityId" = um1."universityId"
				WHERE um1."userId" = $1 AND um2."userId" = $2
				AND um1."status" = 'ACTIVE' AND um2."status" = 'ACTIVE'`, userID, viewerID).Scan(&count)
			if err == nil && count > 0 {
				allowed = true
			}
		}
	case "FOLLOWERS":
		if viewerID != "" {
			var count int
			err := s.db.Pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM "Follow" WHERE "followerId" = $1 AND "followingId" = $2`,
				viewerID, userID).Scan(&count)
			if err == nil && count > 0 {
				allowed = true
			}
		}
	case "PRIVATE":
		allowed = false
	}

	if !allowed {
		return PublicUserView{ID: u.ID}, nil
	}

	return PublicUserView{
		ID:                 u.ID,
		Username:           u.Username,
		DisplayName:        u.DisplayName,
		AvatarURL:          u.AvatarURL,
		Bio:                u.Bio,
		Role:               u.Role,
		VerificationStatus: u.VerificationStatus,
		CreatedAt:          u.CreatedAt,
	}, nil
}
