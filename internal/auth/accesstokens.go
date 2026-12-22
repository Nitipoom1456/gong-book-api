package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

const (
	AccessTokenLifetime = 15 * time.Minute
	issuer              = "gong-book-api"
	shortestSecret      = 32
)

type AccessTokens struct {
	secret []byte
	signer jose.Signer
	now    func() time.Time
}

func NewAccessTokens(secret string) (*AccessTokens, error) {
	if len(secret) < shortestSecret {
		return nil, fmt.Errorf("JWT_SECRET has %d bytes, want at least %d", len(secret), shortestSecret)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: []byte(secret)}, nil)
	if err != nil {
		return nil, err
	}
	return &AccessTokens{[]byte(secret), signer, time.Now}, nil
}

func (a *AccessTokens) Issue(userID uuid.UUID) (string, error) {
	now := a.now()
	return jwt.Signed(a.signer).Claims(jwt.Claims{
		Issuer:   issuer,
		Audience: jwt.Audience{issuer},
		Subject:  userID.String(),
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(AccessTokenLifetime)),
	}).Serialize()
}

func (a *AccessTokens) Authenticate(_ context.Context, token string) (uuid.UUID, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil {
		return uuid.Nil, errors.Join(ErrInvalidToken, err)
	}
	var claims jwt.Claims
	if err := parsed.Claims(a.secret, &claims); err != nil {
		return uuid.Nil, errors.Join(ErrInvalidToken, err)
	}
	expected := jwt.Expected{Issuer: issuer, AnyAudience: jwt.Audience{issuer}, Time: a.now()}
	if err := claims.ValidateWithLeeway(expected, 0); err != nil {
		return uuid.Nil, errors.Join(ErrInvalidToken, err)
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, errors.Join(ErrInvalidToken, err)
	}
	return userID, nil
}
