package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
)

const (
	devToken  = "dev-secret"
	jwtSecret = "a-secret-that-is-only-used-in-tests"
)

type fakeAuthenticator map[string]uuid.UUID

func (f fakeAuthenticator) Authenticate(_ context.Context, token string) (uuid.UUID, error) {
	if token == "broken" {
		return uuid.Nil, io.ErrUnexpectedEOF
	}
	if id, ok := f[token]; ok {
		return id, nil
	}
	return uuid.Nil, auth.ErrInvalidToken
}

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func newEngine(t *testing.T, pool *pgxpool.Pool, authenticator auth.Authenticator, environment config.Environment) *gin.Engine {
	t.Helper()
	accessTokens, err := auth.NewAccessTokens(jwtSecret)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := New(Dependencies{
		Config:        config.Config{Environment: environment, DevToken: devToken, AndroidPackage: "com.example.gong"},
		Logger:        log.New(io.Discard),
		Pool:          pool,
		Authenticator: authenticator,
		Sessions:      auth.NewSessions(pool, accessTokens, nil, nil),
		Version:       api.Version{Version: "v1.2.3", Commit: "abc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	whoAmI := func(c *gin.Context) {
		id, _ := auth.UserID(c)
		c.String(http.StatusOK, id.String())
	}
	engine.GET("/v1/test", whoAmI)
	engine.GET("/v1/auth/test", whoAmI)
	engine.GET("/v1/sync/test", whoAmI)
	engine.GET("/v1/uploads/test", whoAmI)
	engine.GET("/v1/config/test", whoAmI)
	engine.GET("/panic", func(*gin.Context) { panic("boom") })
	return engine
}

func unreachable(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := db.Open(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func send(t *testing.T, engine http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func expectProblem(t *testing.T, response *httptest.ResponseRecorder, status int, kind string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d: %s", response.Code, status, response.Body)
	}
	if got := response.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
	var problem map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["type"] != kind || problem["status"] != float64(status) || problem["title"] != http.StatusText(status) {
		t.Errorf("problem = %v", problem)
	}
	if _, sent := problem["detail"]; !sent {
		t.Error("detail was left out instead of sent as null")
	}
	if id := response.Header().Get("X-Request-ID"); id == "" || problem["requestId"] != id {
		t.Errorf("requestId = %v, header = %q", problem["requestId"], id)
	}
}

func TestSystemRoutesWithoutADatabase(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)

	for path, want := range map[string]string{
		"/healthz": `{"status":"ok"}`,
		"/version": `{"commit":"abc","version":"v1.2.3"}`,
	} {
		response := send(t, engine, http.MethodGet, path)
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != want {
			t.Errorf("%s = %d %s, want 200 %s", path, response.Code, response.Body, want)
		}
	}
	expectProblem(t, send(t, engine, http.MethodGet, "/readyz"), http.StatusServiceUnavailable, "about:blank")
}

func TestEveryFailureIsAProblem(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{"good": uuid.New()}, config.Production)

	for _, test := range []struct {
		method, path, token string
		status              int
	}{
		{http.MethodGet, "/nowhere", "", http.StatusNotFound},
		{http.MethodGet, "/v1/nowhere", "", http.StatusNotFound},
		{http.MethodPost, "/healthz", "", http.StatusMethodNotAllowed},
		{http.MethodGet, "/panic", "", http.StatusInternalServerError},
		{http.MethodGet, "/v1/test", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/test", "Basic good", http.StatusUnauthorized},
		{http.MethodGet, "/v1/test", "Bearer ", http.StatusUnauthorized},
		{http.MethodGet, "/v1/test", "Bearer bad", http.StatusUnauthorized},
		{http.MethodGet, "/v1/test", "Bearer broken", http.StatusInternalServerError},
		{http.MethodGet, "/v1/sync/test", "", http.StatusUnauthorized},
		{http.MethodGet, "/v1/sync/test", "Bearer good", http.StatusInternalServerError},
	} {
		t.Run(test.method+" "+test.path+" "+test.token, func(t *testing.T) {
			expectProblem(t, send(t, engine, test.method, test.path, "Authorization", test.token), test.status, "about:blank")
		})
	}
}

func TestRequestID(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)

	if got := send(t, engine, http.MethodGet, "/healthz", "X-Request-ID", "from-the-app_1").Header().Get("X-Request-ID"); got != "from-the-app_1" {
		t.Errorf("a valid id became %q", got)
	}
	for _, invalid := range []string{"has space", strings.Repeat("a", 65)} {
		got := send(t, engine, http.MethodGet, "/healthz", "X-Request-ID", invalid).Header().Get("X-Request-ID")
		if _, err := uuid.Parse(got); err != nil {
			t.Errorf("%q became %q, want a new UUID", invalid, got)
		}
	}
}

func TestOnlyAuthRoutesAreRateLimited(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{"good": uuid.New()}, config.Production)

	for i := range authBurst {
		response := send(t, engine, http.MethodGet, "/v1/auth/test", "X-Forwarded-For", uuid.NewString())
		if response.Code != http.StatusOK {
			t.Fatalf("attempt %d = %d", i+1, response.Code)
		}
	}
	blocked := send(t, engine, http.MethodGet, "/v1/auth/test", "X-Forwarded-For", "203.0.113.7")
	expectProblem(t, blocked, http.StatusTooManyRequests, "about:blank")
	if blocked.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After header")
	}
	if got := send(t, engine, http.MethodGet, "/v1/test", "Authorization", "Bearer good").Code; got != http.StatusOK {
		t.Errorf("/v1/test = %d after auth was blocked", got)
	}
}

func TestPaidRoutesFollowTheEntitlement(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	user, other := dbtest.NewUser(t.Context(), t, pool), dbtest.NewUser(t.Context(), t, pool)
	engine := newEngine(t, pool, fakeAuthenticator{"user": user, "other": other}, config.Staging)
	dev := "/dev/entitlements/" + user.String()

	if got := send(t, engine, http.MethodGet, "/readyz").Code; got != http.StatusOK {
		t.Errorf("/readyz = %d", got)
	}
	expectFree := func(token string) {
		t.Helper()
		for _, path := range []string{"/v1/sync/test", "/v1/uploads/test"} {
			expectProblem(t, send(t, engine, http.MethodGet, path, "Authorization", "Bearer "+token), http.StatusForbidden, entitlements.TypeRequired)
		}
	}

	expectFree("user")
	if got := send(t, engine, http.MethodGet, "/v1/test", "Authorization", "Bearer user"); got.Code != http.StatusOK || got.Body.String() != user.String() {
		t.Errorf("/v1/test = %d %s", got.Code, got.Body)
	}

	for range 2 {
		if got := send(t, engine, http.MethodPost, dev, "X-Dev-Token", devToken).Code; got != http.StatusNoContent {
			t.Fatalf("grant = %d", got)
		}
	}
	if got := send(t, engine, http.MethodGet, "/v1/sync/test", "Authorization", "Bearer user"); got.Code != http.StatusOK || got.Body.String() != user.String() {
		t.Errorf("paid sync = %d %s", got.Code, got.Body)
	}
	expectFree("other")

	for range 2 {
		if got := send(t, engine, http.MethodDelete, dev, "X-Dev-Token", devToken).Code; got != http.StatusNoContent {
			t.Fatalf("revoke = %d", got)
		}
	}
	expectFree("user")
}

func TestDevRoutes(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	user := dbtest.NewUser(t.Context(), t, pool)
	staging := newEngine(t, pool, fakeAuthenticator{}, config.Staging)
	production := newEngine(t, pool, fakeAuthenticator{}, config.Production)

	for _, test := range []struct {
		name     string
		engine   http.Handler
		id       string
		token    string
		expected int
	}{
		{"not mounted in production", production, user.String(), devToken, http.StatusNotFound},
		{"without a token", staging, user.String(), "", http.StatusUnauthorized},
		{"with a wrong token", staging, user.String(), "guess", http.StatusUnauthorized},
		{"for an unknown user", staging, uuid.NewString(), devToken, http.StatusNotFound},
		{"for something that is not an id", staging, "me", devToken, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			expectProblem(t, send(t, test.engine, http.MethodPost, "/dev/entitlements/"+test.id, "X-Dev-Token", test.token), test.expected, "about:blank")
		})
	}
}
