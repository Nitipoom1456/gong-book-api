package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
)

type row = map[string]any

const (
	monday    = "2026-12-21T09:30:00.123Z"
	tuesday   = "2026-12-22T09:30:00.12Z"
	wednesday = "2026-12-23T09:30:00Z"
)

var fullRows = map[string]row{
	"books": {
		"id": "b1", "pileId": "a-pile-that-never-came", "title": "สี่แผ่นดิน", "authors": []any{"คึกฤทธิ์ ปราโมช"},
		"categories": []any{"Fiction"}, "status": "finished", "isbn": "9789749906149", "googleBooksId": "g1",
		"pageCount": 1200.0, "coverUrl": "https://covers.example/1.jpg", "pricePaid": 495.5, "purchasedAt": monday,
		"addedAt": monday, "startedAt": monday, "finishedAt": tuesday,
		"pastReads": []any{row{"startedAt": nil, "finishedAt": monday, "returnedAt": tuesday}},
		"rating":    5.0, "note": "ร้องไห้ตอนจบ", "sortOrder": 3.0, "heightMm": 210.0, "widthMm": 145.0, "thicknessMm": 42.5,
		"sizeClass": "a5", "spineColor": 4293309245.0, "spinePhotoKey": "u1/spine.jpg", "coverPhotoKey": "u1/cover.jpg",
		"spineFinish": "leather", "updatedAt": tuesday, "deletedAt": nil,
	},
	"piles": {
		"id": "main", "name": "กองหลัก", "kind": "dong", "orderMode": "custom", "sortOrder": 0.0,
		"spineFinish": "foil", "createdAt": monday, "updatedAt": tuesday, "deletedAt": nil,
	},
	"goals": {
		"id": "g1", "targetKind": "height_cm", "targetValue": 30.5, "dueOn": "2027-06-01",
		"createdAt": monday, "updatedAt": tuesday, "deletedAt": nil,
	},
	"status-events": {
		"id": "e1", "bookId": "b1", "fromStatus": nil, "toStatus": "dong", "occurredAt": monday,
	},
	"explore-swipes": {
		"id": "s1", "bookKey": "9780441172719", "title": "Dune", "authors": []any{"Frank Herbert"}, "direction": "right",
		"reason": nil, "swipedAt": monday, "deletedAt": nil,
	},
}

type syncServer struct {
	engine *gin.Engine
	pool   *pgxpool.Pool
	users  fakeAuthenticator
}

type device struct {
	*testing.T
	server *syncServer
	user   uuid.UUID
}

type pulled struct {
	Items      []row `json:"items"`
	NextCursor int64 `json:"nextCursor"`
	HasMore    bool  `json:"hasMore"`
}

func (s *syncServer) device(t *testing.T) device {
	t.Helper()
	user := dbtest.NewUser(t.Context(), t, s.pool)
	s.users[user.String()] = user
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO entitlements (user_id, name) VALUES ($1, 'lifetime')", user); err != nil {
		t.Fatal(err)
	}
	return device{t, s, user}
}

func (d device) send(method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequestWithContext(d.Context(), method, "/v1/sync/"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+d.user.String())
	response := httptest.NewRecorder()
	d.server.engine.ServeHTTP(response, request)
	return response
}

func (d device) tryPush(entity string, rows ...row) *httptest.ResponseRecorder {
	d.Helper()
	body, err := json.Marshal(rows)
	if err != nil {
		d.Fatal(err)
	}
	return d.send(http.MethodPost, entity, string(body))
}

func (d device) push(entity string, rows ...row) (version int64) {
	d.Helper()
	response := d.tryPush(entity, rows...)
	var answer struct{ ServerVersion int64 }
	if err := json.Unmarshal(response.Body.Bytes(), &answer); err != nil || response.Code != http.StatusOK {
		d.Fatalf("push %s = %d %s", entity, response.Code, response.Body)
	}
	return answer.ServerVersion
}

func (d device) pull(entity string, cursor int64, limit int, more ...string) (page pulled) {
	d.Helper()
	query := append([]string{fmt.Sprintf("cursor=%d&limit=%d", cursor, limit)}, more...)
	response := d.send(http.MethodGet, entity+"?"+strings.Join(query, "&"), "")
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != http.StatusOK {
		d.Fatalf("pull %s = %d %s", entity, response.Code, response.Body)
	}
	return page
}

func (d device) only(entity string) row {
	d.Helper()
	page := d.pull(entity, 0, 10)
	if len(page.Items) != 1 {
		d.Fatalf("%s holds %d rows, want 1: %v", entity, len(page.Items), page.Items)
	}
	return page.Items[0]
}

func with(base, changes row) row {
	changed := maps.Clone(base)
	maps.Copy(changed, changes)
	return changed
}

func TestSync(t *testing.T) {
	t.Parallel()
	pool, users := dbtest.New(t), fakeAuthenticator{}
	server := &syncServer{engine: newEngine(t, pool, users, config.Production), pool: pool, users: users}

	for entity, full := range fullRows {
		t.Run(entity+" come back as they were sent", func(t *testing.T) {
			d := server.device(t)
			first := d.push(entity, full)
			page := d.pull(entity, 0, 10)
			if len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], full) {
				t.Errorf("pulled %v, want %v", page.Items, full)
			}
			if page.HasMore || page.NextCursor != first {
				t.Errorf("page = %+v after version %d", page, first)
			}
			if again := d.push(entity, full, full); again != first {
				t.Errorf("sending the same row again moved the version from %d to %d", first, again)
			}
			after := d.pull(entity, page.NextCursor, 10)
			if after.Items == nil || len(after.Items) != 0 || after.HasMore || after.NextCursor != page.NextCursor {
				t.Errorf("a pull with nothing new = %+v", after)
			}
			if stranger := server.device(t).pull(entity, 0, 10); len(stranger.Items) != 0 {
				t.Errorf("another person sees %v", stranger.Items)
			}
		})

		t.Run(entity+" with one bad row save nothing", func(t *testing.T) {
			d := server.device(t)
			response := d.tryPush(entity, full, with(full, row{"id": ""}))
			expectProblem(t, response, http.StatusBadRequest, "about:blank")
			if !strings.Contains(response.Body.String(), "Row 1 ") {
				t.Errorf("the answer does not name the row: %s", response.Body)
			}
			if left := d.pull(entity, 0, 10).Items; len(left) != 0 {
				t.Errorf("kept %v", left)
			}
		})
	}

	for _, entity := range []string{"books", "piles", "goals"} {
		t.Run("the later edit of "+entity+" wins", func(t *testing.T) {
			d, full := server.device(t), fullRows[entity]
			created := d.push(entity, full)

			unstamped := maps.Clone(full)
			delete(unstamped, "updatedAt")
			for _, edit := range []row{unstamped, with(full, row{"updatedAt": nil})} {
				expectProblem(t, d.tryPush(entity, edit), http.StatusBadRequest, "about:blank")
			}

			d.push(entity, with(full, row{"updatedAt": monday, "deletedAt": monday}))
			if got := d.only(entity); !reflect.DeepEqual(got, full) {
				t.Errorf("an older edit replaced the row: %v", got)
			}

			deleted := with(full, row{"updatedAt": wednesday, "deletedAt": wednesday})
			if version := d.push(entity, deleted); version <= created {
				t.Errorf("a change kept version %d", version)
			}
			page := d.pull(entity, created, 10)
			if len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], deleted) {
				t.Errorf("a device that is behind pulls %v, want the deleted row", page.Items)
			}
		})
	}

	for _, entity := range []string{"books", "piles"} {
		t.Run("a later edit of "+entity+" takes the spine finish off", func(t *testing.T) {
			d := server.device(t)
			d.push(entity, fullRows[entity])
			plain := with(fullRows[entity], row{"spineFinish": nil, "updatedAt": wednesday})
			d.push(entity, plain)
			if got := d.only(entity); !reflect.DeepEqual(got, plain) {
				t.Errorf("pulled %v, want %v", got, plain)
			}
		})
	}

	t.Run("the later of two edits in one push wins, whatever their order", func(t *testing.T) {
		d, full := server.device(t), fullRows["books"]
		late, early := with(full, row{"title": "late", "updatedAt": wednesday}), with(full, row{"title": "early"})
		d.push("books", late, early)
		if got := d.only("books")["title"]; got != "late" {
			t.Errorf("title = %v", got)
		}
	})

	t.Run("a status event never changes", func(t *testing.T) {
		d, full := server.device(t), fullRows["status-events"]
		d.push("status-events", full)
		d.push("status-events", with(full, row{"toStatus": "reading"}))
		if got := d.only("status-events"); !reflect.DeepEqual(got, full) {
			t.Errorf("event = %v", got)
		}
	})

	t.Run("an undone swipe stays undone", func(t *testing.T) {
		d, full := server.device(t), fullRows["explore-swipes"]
		created := d.push("explore-swipes", full)
		undone := with(full, row{"deletedAt": tuesday})
		d.push("explore-swipes", with(undone, row{"title": "not this"}))
		d.push("explore-swipes", full)
		page := d.pull("explore-swipes", created, 10)
		if len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], undone) {
			t.Errorf("pulled %v, want %v", page.Items, undone)
		}
	})

	t.Run("pages follow each other without gaps", func(t *testing.T) {
		d := server.device(t)
		rows := make([]row, 5)
		for i := range rows {
			rows[i] = with(fullRows["piles"], row{"id": fmt.Sprintf("p%d", i)})
		}
		d.push("piles", rows...)
		var got []row
		page := pulled{HasMore: true}
		for sizes := []int{2, 2, 1}; page.HasMore; sizes = sizes[1:] {
			page = d.pull("piles", page.NextCursor, 2)
			if len(page.Items) != sizes[0] {
				t.Fatalf("page = %+v, want %d rows", page, sizes[0])
			}
			got = append(got, page.Items...)
		}
		if !reflect.DeepEqual(got, rows) {
			t.Errorf("pulled %v", got)
		}
		if exact := d.pull("piles", 0, 5); exact.HasMore {
			t.Error("a page that holds everything says there is more")
		}
	})

	t.Run("times are stored in UTC and milliseconds", func(t *testing.T) {
		d := server.device(t)
		const precise, want = "2026-12-22T16:30:00.1234Z", "2026-12-22T16:30:00.123Z"
		const bangkok = "2026-12-22T23:30:00.1234+07:00"
		d.push("books", with(fullRows["books"], row{
			"addedAt": bangkok, "updatedAt": precise,
			"pastReads": []row{{"startedAt": bangkok, "finishedAt": precise, "returnedAt": nil}},
		}))
		got := d.only("books")
		reads := []any{row{"startedAt": want, "finishedAt": want, "returnedAt": nil}}
		if got["addedAt"] != want || got["updatedAt"] != want || !reflect.DeepEqual(got["pastReads"], reads) {
			t.Errorf("times = %v, %v, %v", got["addedAt"], got["updatedAt"], got["pastReads"])
		}
	})

	t.Run("bad requests", func(t *testing.T) {
		d := server.device(t)
		full := fullRows["books"]
		for name, response := range map[string]*httptest.ResponseRecorder{
			"an unknown status":    d.tryPush("books", with(full, row{"status": "lost"})),
			"a rating of six":      d.tryPush("books", with(full, row{"rating": 6})),
			"no authors list":      d.tryPush("books", with(full, row{"authors": nil})),
			"no past reads list":   d.tryPush("books", with(full, row{"pastReads": nil})),
			"a zero byte":          d.tryPush("books", with(full, row{"note": "a\x00b"})),
			"a time that is not":   d.tryPush("books", with(full, row{"updatedAt": "yesterday"})),
			"too many rows":        d.tryPush("books", make([]row, 501)...),
			"no body":              d.send(http.MethodPost, "books", ""),
			"a negative cursor":    d.send(http.MethodGet, "books?cursor=-1", ""),
			"a limit of zero":      d.send(http.MethodGet, "books?limit=0", ""),
			"a limit over 1000":    d.send(http.MethodGet, "books?limit=1001", ""),
			"a cursor that is not": d.send(http.MethodGet, "books?cursor=x", ""),
		} {
			t.Run(name, func(t *testing.T) { expectProblem(t, response, http.StatusBadRequest, "about:blank") })
		}
		huge := with(full, row{"note": strings.Repeat("n", syncBodyLimit)})
		expectProblem(t, d.tryPush("books", huge), http.StatusRequestEntityTooLarge, "about:blank")
		if left := d.pull("books", 0, 10).Items; len(left) != 0 {
			t.Errorf("kept %v", left)
		}
	})

	t.Run("a full push fits", func(t *testing.T) {
		d := server.device(t)
		rows := make([]row, 500)
		for i := range rows {
			rows[i] = with(fullRows["books"], row{"id": fmt.Sprint(i), "note": strings.Repeat("ก", 2000)})
		}
		d.push("books", rows...)
		if page := d.pull("books", 0, 1000); len(page.Items) != 500 || page.HasMore {
			t.Errorf("pulled %d rows", len(page.Items))
		}
		if page := d.send(http.MethodGet, "books", ""); bytes.Count(page.Body.Bytes(), []byte(`"addedAt"`)) != 200 {
			t.Errorf("a pull without a limit answers another number of rows")
		}
	})

	t.Run("a free account", func(t *testing.T) {
		d := server.device(t)
		if _, err := pool.Exec(t.Context(), "DELETE FROM entitlements WHERE user_id = $1", d.user); err != nil {
			t.Fatal(err)
		}
		for entity, full := range fullRows {
			expectProblem(t, d.tryPush(entity, full), http.StatusForbidden, entitlements.TypeRequired)
			expectProblem(t, d.send(http.MethodGet, entity, ""), http.StatusForbidden, entitlements.TypeRequired)
		}
	})

	t.Run("a pull never passes a row that is still being saved", func(t *testing.T) {
		d := server.device(t)
		const pushers, each = 6, 25
		var pushing sync.WaitGroup
		for pusher := range pushers {
			pushing.Go(func() {
				for i := range each {
					rows := make([]row, 10)
					for n := range rows {
						rows[n] = with(fullRows["piles"], row{"id": fmt.Sprintf("%d-%d-%d", pusher, i, n)})
					}
					if response := d.tryPush("piles", rows...); response.Code != http.StatusOK {
						t.Errorf("push = %d %s", response.Code, response.Body)
					}
				}
			})
		}
		done := make(chan struct{})
		go func() { pushing.Wait(); close(done) }()

		seen, cursor := map[any]bool{}, int64(0)
		catchUp := func() {
			for more := true; more; {
				page := d.pull("piles", cursor, 50)
				for _, item := range page.Items {
					seen[item["id"]] = true
				}
				cursor, more = page.NextCursor, page.HasMore
			}
		}
		for running := true; running; {
			select {
			case <-done:
				running = false
			case <-time.After(time.Millisecond):
			}
			catchUp()
		}
		if want := pushers * each * 10; len(seen) != want {
			t.Errorf("following the cursor found %d of %d rows", len(seen), want)
		}
	})
}
