package auth

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
)

const (
	AppleCallbackPath    = "/v1/auth/apple/callback"
	clientSecretLifetime = 5 * time.Minute
	largestAppleAnswer   = 64 << 10
)

type Apple struct {
	identities *identityVerifier
	settings   config.Apple
	providers  Providers
	signer     jose.Signer
	client     *http.Client
}

func NewApple(settings config.Apple, providers Providers) (*Apple, error) {
	if settings == (config.Apple{}) {
		return nil, nil
	}
	for name, value := range map[string]string{
		"APPLE_BUNDLE_ID":    settings.BundleID,
		"APPLE_SERVICES_ID":  settings.ServicesID,
		"APPLE_REDIRECT_URL": settings.RedirectURL,
		"APPLE_TEAM_ID":      settings.TeamID,
		"APPLE_KEY_ID":       settings.KeyID,
		"APPLE_PRIVATE_KEY":  settings.PrivateKey,
	} {
		if value == "" {
			return nil, fmt.Errorf("%s is missing: Sign in with Apple needs all of its settings, or none", name)
		}
	}
	block, _ := pem.Decode([]byte(strings.ReplaceAll(settings.PrivateKey, `\n`, "\n")))
	if block == nil {
		return nil, errors.New("APPLE_PRIVATE_KEY is not a PEM file")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("APPLE_PRIVATE_KEY: %w", err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{
		Algorithm: jose.ES256,
		Key:       jose.JSONWebKey{Key: key, KeyID: settings.KeyID},
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("APPLE_PRIVATE_KEY: %w", err)
	}
	return &Apple{
		identities: newIdentityVerifier(appleIssuer, providers.AppleKeys, []string{settings.BundleID, settings.ServicesID}),
		settings:   settings,
		providers:  providers,
		signer:     signer,
		client:     &http.Client{Timeout: providerTimeout},
	}, nil
}

func (a *Apple) exchange(ctx context.Context, clientID, code string) (refreshToken string, err error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}}
	if clientID == a.settings.ServicesID {
		form.Set("redirect_uri", a.settings.RedirectURL)
	}
	answer, err := a.post(ctx, a.providers.AppleToken, clientID, form)
	if err != nil {
		return "", err
	}
	var tokens struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(answer, &tokens); err != nil {
		return "", err
	}
	if tokens.RefreshToken == "" {
		return "", errors.New("apple sent no refresh token")
	}
	return tokens.RefreshToken, nil
}

func (a *Apple) Revoke(ctx context.Context, clientID, refreshToken string) error {
	_, err := a.post(ctx, a.providers.AppleRevoke, clientID, url.Values{
		"token":           {refreshToken},
		"token_type_hint": {"refresh_token"},
	})
	return err
}

func (a *Apple) post(ctx context.Context, endpoint, clientID string, form url.Values) (answer []byte, err error) {
	secret, err := a.clientSecret(clientID)
	if err != nil {
		return nil, err
	}
	form.Set("client_id", clientID)
	form.Set("client_secret", secret)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := a.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	answer, err = io.ReadAll(io.LimitReader(response.Body, largestAppleAnswer))
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusOK {
		return answer, nil
	}
	var refusal struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(answer, &refusal)
	if refusal.Error == "invalid_grant" {
		return nil, fmt.Errorf("%w: apple refused the authorization code", ErrInvalidToken)
	}
	return nil, fmt.Errorf("apple answered %d %q", response.StatusCode, refusal.Error)
}

func (a *Apple) clientSecret(clientID string) (string, error) {
	now := time.Now()
	return jwt.Signed(a.signer).Claims(map[string]any{
		"iss": a.settings.TeamID,
		"iat": now.Unix(),
		"exp": now.Add(clientSecretLifetime).Unix(),
		"aud": appleIssuer,
		"sub": clientID,
	}).Serialize()
}

func AppleCallback(androidPackage string) gin.HandlerFunc {
	return func(c *gin.Context) {
		answer := url.Values{}
		for _, name := range []string{"code", "id_token", "state", "user", "error"} {
			if value := c.PostForm(name); value != "" {
				answer.Set(name, value)
			}
		}
		c.Redirect(http.StatusTemporaryRedirect,
			"intent://callback?"+answer.Encode()+"#Intent;package="+androidPackage+";scheme=signinwithapple;end")
	}
}
