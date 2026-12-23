package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
)

const (
	sessionLifetime = 180 * 24 * time.Hour
	secretLength    = 32
	providerApple   = "apple"
	providerGoogle  = "google"
)

var (
	ErrProviderOff         = errors.New("this provider is not set up")
	ErrProviderUnavailable = errors.New("the provider cannot be reached")
)

type Sessions struct {
	pool    *pgxpool.Pool
	queries *dbgen.Queries
	access  *AccessTokens
	apple   *Apple
	google  *Google
	now     func() time.Time
}

type Session struct {
	User         api.User
	AccessToken  string
	RefreshToken string
}

func NewSessions(pool *pgxpool.Pool, access *AccessTokens, apple *Apple, google *Google) *Sessions {
	return &Sessions{pool, dbgen.New(pool), access, apple, google, time.Now}
}

func (s *Sessions) SignInWithApple(ctx context.Context, idToken, code string, nonce *string) (Session, error) {
	who, err := s.verifyApple(ctx, idToken, code, nonce)
	if err != nil {
		return Session{}, err
	}
	if who, err = s.withAppleToken(ctx, who, code); err != nil {
		return Session{}, err
	}
	return s.start(ctx, who)
}

func (s *Sessions) SignInWithGoogle(ctx context.Context, idToken string, nonce *string) (Session, error) {
	who, err := s.verifyGoogle(ctx, idToken, nonce)
	if err != nil {
		return Session{}, err
	}
	return s.start(ctx, who)
}

func (s *Sessions) verifyApple(ctx context.Context, idToken, code string, nonce *string) (dbgen.SignIn, error) {
	if s.apple == nil {
		return dbgen.SignIn{}, ErrProviderOff
	}
	who, err := s.apple.identities.verify(ctx, idToken, nonce)
	if err != nil {
		return dbgen.SignIn{}, err
	}
	if code == "" {
		return dbgen.SignIn{}, fmt.Errorf("%w: the authorization code is empty", ErrInvalidToken)
	}
	return dbgen.SignIn{Provider: providerApple, Subject: who.subject, AppleClientID: &who.audience}, nil
}

func (s *Sessions) withAppleToken(ctx context.Context, who dbgen.SignIn, code string) (dbgen.SignIn, error) {
	refreshToken, err := s.apple.exchange(ctx, *who.AppleClientID, code)
	if err != nil && !errors.Is(err, ErrInvalidToken) {
		err = errors.Join(ErrProviderUnavailable, err)
	}
	who.AppleRefreshToken = &refreshToken
	return who, err
}

func (s *Sessions) verifyGoogle(ctx context.Context, idToken string, nonce *string) (dbgen.SignIn, error) {
	if s.google == nil {
		return dbgen.SignIn{}, ErrProviderOff
	}
	who, err := s.google.identities.verify(ctx, idToken, nonce)
	return dbgen.SignIn{Provider: providerGoogle, Subject: who.subject}, err
}

func (s *Sessions) start(ctx context.Context, who dbgen.SignIn) (Session, error) {
	now := s.now()
	userID, err := s.queries.FindOrCreateUser(ctx, dbgen.FindOrCreateUserParams{
		NewID:             uuid.Must(uuid.NewV7()),
		Provider:          who.Provider,
		Subject:           who.Subject,
		AppleClientID:     who.AppleClientID,
		AppleRefreshToken: who.AppleRefreshToken,
	})
	if err != nil {
		return Session{}, err
	}
	if err := s.queries.DeleteExpiredSessions(ctx, dbgen.DeleteExpiredSessionsParams{UserID: userID, Now: now}); err != nil {
		return Session{}, err
	}
	token := newRefreshToken(uuid.New())
	if err := s.queries.StartSession(ctx, dbgen.StartSessionParams{
		UserID:      userID,
		ID:          token.session,
		CurrentHash: token.hash(),
		ExpiresAt:   now.Add(sessionLifetime),
	}); err != nil {
		return Session{}, err
	}
	return s.open(ctx, userID, token)
}

func (s *Sessions) Refresh(ctx context.Context, presented string) (Session, error) {
	token, err := parseRefreshToken(presented)
	if err != nil {
		return Session{}, err
	}
	now := s.now()
	next := newRefreshToken(token.session)
	userID, err := s.queries.RotateSession(ctx, dbgen.RotateSessionParams{
		ID:            token.session,
		PresentedHash: token.hash(),
		NextHash:      next.hash(),
		ExpiresAt:     now.Add(sessionLifetime),
		Now:           now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, errors.Join(ErrInvalidToken, s.queries.EndSession(ctx, token.session))
	}
	if err != nil {
		return Session{}, err
	}
	return s.open(ctx, userID, next)
}

func (s *Sessions) SignOut(ctx context.Context, presented string) error {
	token, err := parseRefreshToken(presented)
	if err != nil {
		return nil
	}
	return s.queries.EndSession(ctx, token.session)
}

func (s *Sessions) open(ctx context.Context, userID uuid.UUID, token refreshToken) (Session, error) {
	signIns, err := s.queries.ListSignIns(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	access, err := s.access.Issue(userID)
	if err != nil {
		return Session{}, err
	}
	return Session{Describe(userID, signIns), access, token.String()}, nil
}

type refreshToken struct {
	session uuid.UUID
	secret  [secretLength]byte
}

func newRefreshToken(session uuid.UUID) refreshToken {
	token := refreshToken{session: session}
	_, _ = rand.Read(token.secret[:])
	return token
}

func parseRefreshToken(text string) (refreshToken, error) {
	bytes, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(bytes) != len(uuid.UUID{})+secretLength {
		return refreshToken{}, fmt.Errorf("%w: it is not a refresh token", ErrInvalidToken)
	}
	var token refreshToken
	copy(token.secret[:], bytes[copy(token.session[:], bytes):])
	return token, nil
}

func (t refreshToken) String() string {
	return base64.RawURLEncoding.EncodeToString(append(t.session[:], t.secret[:]...))
}

func (t refreshToken) hash() []byte {
	sum := sha256.Sum256(t.secret[:])
	return sum[:]
}
