package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
)

const (
	webhookAuth   = "Bearer from-the-dashboard"
	revenueCatKey = "sk_test"
	owned         = `{"subscriber":{"entitlements":{"lifetime":{"expires_date":null}}}}`
	notOwned      = `{"subscriber":{"entitlements":{}}}`
)

type fakeStore struct {
	mu      sync.Mutex
	answers map[string]string
	status  int
	asked   []string
	before  func()
}

func (f *fakeStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, found := strings.CutPrefix(r.URL.Path, "/v1/subscribers/")
	if !found || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+revenueCatKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	f.asked = append(f.asked, id)
	answer, status, before := f.answers[id], f.status, f.before
	f.mu.Unlock()
	if before != nil {
		before()
	}
	if answer == "" {
		answer = notOwned
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, answer)
}

func (f *fakeStore) set(user uuid.UUID, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[user.String()] = answer
}

func (f *fakeStore) fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *fakeStore) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

type shop struct {
	*testing.T
	engine *gin.Engine
	pool   *pgxpool.Pool
	users  fakeAuthenticator
	store  *fakeStore
}

func newShop(t *testing.T, pool *pgxpool.Pool) shop {
	t.Helper()
	store := &fakeStore{answers: map[string]string{}, status: http.StatusOK}
	server := httptest.NewServer(store)
	t.Cleanup(server.Close)
	purchases, err := entitlements.NewRevenueCat(config.RevenueCat{SecretKey: revenueCatKey, WebhookAuth: webhookAuth}, pool, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	accessTokens, err := auth.NewAccessTokens(jwtSecret)
	if err != nil {
		t.Fatal(err)
	}
	users := fakeAuthenticator{}
	engine, err := New(Dependencies{
		Config: config.Config{Environment: config.Production, AndroidPackage: "com.example.gong"},
		Logger: log.New(io.Discard), Pool: pool, Authenticator: users, Purchases: purchases,
		Sessions: auth.NewSessions(pool, accessTokens, nil, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	return shop{t, engine, pool, users, store}
}

func (s shop) user() uuid.UUID {
	s.Helper()
	user := dbtest.NewUser(s.Context(), s.T, s.pool)
	s.users[user.String()] = user
	return user
}

func (s shop) post(path, authorization, body string) *httptest.ResponseRecorder {
	s.Helper()
	request := httptest.NewRequestWithContext(s.Context(), http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Authorization", authorization)
	response := httptest.NewRecorder()
	s.engine.ServeHTTP(response, request)
	return response
}

func (s shop) event(fields map[string]any) *httptest.ResponseRecorder {
	s.Helper()
	body, err := json.Marshal(map[string]any{"api_version": "1.0", "event": fields})
	if err != nil {
		s.Fatal(err)
	}
	return s.post(entitlements.WebhookPath, webhookAuth, string(body))
}

func (s shop) accepted(fields map[string]any) {
	s.Helper()
	if response := s.event(fields); response.Code != http.StatusOK {
		s.Fatalf("webhook = %d %s", response.Code, response.Body)
	}
}

func (s shop) expectPaid(user uuid.UUID, want bool) {
	s.Helper()
	paid, err := entitlements.NewStore(s.pool).IsPaid(s.Context(), user)
	if err != nil {
		s.Fatal(err)
	}
	if paid != want {
		s.Errorf("paid = %t, want %t", paid, want)
	}
}

func (s shop) refresh(user uuid.UUID) *httptest.ResponseRecorder {
	s.Helper()
	return s.post("/v1/me/entitlements/refresh", "Bearer "+user.String(), "")
}

func TestPurchaseEvents(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)

	t.Run("a purchase, the same event again, then a refund", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		bought := map[string]any{"id": "1", "type": "NON_RENEWING_PURCHASE", "app_user_id": user.String(), "original_app_user_id": user.String()}
		s.store.set(user, owned)
		s.accepted(bought)
		s.accepted(bought)
		s.expectPaid(user, true)
		if got := s.store.calls(); got != 2 {
			t.Errorf("asked RevenueCat %d times, want once for each event", got)
		}
		s.store.set(user, notOwned)
		s.accepted(map[string]any{"id": "2", "type": "CANCELLATION", "app_user_id": user.String()})
		s.expectPaid(user, false)
	})

	t.Run("an old event that comes late does not undo a newer one", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.set(user, notOwned)
		s.accepted(map[string]any{"id": "2", "type": "CANCELLATION", "app_user_id": user.String()})
		s.accepted(map[string]any{"id": "1", "type": "NON_RENEWING_PURCHASE", "app_user_id": user.String()})
		s.expectPaid(user, false)
	})

	t.Run("a transfer moves it", func(t *testing.T) {
		s := newShop(t, pool)
		from, to := s.user(), s.user()
		s.store.set(from, owned)
		s.accepted(map[string]any{"id": "1", "type": "NON_RENEWING_PURCHASE", "app_user_id": from.String()})
		s.store.set(from, notOwned)
		s.store.set(to, owned)
		s.accepted(map[string]any{
			"id": "2", "type": "TRANSFER", "transferred_from": []string{from.String()}, "transferred_to": []string{"$RCAnonymousID:1", to.String()},
		})
		s.expectPaid(from, false)
		s.expectPaid(to, true)
	})

	t.Run("a user named only among the aliases", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.set(user, owned)
		s.accepted(map[string]any{
			"id": "1", "type": "NON_RENEWING_PURCHASE", "app_user_id": "$RCAnonymousID:1", "aliases": []string{"$RCAnonymousID:1", user.String()},
		})
		s.expectPaid(user, true)
	})

	t.Run("nobody we know is accepted without asking RevenueCat", func(t *testing.T) {
		s := newShop(t, pool)
		for _, id := range []string{uuid.NewString(), "$RCAnonymousID:1", ""} {
			s.accepted(map[string]any{"id": "1", "type": "TEST", "app_user_id": id})
		}
		if got := s.store.calls(); got != 0 {
			t.Errorf("asked RevenueCat %d times", got)
		}
	})

	for name, broken := range map[string]func(s shop, user uuid.UUID){
		"RevenueCat is down":            func(s shop, _ uuid.UUID) { s.store.fail(http.StatusServiceUnavailable) },
		"RevenueCat refuses the key":    func(s shop, _ uuid.UUID) { s.store.fail(http.StatusUnauthorized) },
		"the answer is not JSON":        func(s shop, user uuid.UUID) { s.store.set(user, "<html>") },
		"the answer has no entitlement": func(s shop, user uuid.UUID) { s.store.set(user, `{"subscriber":{}}`) },
	} {
		t.Run(name+": still paid, and the event comes again", func(t *testing.T) {
			s := newShop(t, pool)
			user := s.user()
			s.store.set(user, owned)
			s.accepted(map[string]any{"id": "1", "type": "NON_RENEWING_PURCHASE", "app_user_id": user.String()})
			broken(s, user)
			expectProblem(t, s.event(map[string]any{"id": "2", "type": "RENEWAL", "app_user_id": user.String()}), http.StatusBadGateway, "about:blank")
			s.expectPaid(user, true)
		})
	}

	t.Run("one failure does not hold back the other user of a transfer", func(t *testing.T) {
		s := newShop(t, pool)
		from, to := s.user(), s.user()
		s.store.set(from, "<html>")
		s.store.set(to, owned)
		response := s.event(map[string]any{"id": "1", "type": "TRANSFER", "transferred_from": []string{from.String()}, "transferred_to": []string{to.String()}})
		expectProblem(t, response, http.StatusBadGateway, "about:blank")
		s.expectPaid(to, true)
	})

	t.Run("only RevenueCat may call it", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.set(user, owned)
		body := fmt.Sprintf(`{"event":{"id":"1","type":"NON_RENEWING_PURCHASE","app_user_id":%q}}`, user)
		for _, authorization := range []string{"", "Bearer guess", "Bearer " + user.String()} {
			expectProblem(t, s.post(entitlements.WebhookPath, authorization, body), http.StatusUnauthorized, "about:blank")
		}
		s.expectPaid(user, false)
		for _, body := range []string{"", "{}", "[]", `{"event":{"aliases":["` + strings.Repeat("a", smallBodyLimit) + `"],"type":"TEST"}}`} {
			expectProblem(t, s.post(entitlements.WebhookPath, webhookAuth, body), http.StatusBadRequest, "about:blank")
		}
	})
}

func TestRefreshEntitlements(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)

	for name, test := range map[string]struct {
		answer string
		paid   bool
	}{
		"bought":                {owned, true},
		"not bought":            {notOwned, false},
		"something else bought": {`{"subscriber":{"entitlements":{"other":{"expires_date":null}}}}`, false},
		"expired":               {`{"subscriber":{"entitlements":{"lifetime":{"expires_date":"2020-01-01T00:00:00Z"}}}}`, false},
		"expires in the future": {fmt.Sprintf(`{"subscriber":{"entitlements":{"lifetime":{"expires_date":%q}}}}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)), true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t, pool)
			user := s.user()
			s.store.set(user, test.answer)
			response := s.refresh(user)
			if want := fmt.Sprintf(`{"lifetime":%t}`, test.paid); response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != want {
				t.Errorf("refresh = %d %s, want %s", response.Code, response.Body, want)
			}
			s.expectPaid(user, test.paid)
		})
	}

	t.Run("a customer RevenueCat has just created", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.fail(http.StatusCreated)
		if response := s.refresh(user); response.Code != http.StatusOK {
			t.Errorf("refresh = %d %s", response.Code, response.Body)
		}
	})

	t.Run("RevenueCat is down", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.fail(http.StatusInternalServerError)
		expectProblem(t, s.refresh(user), http.StatusBadGateway, "about:blank")
	})

	t.Run("a slow old answer does not beat a newer one", func(t *testing.T) {
		s := newShop(t, pool)
		user := s.user()
		s.store.set(user, owned)
		reached, release := make(chan struct{}), make(chan struct{})
		var slow atomic.Bool
		s.store.before = func() {
			if slow.CompareAndSwap(false, true) {
				close(reached)
				<-release
			}
		}
		var both sync.WaitGroup
		both.Go(func() { s.refresh(user) })
		<-reached
		s.store.set(user, notOwned)
		both.Go(func() { s.refresh(user) })
		time.Sleep(300 * time.Millisecond)
		close(release)
		both.Wait()
		s.expectPaid(user, false)
	})

	t.Run("needs a live account, and not too often", func(t *testing.T) {
		s := newShop(t, pool)
		gone := uuid.New()
		s.users[gone.String()] = gone
		expectProblem(t, s.post("/v1/me/entitlements/refresh", "", ""), http.StatusUnauthorized, "about:blank")
		for range storeCheckBurst - 1 {
			expectProblem(t, s.refresh(gone), http.StatusUnauthorized, "about:blank")
		}
		expectProblem(t, s.refresh(gone), http.StatusTooManyRequests, "about:blank")
		if got := s.store.calls(); got != 0 {
			t.Errorf("asked RevenueCat %d times about an account that is gone", got)
		}
	})
}

func TestPurchasesNotSetUp(t *testing.T) {
	user := uuid.New()
	engine := newEngine(t, unreachable(t), fakeAuthenticator{"user": user}, config.Production)
	expectProblem(t, send(t, engine, http.MethodPost, entitlements.WebhookPath), http.StatusServiceUnavailable, "about:blank")
	expectProblem(t, send(t, engine, http.MethodPost, "/v1/me/entitlements/refresh", "Authorization", "Bearer user"), http.StatusServiceUnavailable, "about:blank")

	for _, half := range []config.RevenueCat{{SecretKey: "sk"}, {WebhookAuth: "secret"}} {
		if _, err := entitlements.NewRevenueCat(half, nil, ""); err == nil {
			t.Errorf("%+v was accepted", half)
		}
	}
}
