package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
)

const storesPath = "/v1/config/stores"

func listStores(t *testing.T, engine *gin.Engine, headers ...string) []map[string]any {
	t.Helper()
	response := send(t, engine, http.MethodGet, storesPath, headers...)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	var list struct{ Items []map[string]any }
	if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Items == nil {
		t.Fatalf("items is not a list: %s", response.Body)
	}
	return list.Items
}

func storeIDs(stores []map[string]any) []string {
	found := make([]string, len(stores))
	for i, store := range stores {
		found[i], _ = store["id"].(string)
	}
	return found
}

func execute(t *testing.T, pool *pgxpool.Pool, statement string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func TestBookstores(t *testing.T) {
	pool := dbtest.New(t)
	engine := newEngine(t, pool, fakeAuthenticator{}, config.Production)

	stores := listStores(t, engine)
	if got, want := storeIDs(stores), []string{"naiin", "se-ed", "kinokuniya-th", "shopee-th", "amazon", "bookshop-org"}; !slices.Equal(got, want) {
		t.Fatalf("stores = %v, want %v", got, want)
	}
	for i, want := range map[int]map[string]any{
		3: {
			"id": "shopee-th", "name": "Shopee", "region": "thailand",
			"textUrl": "https://shopee.co.th/search?keyword={title}%20{author}",
			"isbnUrl": nil, "affiliateUrl": nil,
		},
		4: {
			"id": "amazon", "name": "Amazon", "region": "global",
			"textUrl": "https://www.amazon.com/s?k={title}%20{author}&i=stripbooks",
			"isbnUrl": "https://www.amazon.com/s?k={isbn}&i=stripbooks", "affiliateUrl": nil,
		},
	} {
		if len(stores[i]) != len(want) {
			t.Errorf("fields of %v = %v", want["id"], stores[i])
		}
		for field, value := range want {
			if got, sent := stores[i][field]; !sent || got != value {
				t.Errorf("%v.%s = %v, want %v", want["id"], field, got, value)
			}
		}
	}

	t.Run("a stale token does not matter", func(t *testing.T) {
		for _, token := range []string{"Bearer expired", "Bearer broken"} {
			if got := listStores(t, engine, "Authorization", token); len(got) != 6 {
				t.Errorf("%s got %d stores", token, len(got))
			}
		}
	})

	t.Run("an edit shows in the next answer", func(t *testing.T) {
		execute(t, pool, `UPDATE bookstores SET enabled = false WHERE id = 'naiin'`)
		execute(t, pool, `UPDATE bookstores SET sort_order = 1 WHERE id = 'amazon'`)
		execute(t, pool, `UPDATE bookstores SET affiliate_url = 'https://go.example/r?to={url}&id=1' WHERE id = 'shopee-th'`)

		stores := listStores(t, engine)
		if got, want := storeIDs(stores), []string{"amazon", "se-ed", "kinokuniya-th", "shopee-th", "bookshop-org"}; !slices.Equal(got, want) {
			t.Errorf("stores = %v, want %v", got, want)
		}
		if got := stores[3]["affiliateUrl"]; got != "https://go.example/r?to={url}&id=1" {
			t.Errorf("affiliateUrl = %v", got)
		}
	})

	t.Run("no store at all is an empty list", func(t *testing.T) {
		execute(t, pool, `UPDATE bookstores SET enabled = false`)
		if got := listStores(t, engine); len(got) != 0 {
			t.Errorf("stores = %v", got)
		}
	})
}

func TestBookstoresRefuseABrokenTemplate(t *testing.T) {
	pool := dbtest.New(t)
	for column, values := range map[string]map[string]bool{
		"text_url": {
			"https://shop.example/s?q={title}&tag=me-20":  true,
			"https://shop.example/s?q={title}%20{author}": true,
			"https://shop.example/s?q={author}":           false,
			"https://shop.example/s?q={title}{isbn}":      false,
			"https://shop.example/s?q={title}{":           false,
			"https://shop.example/s?q={title} {author}":   false,
			"http://shop.example/s?q={title}":             false,
			"https://{title}.example/":                    false,
			"javascript:alert('{title}')":                 false,
		},
		"isbn_url": {
			"https://shop.example/a/123/{isbn}": true,
			"https://shop.example/a/123":        false,
			"https://shop.example/{title}":      false,
			"http://shop.example/{isbn}":        false,
		},
		"affiliate_url": {
			"https://go.example/r?origin_link={url}&affiliate_id=1": true,
			"https://go.example/r?affiliate_id=1":                   false,
			"https://go.example/r?to={isbn}{url}":                   false,
			"http://go.example/r?to={url}":                          false,
		},
		"region": {"global": true, "mars": false},
		"id":     {"": false, "Amazon": false},
		"name":   {"": false},
	} {
		for value, valid := range values {
			_, err := pool.Exec(t.Context(), "UPDATE bookstores SET "+column+" = $1 WHERE id = 'amazon'", value)
			refused, isDatabaseError := errors.AsType[*pgconn.PgError](err)
			if valid && err != nil {
				t.Errorf("%s = %q was refused: %v", column, value, err)
			}
			if !valid && (!isDatabaseError || refused.Code != "23514") {
				t.Errorf("%s = %q gave %v, want a check violation", column, value, err)
			}
		}
	}
}

func TestBookstoresWithoutADatabase(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{}, config.Production)

	expectProblem(t, send(t, engine, http.MethodGet, storesPath), http.StatusInternalServerError, "about:blank")
}

func TestConfigHasItsOwnRateLimit(t *testing.T) {
	engine := newEngine(t, unreachable(t), fakeAuthenticator{"good": uuid.New()}, config.Production)

	sent := 0
	for ; sent < 10*configBurst; sent++ {
		response := send(t, engine, http.MethodGet, "/v1/config/test")
		if response.Code == http.StatusTooManyRequests {
			expectProblem(t, response, http.StatusTooManyRequests, "about:blank")
			break
		}
	}
	if sent < configBurst || sent == 10*configBurst {
		t.Errorf("blocked after %d requests, want a little over %d", sent, configBurst)
	}
	if got := send(t, engine, http.MethodGet, "/v1/auth/test").Code; got != http.StatusOK {
		t.Errorf("/v1/auth/test = %d after config was blocked", got)
	}
}
