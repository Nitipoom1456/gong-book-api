package server

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
)

const (
	bundleID     = "com.example.gong"
	servicesID   = "com.example.gong.web"
	googleClient = "google-client"
	nonce        = "random-text"
)

type claims = map[string]any

type provider struct {
	t          *testing.T
	key        *rsa.PrivateKey
	appleKey   *ecdsa.PrivateKey
	server     *httptest.Server
	mu         sync.Mutex
	exchanges  []url.Values
	revoked    []url.Values
	keysDown   bool
	tokenFails int
	revokeCode int
}

func newProvider(t *testing.T) *provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	appleKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{t: t, key: key, appleKey: appleKey, revokeCode: http.StatusOK}
	routes := http.NewServeMux()
	routes.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		if p.keysDown {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	routes.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		form := p.form(r)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.exchanges = append(p.exchanges, form)
		if p.tokenFails != 0 {
			w.WriteHeader(p.tokenFails)
			return
		}
		if form.Get("code") != "good-code" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"refresh_token":"apple-refresh-%d"}`, len(p.exchanges))
	})
	routes.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		form := p.form(r)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.revoked = append(p.revoked, form)
		w.WriteHeader(p.revokeCode)
	})
	p.server = httptest.NewServer(routes)
	t.Cleanup(p.server.Close)
	return p
}

func (p *provider) form(r *http.Request) url.Values {
	if err := r.ParseForm(); err != nil {
		p.t.Error(err)
	}
	secret, err := jwt.ParseSigned(r.PostForm.Get("client_secret"), []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		p.t.Errorf("client secret: %v", err)
		return r.PostForm
	}
	got := claims{}
	if err := secret.Claims(p.appleKey.Public(), &got); err != nil {
		p.t.Errorf("client secret: %v", err)
	}
	if got["iss"] != "TEAM" || got["aud"] != "https://appleid.apple.com" || got["sub"] != r.PostForm.Get("client_id") || secret.Headers[0].KeyID != "KEY" {
		p.t.Errorf("client secret = %v, headers %v", got, secret.Headers)
	}
	return r.PostForm
}

func (p *provider) token(issuer, audience, subject string, changes claims) string {
	return p.signedBy(p.key, issuer, audience, subject, changes)
}

func (p *provider) signedBy(key crypto.Signer, issuer, audience, subject string, changes claims) string {
	p.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(nonce))
	content := claims{
		"iss": issuer, "aud": audience, "sub": subject, "nonce": hex.EncodeToString(sum[:]),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
	}
	maps.Copy(content, changes)
	token, err := jwt.Signed(signer).Claims(content).Serialize()
	if err != nil {
		p.t.Fatal(err)
	}
	return token
}

func (p *provider) apple() string {
	return p.token("https://appleid.apple.com", bundleID, "ann", nil)
}

func (p *provider) google(subject string) string {
	return p.token("https://accounts.google.com", googleClient, subject, nil)
}

func (p *provider) settings() config.Apple {
	p.t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(p.appleKey)
	if err != nil {
		p.t.Fatal(err)
	}
	return config.Apple{
		BundleID: bundleID, ServicesID: servicesID, RedirectURL: "https://api.example/callback", TeamID: "TEAM", KeyID: "KEY",
		PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	}
}

type client struct {
	t        *testing.T
	engine   *gin.Engine
	pool     *pgxpool.Pool
	provider *provider
	requests int
}

func newClient(t *testing.T) *client {
	t.Helper()
	pool, p := dbtest.New(t), newProvider(t)
	providers := auth.Providers{
		AppleKeys: p.server.URL + "/keys", GoogleKeys: p.server.URL + "/keys",
		AppleToken: p.server.URL + "/token", AppleRevoke: p.server.URL + "/revoke",
	}
	accessTokens, err := auth.NewAccessTokens(jwtSecret)
	if err != nil {
		t.Fatal(err)
	}
	apple, err := auth.NewApple(p.settings(), providers)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(Dependencies{
		Config: config.Config{Environment: config.Production, AndroidPackage: "com.example.gong"},
		Logger: log.New(io.Discard), Pool: pool, Authenticator: accessTokens, Apple: apple,
		Sessions: auth.NewSessions(pool, accessTokens, apple, auth.NewGoogle([]string{googleClient}, providers)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &client{t: t, engine: engine, pool: pool, provider: p}
}

func (c *client) send(ctx context.Context, address int, method, path, token string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(content))
	request.RemoteAddr = fmt.Sprintf("10.0.%d.%d:1", address/250, address%250)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	c.engine.ServeHTTP(response, request)
	return response
}

func (c *client) do(method, path, token string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	c.requests++
	return c.send(c.t.Context(), c.requests, method, path, token, body)
}

func (c *client) session(response *httptest.ResponseRecorder) api.Session {
	c.t.Helper()
	if response.Code != http.StatusOK {
		c.t.Fatalf("status = %d: %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		c.t.Errorf("Cache-Control = %q", got)
	}
	var session api.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		c.t.Fatal(err)
	}
	return session
}

func (c *client) appleSignIn(idToken, code string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, "/v1/auth/apple", "", claims{"idToken": idToken, "authorizationCode": code, "nonce": nonce})
}

func (c *client) googleSignIn(idToken string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, "/v1/auth/google", "", claims{"idToken": idToken, "nonce": nonce})
}

func (c *client) refresh(token string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, "/v1/auth/refresh", "", claims{"refreshToken": token})
}

func (c *client) count(query string, arguments ...any) (rows int) {
	c.t.Helper()
	if err := c.pool.QueryRow(c.t.Context(), query, arguments...).Scan(&rows); err != nil {
		c.t.Fatal(err)
	}
	return rows
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	c := newClient(t)

	first := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
	again := c.session(c.appleSignIn(c.provider.token("https://appleid.apple.com", servicesID, "ann", nil), "good-code"))
	google := c.session(c.googleSignIn(c.provider.google("ann")))

	if first.User.Provider != api.Apple || google.User.Provider != api.Google || first.ExpiresIn != 900 {
		t.Errorf("sessions = %+v and %+v", first, google)
	}
	if again.User != first.User {
		t.Errorf("signing in again gave %v, want %v", again.User, first.User)
	}
	if google.User.ID == first.User.ID {
		t.Error("the same subject at two providers became one user")
	}
	if got := c.provider.exchanges; got[0].Has("redirect_uri") || got[1].Get("redirect_uri") != "https://api.example/callback" {
		t.Errorf("redirect_uri must be sent only for the web flow: %v", got)
	}

	me := c.do(http.MethodGet, "/v1/me", first.AccessToken, nil)
	var user api.User
	if err := json.Unmarshal(me.Body.Bytes(), &user); err != nil || me.Code != http.StatusOK || user != first.User {
		t.Errorf("/v1/me = %d %s", me.Code, me.Body)
	}
	token, err := base64.RawURLEncoding.DecodeString(first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(token[len(uuid.UUID{}):])
	if c.count("SELECT count(*) FROM sessions WHERE current_hash = $1", hash[:]) != 1 {
		t.Error("the refresh token is not stored as its SHA-256")
	}
}

func TestSignInRefuses(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://accounts.google.com"
	for name, token := range map[string]string{
		"nothing":                  "",
		"something else":           "not.a.token",
		"another app's token":      c.provider.token(issuer, "another-app", "ann", nil),
		"another issuer":           c.provider.token("https://evil.example", googleClient, "ann", nil),
		"an Apple token":           c.provider.apple(),
		"another key":              c.provider.signedBy(stranger, issuer, googleClient, "ann", nil),
		"an expired token":         c.provider.token(issuer, googleClient, "ann", claims{"exp": time.Now().Add(-time.Minute).Unix()}),
		"another nonce":            c.provider.token(issuer, googleClient, "ann", claims{"nonce": "other"}),
		"a token without a nonce":  c.provider.token(issuer, googleClient, "ann", claims{"nonce": nil}),
		"a token without a person": c.provider.token(issuer, googleClient, "", nil),
	} {
		t.Run(name, func(t *testing.T) {
			expectProblem(t, c.googleSignIn(token), http.StatusUnauthorized, "about:blank")
		})
	}
	t.Run("a nonce that was left out", func(t *testing.T) {
		expectProblem(t, c.do(http.MethodPost, "/v1/auth/google", "", claims{"idToken": c.provider.google("ann"), "nonce": nil}), http.StatusUnauthorized, "about:blank")
	})
	t.Run("a missing Apple code", func(t *testing.T) {
		expectProblem(t, c.appleSignIn(c.provider.apple(), ""), http.StatusUnauthorized, "about:blank")
		if len(c.provider.exchanges) != 0 {
			t.Error("Apple was asked about an empty code")
		}
	})
	t.Run("a used Apple code", func(t *testing.T) {
		expectProblem(t, c.appleSignIn(c.provider.apple(), "used-code"), http.StatusUnauthorized, "about:blank")
	})
	t.Run("while Apple is down", func(t *testing.T) {
		c.provider.tokenFails = http.StatusServiceUnavailable
		expectProblem(t, c.appleSignIn(c.provider.apple(), "good-code"), http.StatusBadGateway, "about:blank")
	})
	t.Run("a body that is too large", func(t *testing.T) {
		expectProblem(t, c.googleSignIn(strings.Repeat("a", smallBodyLimit)), http.StatusRequestEntityTooLarge, "about:blank")
	})
	if users := c.count("SELECT count(*) FROM users"); users != 0 {
		t.Errorf("%d users were created", users)
	}
}

func TestSignInWhileTheKeysCannotBeFetched(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.provider.keysDown = true
	expectProblem(t, c.googleSignIn(c.provider.google("ann")), http.StatusBadGateway, "about:blank")
	expectProblem(t, c.appleSignIn(c.provider.apple(), "good-code"), http.StatusBadGateway, "about:blank")
	c.provider.keysDown = false
	c.session(c.googleSignIn(c.provider.google("ann")))
}

func TestProvidersThatAreNotSetUp(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)
	c := &client{t: t, engine: engine}
	expectProblem(t, c.googleSignIn("token"), http.StatusServiceUnavailable, "about:blank")
	expectProblem(t, c.appleSignIn("token", "code"), http.StatusServiceUnavailable, "about:blank")
}

func TestTwoFirstSignInsAtOnceMakeOneUser(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	token := c.provider.google("ann")
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			if got := c.send(t.Context(), i, http.MethodPost, "/v1/auth/google", "", claims{"idToken": token, "nonce": nonce}); got.Code != http.StatusOK {
				t.Errorf("sign-in = %d %s", got.Code, got.Body)
			}
		})
	}
	group.Wait()
	if users := c.count("SELECT count(*) FROM users"); users != 1 {
		t.Errorf("%d users, want 1", users)
	}
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	signIn := func() api.Session { return c.session(c.googleSignIn(c.provider.google("ann"))) }
	expectOver := func(t *testing.T, token string) {
		t.Helper()
		expectProblem(t, c.refresh(token), http.StatusUnauthorized, "about:blank")
	}

	t.Run("gives a new pair every time", func(t *testing.T) {
		first := signIn()
		second := c.session(c.refresh(first.RefreshToken))
		third := c.session(c.refresh(second.RefreshToken))
		if first.RefreshToken == second.RefreshToken || second.RefreshToken == third.RefreshToken {
			t.Error("a refresh token was not rotated")
		}
		if third.User != first.User {
			t.Errorf("user = %v, want %v", third.User, first.User)
		}
		if got := c.do(http.MethodGet, "/v1/me", third.AccessToken, nil).Code; got != http.StatusOK {
			t.Errorf("/v1/me = %d", got)
		}
	})

	t.Run("can be repeated when the answer was lost", func(t *testing.T) {
		first := signIn()
		c.session(c.refresh(first.RefreshToken))
		retried := c.session(c.refresh(first.RefreshToken))
		c.session(c.refresh(retried.RefreshToken))
	})

	t.Run("ends the session when an old token comes back", func(t *testing.T) {
		first := signIn()
		second := c.session(c.refresh(first.RefreshToken))
		third := c.session(c.refresh(second.RefreshToken))
		expectOver(t, first.RefreshToken)
		expectOver(t, third.RefreshToken)
	})

	t.Run("ends the session when a thief and the owner both refresh", func(t *testing.T) {
		stolen := signIn()
		owner := c.session(c.refresh(stolen.RefreshToken))
		thief := c.session(c.refresh(stolen.RefreshToken))
		expectOver(t, owner.RefreshToken)
		expectOver(t, thief.RefreshToken)
	})

	t.Run("leaves other devices alone", func(t *testing.T) {
		phone, tablet := signIn(), signIn()
		if got := c.do(http.MethodPost, "/v1/auth/logout", "", claims{"refreshToken": phone.RefreshToken}).Code; got != http.StatusNoContent {
			t.Fatalf("logout = %d", got)
		}
		expectOver(t, phone.RefreshToken)
		c.session(c.refresh(tablet.RefreshToken))
	})

	t.Run("stops after the session expires", func(t *testing.T) {
		session := signIn()
		if _, err := c.pool.Exec(t.Context(), "UPDATE sessions SET expires_at = now() - interval '1 second'"); err != nil {
			t.Fatal(err)
		}
		expectOver(t, session.RefreshToken)
		signIn()
		if left := c.count("SELECT count(*) FROM sessions WHERE expires_at <= now()"); left != 0 {
			t.Errorf("signing in kept %d expired sessions", left)
		}
	})

	t.Run("refuses text that is not a token", func(t *testing.T) {
		expectOver(t, "")
		expectOver(t, "nonsense")
	})
}

func TestLogoutCanBeRepeated(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	session := c.session(c.googleSignIn(c.provider.google("ann")))
	for _, token := range []string{session.RefreshToken, session.RefreshToken, "nonsense"} {
		if got := c.do(http.MethodPost, "/v1/auth/logout", "", claims{"refreshToken": token}); got.Code != http.StatusNoContent {
			t.Errorf("logout = %d %s", got.Code, got.Body)
		}
	}
}

func TestDeleteAccount(t *testing.T) {
	for name, appleAnswer := range map[string]int{"": http.StatusOK, " even when Apple refuses": http.StatusBadRequest} {
		t.Run("removes the user"+name, func(t *testing.T) {
			t.Parallel()
			c := newClient(t)
			c.provider.revokeCode = appleAnswer
			session := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
			other := c.session(c.googleSignIn(c.provider.google("bob")))
			for _, user := range []uuid.UUID{session.User.ID, other.User.ID} {
				if _, err := c.pool.Exec(t.Context(), "INSERT INTO entitlements (user_id, name) VALUES ($1, 'lifetime')", user); err != nil {
					t.Fatal(err)
				}
			}

			if got := c.do(http.MethodDelete, "/v1/me", session.AccessToken, nil); got.Code != http.StatusNoContent {
				t.Fatalf("delete = %d %s", got.Code, got.Body)
			}

			if got := c.provider.revoked; len(got) != 1 || got[0].Get("token") != "apple-refresh-1" || got[0].Get("client_id") != bundleID {
				t.Errorf("revoked = %v", got)
			}
			for table, column := range map[string]string{"users": "id", "sessions": "user_id", "entitlements": "user_id"} {
				if left := c.count("SELECT count(*) FROM "+table+" WHERE "+column+" = $1", session.User.ID); left != 0 {
					t.Errorf("%s kept %d rows", table, left)
				}
			}
			expectProblem(t, c.do(http.MethodGet, "/v1/me", session.AccessToken, nil), http.StatusUnauthorized, "about:blank")
			expectProblem(t, c.do(http.MethodDelete, "/v1/me", session.AccessToken, nil), http.StatusUnauthorized, "about:blank")
			expectProblem(t, c.refresh(session.RefreshToken), http.StatusUnauthorized, "about:blank")
			if got := c.do(http.MethodGet, "/v1/me", other.AccessToken, nil).Code; got != http.StatusOK {
				t.Errorf("the other user's /v1/me = %d", got)
			}
		})
	}
}

func TestAppleCallbackReturnsToTheApp(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)
	form := url.Values{"code": {"c#Intent;package=evil;end"}, "id_token": {"t"}, "state": {"s"}, "extra": {"x"}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, auth.AppleCallbackPath, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)

	want := "intent://callback?code=c%23Intent%3Bpackage%3Devil%3Bend&id_token=t&state=s#Intent;package=com.example.gong;scheme=signinwithapple;end"
	if got := response.Header().Get("Location"); response.Code != http.StatusTemporaryRedirect || got != want {
		t.Errorf("%d %s, want %s", response.Code, got, want)
	}
}
