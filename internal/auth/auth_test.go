package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
)

func newAccessTokens(t *testing.T, secret string) *AccessTokens {
	t.Helper()
	tokens, err := NewAccessTokens(secret)
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestAccessTokens(t *testing.T) {
	secret, wide := strings.Repeat("s", shortestSecret), strings.Repeat("w", 2*shortestSecret)
	tokens := newAccessTokens(t, secret)
	user := uuid.New()
	issued := time.Now()
	tokens.now = func() time.Time { return issued }
	token, err := tokens.Issue(user)
	if err != nil {
		t.Fatal(err)
	}

	tokens.now = func() time.Time { return issued.Add(AccessTokenLifetime - 2*time.Second) }
	if got, err := tokens.Authenticate(t.Context(), token); err != nil || got != user {
		t.Errorf("Authenticate = %v, %v, want %v", got, err, user)
	}
	tokens.now = func() time.Time { return issued.Add(AccessTokenLifetime + time.Second) }
	if _, err := tokens.Authenticate(t.Context(), token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("an expired token gave %v", err)
	}
	if _, err := newAccessTokens(t, strings.Repeat("x", shortestSecret)).Authenticate(t.Context(), token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("another secret gave %v", err)
	}

	forged := func(algorithm jose.SignatureAlgorithm, key string, claims jwt.Claims) string {
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: []byte(key)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		text, err := jwt.Signed(signer).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	later := jwt.NewNumericDate(time.Now().Add(time.Hour))
	fresh, wideTokens := newAccessTokens(t, secret), newAccessTokens(t, wide)
	for name, text := range map[string]string{
		"another audience":    forged(jose.HS256, secret, jwt.Claims{Issuer: issuer, Audience: jwt.Audience{"other"}, Subject: user.String(), Expiry: later}),
		"another issuer":      forged(jose.HS256, secret, jwt.Claims{Issuer: "other", Audience: jwt.Audience{issuer}, Subject: user.String(), Expiry: later}),
		"a subject not an id": forged(jose.HS256, secret, jwt.Claims{Issuer: issuer, Audience: jwt.Audience{issuer}, Subject: "ann", Expiry: later}),
		"nonsense":            "nonsense",
	} {
		if _, err := fresh.Authenticate(t.Context(), text); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s gave %v", name, err)
		}
	}
	otherAlgorithm := forged(jose.HS512, wide, jwt.Claims{Issuer: issuer, Audience: jwt.Audience{issuer}, Subject: user.String(), Expiry: later})
	if _, err := wideTokens.Authenticate(t.Context(), otherAlgorithm); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("another algorithm gave %v", err)
	}
}

func TestAShortSecretIsRefused(t *testing.T) {
	for _, secret := range []string{"", strings.Repeat("s", shortestSecret-1)} {
		if _, err := NewAccessTokens(secret); err == nil {
			t.Errorf("a secret of %d bytes was accepted", len(secret))
		}
	}
}

func TestAppleNeedsAllOfItsSettingsOrNone(t *testing.T) {
	if apple, err := NewApple(config.Apple{}, LiveProviders); apple != nil || err != nil {
		t.Errorf("no settings gave %v, %v", apple, err)
	}
	if _, err := NewApple(config.Apple{BundleID: "a"}, LiveProviders); err == nil {
		t.Error("half of the settings were accepted")
	}
	full := config.Apple{BundleID: "a", ServicesID: "b", RedirectURL: "c", TeamID: "d", KeyID: "e", PrivateKey: "f"}
	if _, err := NewApple(full, LiveProviders); err == nil {
		t.Error("a key that is not PEM was accepted")
	}
}
