package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
)

const (
	taken         = "sign-ins/taken"
	alreadyLinked = "sign-ins/already-linked"
)

var both = []api.SignInProvider{api.Apple, api.Google}

func (c *client) linkApple(session api.Session, idToken, code string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, "/v1/me/sign-ins/apple", session.AccessToken, claims{"idToken": idToken, "authorizationCode": code, "nonce": nonce})
}

func (c *client) linkGoogle(session api.Session, idToken string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do(http.MethodPost, "/v1/me/sign-ins/google", session.AccessToken, claims{"idToken": idToken, "nonce": nonce})
}

func (c *client) expectUser(response *httptest.ResponseRecorder, id uuid.UUID, providers ...api.SignInProvider) {
	c.t.Helper()
	var user api.User
	if err := json.Unmarshal(response.Body.Bytes(), &user); err != nil || response.Code != http.StatusOK {
		c.t.Fatalf("%d %s", response.Code, response.Body)
	}
	if user.ID != id || !slices.Equal(user.Providers, providers) {
		c.t.Errorf("user = %v, want %v with %v", user, id, providers)
	}
}

func (c *client) signIns() (rows []string) {
	c.t.Helper()
	if err := c.pool.QueryRow(c.t.Context(),
		`SELECT array_agg(concat_ws(' ', user_id, provider, subject, apple_client_id, apple_refresh_token) ORDER BY provider, subject) FROM sign_ins`,
	).Scan(&rows); err != nil {
		c.t.Fatal(err)
	}
	return rows
}

func TestLinkingMakesBothSignInsReachOneAccount(t *testing.T) {
	t.Parallel()

	t.Run("Google first", func(t *testing.T) {
		c := newClient(t)
		google := c.session(c.googleSignIn(c.provider.google("ann")))
		if err := entitlements.NewStore(c.pool).Grant(t.Context(), google.User.ID); err != nil {
			t.Fatal(err)
		}
		c.expectUser(c.linkApple(google, c.provider.apple(), "good-code"), google.User.ID, both...)

		apple := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
		if apple.User.ID != google.User.ID || !slices.Equal(apple.User.Providers, both) {
			t.Errorf("Apple reached %v, want %v", apple.User, google.User.ID)
		}
		c.expectUser(c.do(http.MethodGet, "/v1/me", apple.AccessToken, nil), google.User.ID, both...)
		if got := c.do(http.MethodGet, "/v1/sync/piles", apple.AccessToken, nil).Code; got != http.StatusOK {
			t.Errorf("Lifetime bought with Google gave %d with Apple", got)
		}
		if users := c.count("SELECT count(*) FROM users"); users != 1 {
			t.Errorf("%d users, want 1", users)
		}
	})

	t.Run("Apple first", func(t *testing.T) {
		c := newClient(t)
		apple := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
		c.expectUser(c.linkGoogle(apple, c.provider.google("ann")), apple.User.ID, both...)
		if google := c.session(c.googleSignIn(c.provider.google("ann"))); google.User.ID != apple.User.ID {
			t.Errorf("Google reached %v, want %v", google.User.ID, apple.User.ID)
		}
	})
}

func TestLinkingAgainChangesNothing(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	session := c.session(c.googleSignIn(c.provider.google("ann")))
	c.expectUser(c.linkApple(session, c.provider.apple(), "good-code"), session.User.ID, both...)
	before := c.signIns()

	c.expectUser(c.linkApple(session, c.provider.apple(), "used-code"), session.User.ID, both...)
	c.expectUser(c.linkGoogle(session, c.provider.google("ann")), session.User.ID, both...)
	if after := c.signIns(); !slices.Equal(after, before) {
		t.Errorf("sign-ins = %v, want %v", after, before)
	}
}

func TestLinkingRefuses(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	google := c.session(c.googleSignIn(c.provider.google("ann")))
	apple := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
	const appleIssuer = "https://appleid.apple.com"
	before, exchanges := c.signIns(), len(c.provider.exchanges)

	t.Run("a sign-in that has an account", func(t *testing.T) {
		expectProblem(t, c.linkApple(google, c.provider.apple(), "good-code"), http.StatusConflict, taken)
		expectProblem(t, c.linkGoogle(apple, c.provider.google("ann")), http.StatusConflict, taken)
	})
	t.Run("a second one from the same provider", func(t *testing.T) {
		expectProblem(t, c.linkGoogle(google, c.provider.google("bob")), http.StatusConflict, alreadyLinked)
		expectProblem(t, c.linkApple(apple, c.provider.token(appleIssuer, bundleID, "bob", nil), "good-code"), http.StatusConflict, alreadyLinked)
	})
	if got := len(c.provider.exchanges); got != exchanges {
		t.Errorf("Apple was asked %d times about a refused link", got-exchanges)
	}
	t.Run("a token or code that is not valid", func(t *testing.T) {
		expectProblem(t, c.linkGoogle(apple, "nonsense"), http.StatusUnprocessableEntity, "about:blank")
		expectProblem(t, c.linkGoogle(apple, c.provider.token("https://accounts.google.com", googleClient, "eve", claims{"nonce": "other"})), http.StatusUnprocessableEntity, "about:blank")
		eve := c.provider.token(appleIssuer, bundleID, "eve", nil)
		expectProblem(t, c.linkApple(google, eve, ""), http.StatusUnprocessableEntity, "about:blank")
		expectProblem(t, c.linkApple(google, eve, "used-code"), http.StatusUnprocessableEntity, "about:blank")
	})
	t.Run("while Apple is down", func(t *testing.T) {
		c.provider.tokenFails = http.StatusServiceUnavailable
		defer func() { c.provider.tokenFails = 0 }()
		expectProblem(t, c.linkApple(google, c.provider.token(appleIssuer, bundleID, "eve", nil), "good-code"), http.StatusBadGateway, "about:blank")
	})
	t.Run("a person who is not signed in", func(t *testing.T) {
		expectProblem(t, c.linkApple(api.Session{}, c.provider.apple(), "good-code"), http.StatusUnauthorized, "about:blank")
		expectProblem(t, c.linkGoogle(api.Session{}, c.provider.google("eve")), http.StatusUnauthorized, "about:blank")
	})
	t.Run("a body that is too large", func(t *testing.T) {
		expectProblem(t, c.linkGoogle(apple, strings.Repeat("a", smallBodyLimit)), http.StatusRequestEntityTooLarge, "about:blank")
	})
	if after := c.signIns(); !slices.Equal(after, before) {
		t.Errorf("sign-ins = %v, want %v", after, before)
	}
	if len(c.provider.revoked) != 0 {
		t.Errorf("revoked = %v", c.provider.revoked)
	}
}

func TestDeletingTheOtherAccountFreesItsSignIn(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	keep := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
	byMistake := c.session(c.googleSignIn(c.provider.google("ann")))
	expectProblem(t, c.linkGoogle(keep, c.provider.google("ann")), http.StatusConflict, taken)

	if got := c.do(http.MethodDelete, "/v1/me", byMistake.AccessToken, nil).Code; got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	expectProblem(t, c.linkApple(byMistake, c.provider.apple(), "good-code"), http.StatusUnauthorized, "about:blank")
	c.expectUser(c.linkGoogle(keep, c.provider.google("ann")), keep.User.ID, both...)
}

func TestDeletingALinkedAccountRevokesApple(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	session := c.session(c.googleSignIn(c.provider.google("ann")))
	c.expectUser(c.linkApple(session, c.provider.apple(), "good-code"), session.User.ID, both...)

	if got := c.do(http.MethodDelete, "/v1/me", session.AccessToken, nil).Code; got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	if got := c.provider.revoked; len(got) != 1 || got[0].Get("token") != "apple-refresh-1" {
		t.Errorf("revoked = %v", got)
	}
	if left := c.count("SELECT count(*) FROM sign_ins"); left != 0 {
		t.Errorf("%d sign-ins are left", left)
	}
}

func TestLinkingAndSigningInAtOnceGiveTheSignInOneOwner(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	google := c.provider.google("bob")
	for i := range 10 {
		if _, err := c.pool.Exec(t.Context(), "DELETE FROM users"); err != nil {
			t.Fatal(err)
		}
		session := c.session(c.appleSignIn(c.provider.apple(), "good-code"))
		linked := make([]*httptest.ResponseRecorder, 4)
		var group sync.WaitGroup
		for j := range linked {
			address := 500 + i*10 + j
			group.Go(func() {
				linked[j] = c.send(t.Context(), address, http.MethodPost, "/v1/me/sign-ins/google", session.AccessToken, claims{"idToken": google, "nonce": nonce})
			})
		}
		group.Go(func() {
			if got := c.send(t.Context(), 509+i*10, http.MethodPost, "/v1/auth/google", "", claims{"idToken": google, "nonce": nonce}); got.Code != http.StatusOK {
				t.Errorf("sign-in = %d %s", got.Code, got.Body)
			}
		})
		group.Wait()

		wantUsers, wantStatus := 1, http.StatusOK
		if c.count("SELECT count(*) FROM sign_ins WHERE user_id = $1", session.User.ID) == 1 {
			wantUsers, wantStatus = 2, http.StatusConflict
		}
		for _, response := range linked {
			if response.Code != wantStatus {
				t.Errorf("link = %d %s, want %d", response.Code, response.Body, wantStatus)
			}
		}
		if users := c.count("SELECT count(*) FROM users"); users != wantUsers {
			t.Errorf("%d users, want %d", users, wantUsers)
		}
	}
}

func TestLinkingIsRateLimited(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)
	c := &client{t: t, engine: engine}
	for range authBurst {
		if got := c.send(t.Context(), 1, http.MethodPost, "/v1/me/sign-ins/google", "", claims{}).Code; got == http.StatusTooManyRequests {
			t.Fatal("limited too early")
		}
	}
	expectProblem(t, c.send(t.Context(), 1, http.MethodPost, "/v1/me/sign-ins/google", "", claims{}), http.StatusTooManyRequests, "about:blank")
}
