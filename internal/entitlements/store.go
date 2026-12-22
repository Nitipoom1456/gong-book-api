package entitlements

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
)

const lifetime = "lifetime"

const foreignKeyViolation = "23503"

var ErrUnknownUser = errors.New("unknown user")

type Store struct {
	queries *dbgen.Queries
}

func NewStore(db dbgen.DBTX) *Store {
	return &Store{dbgen.New(db)}
}

func (s *Store) IsPaid(ctx context.Context, userID uuid.UUID) (bool, error) {
	return s.queries.HasEntitlement(ctx, dbgen.HasEntitlementParams{UserID: userID, Name: lifetime})
}

func (s *Store) Grant(ctx context.Context, userID uuid.UUID) error {
	err := s.queries.GrantEntitlement(ctx, dbgen.GrantEntitlementParams{UserID: userID, Name: lifetime})
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok && failure.Code == foreignKeyViolation {
		return ErrUnknownUser
	}
	return err
}

func (s *Store) Revoke(ctx context.Context, userID uuid.UUID) error {
	return s.queries.RevokeEntitlement(ctx, dbgen.RevokeEntitlementParams{UserID: userID, Name: lifetime})
}
