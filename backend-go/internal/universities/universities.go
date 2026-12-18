package universities

import "time"

// UniversityView is the public projection of a University row.
type UniversityView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Domain      *string   `json:"domain"`
	Description *string   `json:"description"`
	LogoURL     *string   `json:"logoUrl"`
	IsActive    bool      `json:"isActive"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// UniversityDetail is returned by GET /universities/:slug.
type UniversityDetail struct {
	UniversityView
	MemberCount    int `json:"memberCount"`
	CommunityCount int `json:"communityCount"`
}

// MembershipView is returned by campus identity endpoints.
type MembershipView struct {
	ID                 string         `json:"id"`
	Status             string         `json:"status"`
	Role               string         `json:"role"`
	VerificationStatus string         `json:"verificationStatus,omitempty"`
	MatricNumber       *string        `json:"matricNumber,omitempty"`
	University         UniversityView `json:"university"`
	CreatedAt          time.Time      `json:"createdAt"`
	UpdatedAt          time.Time      `json:"updatedAt"`
}

// VerificationHistoryEntry is a membership-scoped record of a verification status change.
type VerificationHistoryEntry struct {
	ID             string     `json:"id"`
	MembershipID   string     `json:"membershipId"`
	PreviousStatus string     `json:"previousStatus"`
	NewStatus      string     `json:"newStatus"`
	ActorID        string     `json:"actorId"`
	Reason         *string    `json:"reason,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// membershipRow is the internal DB shape of a UniversityMembership row.
type membershipRow struct {
	ID                 string
	UserID             string
	UniversityID       string
	Status             string
	Role               string
	VerificationStatus string
	MatricNumber       *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// verificationPersonnelRoles are the membership roles allowed to read and update
// verification status for a university.
var verificationPersonnelRoles = map[string]bool{"STAFF": true, "ADMIN": true}

// universityRow is the internal DB row shape.
type universityRow struct {
	ID          string
	Name        string
	Slug        string
	Domain      *string
	Description *string
	LogoURL     *string
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const universityColumns = `"id","name","slug","domain","description","logoUrl","isActive","createdAt","updatedAt"`

func scanUniversity(row interface{ Scan(...any) error }) (universityRow, error) {
	var u universityRow
	err := row.Scan(&u.ID, &u.Name, &u.Slug, &u.Domain, &u.Description, &u.LogoURL, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

func scanMembership(row interface{ Scan(...any) error }) (membershipRow, error) {
	var m membershipRow
	err := row.Scan(&m.ID, &m.UserID, &m.UniversityID, &m.Status, &m.Role, &m.VerificationStatus, &m.MatricNumber, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func toView(u universityRow) UniversityView {
	return UniversityView{
		ID:          u.ID,
		Name:        u.Name,
		Slug:        u.Slug,
		Domain:      u.Domain,
		Description: u.Description,
		LogoURL:     u.LogoURL,
		IsActive:    u.IsActive,
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
	}
}
