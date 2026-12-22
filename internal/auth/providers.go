package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	appleIssuer     = "https://appleid.apple.com"
	googleIssuer    = "https://accounts.google.com"
	providerTimeout = 5 * time.Second
	keysNotFetched  = "failed to verify signature: fetching keys"
)

type Providers struct {
	AppleKeys   string
	AppleToken  string
	AppleRevoke string
	GoogleKeys  string
}

var LiveProviders = Providers{
	AppleKeys:   "https://appleid.apple.com/auth/keys",
	AppleToken:  "https://appleid.apple.com/auth/token",
	AppleRevoke: "https://appleid.apple.com/auth/revoke",
	GoogleKeys:  "https://www.googleapis.com/oauth2/v3/certs",
}

type identityVerifier struct {
	tokens    *oidc.IDTokenVerifier
	audiences []string
}

func newIdentityVerifier(issuer, keys string, audiences []string) *identityVerifier {
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: providerTimeout})
	return &identityVerifier{
		tokens:    oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, keys), &oidc.Config{SkipClientIDCheck: true}),
		audiences: audiences,
	}
}

type identity struct {
	subject  string
	audience string
}

func (v *identityVerifier) verify(ctx context.Context, idToken string, nonce *string) (identity, error) {
	token, err := v.tokens.Verify(ctx, idToken)
	if err != nil && strings.HasPrefix(err.Error(), keysNotFetched) {
		return identity{}, errors.Join(ErrProviderUnavailable, err)
	}
	if err != nil {
		return identity{}, errors.Join(ErrInvalidToken, err)
	}
	audience := slices.IndexFunc(v.audiences, func(ours string) bool {
		return ours != "" && slices.Contains(token.Audience, ours)
	})
	if audience < 0 {
		return identity{}, fmt.Errorf("%w: it was issued for %q", ErrInvalidToken, token.Audience)
	}
	if token.Subject == "" {
		return identity{}, fmt.Errorf("%w: it has no subject", ErrInvalidToken)
	}
	if token.Nonce != hashedNonce(nonce) {
		return identity{}, fmt.Errorf("%w: the nonce does not match", ErrInvalidToken)
	}
	return identity{token.Subject, v.audiences[audience]}, nil
}

func hashedNonce(nonce *string) string {
	if nonce == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(*nonce))
	return hex.EncodeToString(sum[:])
}

type Google struct {
	identities *identityVerifier
}

func NewGoogle(clientIDs []string, providers Providers) *Google {
	if len(clientIDs) == 0 {
		return nil
	}
	return &Google{newIdentityVerifier(googleIssuer, providers.GoogleKeys, clientIDs)}
}
