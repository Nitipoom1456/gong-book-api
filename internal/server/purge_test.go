package server

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
	"github.com/Nitipoom1456/gong-book-api/internal/purge"
	"github.com/Nitipoom1456/gong-book-api/internal/sync"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

const day = 24 * time.Hour

func (d device) purge() {
	d.Helper()
	if err := purge.Run(d.Context(), d.server.pool, nil, log.New(io.Discard), time.Now()); err != nil {
		d.Fatal(err)
	}
}

func (d device) fullPull(entity string, limit int) (rows []row, cursor int64) {
	d.Helper()
	for page := (pulled{HasMore: true}); page.HasMore; {
		page = d.pull(entity, cursor, limit, "full=true")
		rows, cursor = append(rows, page.Items...), page.NextCursor
	}
	return rows, cursor
}

func ids(rows []row) (names []string) {
	for _, row := range rows {
		names = append(names, row["id"].(string))
	}
	return names
}

func ago(days int) string {
	return time.Now().Add(-time.Duration(days) * day).UTC().Format(time.RFC3339Nano)
}

func TestPurge(t *testing.T) {
	t.Parallel()
	pool, users := dbtest.New(t), fakeAuthenticator{}
	server := &syncServer{engine: newEngine(t, pool, users, config.Production), pool: pool, users: users}

	for _, entity := range []string{"books", "piles", "goals", "explore-swipes"} {
		t.Run(entity+" deleted 181 days ago go, 179 days ago stay", func(t *testing.T) {
			d, full := server.device(t), fullRows[entity]
			d.push(entity,
				with(full, row{"id": "live"}),
				with(full, row{"id": "recent", "deletedAt": ago(179)}),
				with(full, row{"id": "old", "deletedAt": ago(181)}),
			)
			d.purge()
			if rows, _ := d.fullPull(entity, 10); !slices.Equal(ids(rows), []string{"live", "recent"}) {
				t.Errorf("left %v", ids(rows))
			}
		})
	}

	t.Run("status events go with their book, and nothing else is an orphan", func(t *testing.T) {
		d := server.device(t)
		book, event := fullRows["books"], fullRows["status-events"]
		d.push("books", with(book, row{"id": "purged", "deletedAt": ago(181)}), with(book, row{"id": "kept"}))
		d.push("status-events",
			with(event, row{"id": "of-purged", "bookId": "purged", "occurredAt": ago(200)}),
			with(event, row{"id": "of-kept", "bookId": "kept", "occurredAt": ago(200)}),
			with(event, row{"id": "book-still-to-come", "bookId": "refused", "occurredAt": ago(3)}),
		)
		d.purge()
		if rows, _ := d.fullPull("status-events", 10); !slices.Equal(ids(rows), []string{"of-kept", "book-still-to-come"}) {
			t.Errorf("events left = %v", ids(rows))
		}
		if rows, _ := d.fullPull("books", 10); !slices.Equal(ids(rows), []string{"kept"}) {
			t.Errorf("books left = %v, want the one whose pile never came", ids(rows))
		}
	})

	t.Run("more rows than one batch", func(t *testing.T) {
		d := server.device(t)
		for part := range 3 {
			rows := make([]row, 500)
			for i := range rows {
				rows[i] = with(fullRows["piles"], row{"id": fmt.Sprintf("%d-%d", part, i), "deletedAt": ago(181)})
			}
			d.push("piles", rows...)
		}
		d.purge()
		if rows, _ := d.fullPull("piles", 1000); len(rows) != 0 {
			t.Errorf("%d rows left", len(rows))
		}
	})

	t.Run("a device that missed a purged delete starts again, over several pages, and is then up to date", func(t *testing.T) {
		d, book := server.device(t), fullRows["books"]
		rows := make([]row, 5)
		for i := range rows {
			rows[i] = with(book, row{"id": fmt.Sprintf("b%d", i)})
		}
		d.push("books", rows...)
		d.push("piles", fullRows["piles"])
		stale := map[string]int64{}
		for entity := range fullRows {
			stale[entity] = d.pull(entity, 0, 10).NextCursor
		}
		d.push("books", with(book, row{"id": "b2", "updatedAt": wednesday, "deletedAt": ago(181)}))
		d.purge()

		for entity := range fullRows {
			expectProblem(t, d.send(http.MethodGet, fmt.Sprintf("%s?cursor=%d", entity, stale[entity]), ""),
				http.StatusGone, sync.TypeCursorExpired)
		}
		if fresh := d.pull("books", 0, 10); len(fresh.Items) != 4 {
			t.Errorf("a new device pulls %v", ids(fresh.Items))
		}
		if rows, _ := d.fullPull("books", 2); !slices.Equal(ids(rows), []string{"b0", "b1", "b3", "b4"}) {
			t.Errorf("a full pull = %v", ids(rows))
		}
		for entity := range fullRows {
			_, cursor := d.fullPull(entity, 2)
			if next := d.pull(entity, cursor, 10); len(next.Items) != 0 || next.HasMore {
				t.Errorf("the pull after the full one = %+v", next)
			}
		}
	})

	t.Run("a device that synced since the delete never starts again", func(t *testing.T) {
		d := server.device(t)
		d.push("piles", fullRows["piles"])
		d.push("books", with(fullRows["books"], row{"deletedAt": ago(181)}))
		cursors := map[string]int64{}
		for entity := range fullRows {
			cursors[entity] = d.pull(entity, 0, 10).NextCursor
		}
		d.purge()
		for entity, cursor := range cursors {
			if page := d.pull(entity, cursor, 10); len(page.Items) != 0 {
				t.Errorf("%s = %+v", entity, page)
			}
		}
	})

	t.Run("one person's purge leaves the others alone", func(t *testing.T) {
		d, neighbour := server.device(t), server.device(t)
		neighbour.push("piles", fullRows["piles"])
		cursor := neighbour.pull("piles", 0, 10).NextCursor
		d.push("piles", with(fullRows["piles"], row{"deletedAt": ago(181)}))
		d.purge()
		neighbour.pull("piles", cursor, 10)
		if got := neighbour.only("piles"); got["id"] != "main" {
			t.Errorf("the neighbour has %v", got)
		}
	})
}

func TestPurgePhotos(t *testing.T) {
	t.Parallel()
	s := newPhotoServer(t)
	photos, err := uploads.NewStorage(s.storage)
	if err != nil {
		t.Fatal(err)
	}
	reader, stranger := s.paidUser(), uuid.New()
	put := func(key string) string {
		t.Helper()
		if _, err := s.files.PutObject(t.Context(), "photos", key, http.NoBody, 0, minio.PutObjectOptions{}); err != nil {
			t.Fatal(err)
		}
		return key
	}
	photoOf := func(owner uuid.UUID) string { return put(owner.String() + "/" + uuid.NewString() + ".jpg") }
	cover, spine, replaced, stray := photoOf(reader), photoOf(reader), photoOf(reader), photoOf(stranger)
	notOurs := put("backups/2026.sql")
	if _, err := s.pool.Exec(t.Context(),
		`INSERT INTO books (user_id, id, pile_id, title, status, added_at, updated_at, cover_photo_key, spine_photo_key, deleted_at)
		VALUES ($1, 'cover', 'main', 'Dune', 'dong', now(), now(), $2, NULL, NULL), ($1, 'spine', 'main', 'Emma', 'dong', now(), now(), NULL, $3, now())`,
		reader, cover, spine); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after time.Duration
		gone  []string
	}{
		{23 * time.Hour, nil},
		{25 * time.Hour, []string{stray}},
		{29 * day, []string{stray}},
		{31 * day, []string{stray, replaced}},
	} {
		if err := purge.Run(t.Context(), s.pool, photos, log.New(io.Discard), time.Now().Add(step.after)); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{cover, spine, replaced, stray, notOurs} {
			_, err := s.files.StatObject(t.Context(), "photos", key, minio.StatObjectOptions{})
			if gone := err != nil; gone != slices.Contains(step.gone, key) {
				t.Errorf("after %v, %s is gone: %v", step.after, key, gone)
			}
		}
	}

	broken := s.storage
	broken.Bucket = "no-such-bucket"
	unreachable, err := uploads.NewStorage(broken)
	if err != nil {
		t.Fatal(err)
	}
	if err := purge.Run(t.Context(), s.pool, unreachable, log.New(io.Discard), time.Now().Add(181*day)); err == nil {
		t.Error("a purge that could not read the photos says it worked")
	}
	var left int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM books").Scan(&left); err != nil || left != 1 {
		t.Errorf("without the photos, %d books are left, want 1 (%v)", left, err)
	}
}
