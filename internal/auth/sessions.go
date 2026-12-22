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
	queries *dbgen.Queries
	access  *AccessTokens
	apple   *Apple
	google  *Google
	now     func() time.Time
}

type Session struct {
	User         dbgen.User
	AccessToken  string
	RefreshToken string
}

func NewSessions(db dbgen.DBTX, access *AccessTokens, apple *Apple, google *Google) *Sessions {
	return &Sessions{dbgen.New(db), access, apple, google, time.Now}
}

func (s *Sessions) SignInWithApple(ctx context.Context, idToken, code string, nonce *string) (Session, error) {
	if s.apple == nil {
		return Session{}, ErrProviderOff
	}
	who, err := s.apple.identities.verify(ctx, idToken, nonce)
	if err != nil {
		return Session{}, err
	}
	if code == "" {
		return Session{}, fmt.Errorf("%w: the authorization code is empty", ErrInvalidToken)
	}
	refreshToken, err := s.apple.exchange(ctx, who.audience, code)
	if errors.Is(err, ErrInvalidToken) {
		return Session{}, err
	}
	if err != nil {
		return Session{}, errors.Join(ErrProviderUnavailable, err)
	}
	return s.start(ctx, dbgen.FindOrCreateUserParams{
		Provider:          providerApple,
		Subject:           who.subject,
		AppleClientID:     &who.audience,
		AppleRefreshToken: &refreshToken,
	})
}

func (s *Sessions) SignInWithGoogle(ctx context.Context, idToken string, nonce *string) (Session, error) {
	if s.google == nil {
		return Session{}, ErrProviderOff
	}
	who, err := s.google.identities.verify(ctx, idToken, nonce)
	if err != nil {
		return Session{}, err
	}
	return s.start(ctx, dbgen.FindOrCreateUserParams{Provider: providerGoogle, Subject: who.subject})
}

func (s *Sessions) start(ctx context.Context, user dbgen.FindOrCreateUserParams) (Session, error) {
	now := s.now()
	user.NewID = uuid.Must(uuid.NewV7())
	userID, err := s.queries.FindOrCreateUser(ctx, user)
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
	user, err := s.queries.GetUser(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	access, err := s.access.Issue(userID)
	if err != nil {
		return Session{}, err
	}
	return Session{user, access, token.String()}, nil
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
