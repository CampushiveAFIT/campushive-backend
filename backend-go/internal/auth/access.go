package auth

import (
	"context"
	"errors"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/identity"

	"github.com/jackc/pgx/v5"
)

// ActiveAccountVerifier verifies JWT validity and rejects principals whose
// account is no longer active. The database lookup is intentional: it makes
// suspension effective immediately instead of waiting for access-token expiry.
type ActiveAccountVerifier struct {
	verifier identity.Verifier
	db       *database.DB
}

func NewActiveAccountVerifier(verifier identity.Verifier, db *database.DB) *ActiveAccountVerifier {
	return &ActiveAccountVerifier{verifier: verifier, db: db}
}

func (v *ActiveAccountVerifier) VerifyAccessToken(raw string) (identity.Principal, error) {
	principal, err := v.verifier.VerifyAccessToken(raw)
	if err != nil {
		return identity.Principal{}, err
	}
	if v.db == nil {
		return identity.Principal{}, identity.ErrInvalidToken
	}

	var isActive bool
	err = v.db.Pool.QueryRow(context.Background(),
		`SELECT "isActive" FROM "User" WHERE "id" = $1`, principal.Subject,
	).Scan(&isActive)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !isActive {
		return identity.Principal{}, identity.ErrInvalidToken
	}
	if err != nil {
		return identity.Principal{}, identity.ErrInvalidToken
	}
	return principal, nil
}
