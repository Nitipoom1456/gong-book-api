package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
)

const uniqueViolation = "23505"

var (
	ErrUnknownUser   = errors.New("this user does not exist")
	ErrSignInTaken   = errors.New("this sign-in has an account of its own")
	ErrAlreadyLinked = errors.New("this account has another sign-in from the same provider")
)

func (s *Sessions) LinkApple(ctx context.Context, userID uuid.UUID, idToken, code string, nonce *string) (api.User, error) {
	who, err := s.verifyApple(ctx, idToken, code, nonce)
	if err != nil {
		return api.User{}, err
	}
	return s.link(ctx, userID, who, code)
}

func (s *Sessions) LinkGoogle(ctx context.Context, userID uuid.UUID, idToken string, nonce *string) (api.User, error) {
	who, err := s.verifyGoogle(ctx, idToken, nonce)
	if err != nil {
		return api.User{}, err
	}
	return s.link(ctx, userID, who, "")
}

func (s *Sessions) link(ctx context.Context, userID uuid.UUID, who dbgen.SignIn, appleCode string) (user api.User, err error) {
	who.UserID = userID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := dbgen.New(tx)
		if _, err := queries.LockUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownUser
		} else if err != nil {
			return err
		}
		if err := s.addSignIn(ctx, queries, who, appleCode); err != nil {
			return err
		}
		signIns, err := queries.ListSignIns(ctx, userID)
		user = Describe(userID, signIns)
		return err
	})
	return user, err
}

func (s *Sessions) addSignIn(ctx context.Context, queries *dbgen.Queries, who dbgen.SignIn, appleCode string) error {
	inTheWay, err := queries.FindSignInsInTheWay(ctx, dbgen.FindSignInsInTheWayParams{
		Provider: who.Provider, Subject: who.Subject, UserID: who.UserID,
	})
	if err != nil {
		return err
	}
	if len(inTheWay) > 0 {
		switch found := inTheWay[0]; {
		case found.UserID != who.UserID:
			return ErrSignInTaken
		case found.Subject != who.Subject:
			return ErrAlreadyLinked
		default:
			return nil
		}
	}
	if who.Provider == providerApple {
		if who, err = s.withAppleToken(ctx, who, appleCode); err != nil {
			return err
		}
	}
	err = queries.AddSignIn(ctx, dbgen.AddSignInParams(who))
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok && failure.Code == uniqueViolation {
		return ErrSignInTaken
	}
	return err
}

func Describe(userID uuid.UUID, signIns []dbgen.SignIn) api.User {
	providers := make([]api.SignInProvider, len(signIns))
	for i, signIn := range signIns {
		providers[i] = api.SignInProvider(signIn.Provider)
	}
	return api.User{ID: userID, Providers: providers}
}
