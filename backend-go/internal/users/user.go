package users

import "time"

type Role string

const (
	RoleStudent         Role = "STUDENT"
	RoleStaff           Role = "STAFF"
	RoleModerator       Role = "MODERATOR"
	RoleUniversityAdmin Role = "UNIVERSITY_ADMIN"
)

type VerificationStatus string

type MessagingPrivacy string

const (
	MessagingPrivacyAnyone     MessagingPrivacy = "ANYONE"
	MessagingPrivacyFollowers  MessagingPrivacy = "FOLLOWERS"
	MessagingPrivacyUniversity MessagingPrivacy = "UNIVERSITY"
)

const (
	VerificationUnverified VerificationStatus = "UNVERIFIED"
	VerificationPending    VerificationStatus = "PENDING"
	VerificationVerified   VerificationStatus = "VERIFIED"
	VerificationRejected   VerificationStatus = "REJECTED"
)

// User is a row of the "User" table.
type User struct {
	ID                 string
	Email              string
	PasswordHash       string
	Username           *string
	DisplayName        *string
	AvatarURL          *string
	AvatarMediaID      *string
	Bio                *string
	Role               Role
	VerificationStatus VerificationStatus
	MessagingPrivacy   MessagingPrivacy
	IsActive           bool
	EmailVerifiedAt    *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// SafeUser is the public projection. passwordHash and isActive never leave the
// service layer, matching the NestJS SafeUser shape and field order.
type SafeUser struct {
	ID                 string             `json:"id"`
	Email              string             `json:"email"`
	Username           *string            `json:"username,omitempty"`
	DisplayName        *string            `json:"displayName"`
	AvatarURL          *string            `json:"avatarUrl"`
	Bio                *string            `json:"bio"`
	Role               Role               `json:"role"`
	VerificationStatus VerificationStatus `json:"verificationStatus"`
	MessagingPrivacy   MessagingPrivacy   `json:"messagingPrivacy"`
	EmailVerifiedAt    *time.Time         `json:"emailVerifiedAt"`
	CreatedAt          time.Time          `json:"createdAt"`
	UpdatedAt          time.Time          `json:"updatedAt"`
	AvatarMediaID      *string            `json:"avatarMediaId,omitempty"`
}

func ToSafeUser(user User) SafeUser {
	return SafeUser{
		ID:                 user.ID,
		Email:              user.Email,
		Username:           user.Username,
		DisplayName:        user.DisplayName,
		AvatarURL:          user.AvatarURL,
		Bio:                user.Bio,
		Role:               user.Role,
		VerificationStatus: user.VerificationStatus,
		MessagingPrivacy:   user.MessagingPrivacy,
		EmailVerifiedAt:    user.EmailVerifiedAt,
		CreatedAt:          user.CreatedAt,
		UpdatedAt:          user.UpdatedAt,
		AvatarMediaID:      user.AvatarMediaID,
	}
}

const UserColumns = `"id", "email", "passwordHash", "username", "displayName", "avatarUrl", "avatarMediaId", "bio", "role", "verificationStatus", "messagingPrivacy", "isActive", "emailVerifiedAt", "createdAt", "updatedAt"`

func ScanUser(row interface{ Scan(...any) error }) (User, error) {
	var user User
	err := row.Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.Username,
		&user.DisplayName,
		&user.AvatarURL,
		&user.AvatarMediaID,
		&user.Bio,
		&user.Role,
		&user.VerificationStatus,
		&user.MessagingPrivacy,
		&user.IsActive,
		&user.EmailVerifiedAt,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	return user, err
}
