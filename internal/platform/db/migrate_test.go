package db_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/db"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbtest"
)

var ownedTables = append([]string{"entitlements", "sessions", "sign_ins"}, syncedTables...)

var syncedTables = []string{"books", "explore_swipes", "goals", "piles", "status_events"}

func TestMigrationsGoUpDownAndUpAgain(t *testing.T) {
	url := dbtest.EmptyURL(t)
	pool, err := db.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	want := append([]string{"bookstores", "users"}, ownedTables...)
	slices.Sort(want)

	for range 2 {
		if err := db.Migrate(t.Context(), url); err != nil {
			t.Fatal(err)
		}
		if got := tables(t, pool); !slices.Equal(got, want) {
			t.Fatalf("tables after up = %v, want %v", got, want)
		}
		if err := db.MigrateDown(t.Context(), url, 0); err != nil {
			t.Fatal(err)
		}
		if got := tables(t, pool); len(got) != 0 {
			t.Fatalf("tables after down = %v, want none", got)
		}
	}
}

func TestSignInsKeepExistingUsers(t *testing.T) {
	url := dbtest.EmptyURL(t)
	pool, err := db.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	dump := func(query string) (rows []string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), query).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	const (
		before = "SELECT array_agg(concat_ws(' ', id, provider, subject, apple_client_id, apple_refresh_token) ORDER BY provider) FROM users"
		after  = "SELECT array_agg(concat_ws(' ', user_id, provider, subject, apple_client_id, apple_refresh_token) ORDER BY provider) FROM sign_ins"
	)

	if err := db.MigrateUp(t.Context(), url, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (id, provider, subject, apple_client_id, apple_refresh_token)
		VALUES (gen_random_uuid(), 'apple', 'ann', 'app', 'token'), (gen_random_uuid(), 'google', 'ann', NULL, NULL)`); err != nil {
		t.Fatal(err)
	}
	want := dump(before)
	if err := db.MigrateUp(t.Context(), url, 6); err != nil {
		t.Fatal(err)
	}
	if got := dump(after); len(got) != 2 || !slices.Equal(got, want) {
		t.Errorf("sign-ins = %v, want %v", got, want)
	}
	if err := db.MigrateDown(t.Context(), url, 5); err != nil {
		t.Fatal(err)
	}
	if got := dump(before); !slices.Equal(got, want) {
		t.Errorf("users after down = %v, want %v", got, want)
	}
}

func TestSchema(t *testing.T) {
	pool := dbtest.New(t)

	t.Run("two users can both have a pile called main", func(t *testing.T) {
		for range 2 {
			insertPile(t, pool, "main")
		}
	})

	t.Run("deleting a user deletes every row they own", func(t *testing.T) {
		user := dbtest.NewUser(t.Context(), t, pool)
		count := func(table string) (rows int) {
			query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize() + " WHERE user_id = $1"
			if err := pool.QueryRow(t.Context(), query, user).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			return rows
		}
		for _, statement := range []string{
			"INSERT INTO entitlements (user_id, name) VALUES ($1, 'lifetime')",
			"INSERT INTO sessions (user_id, id, current_hash, expires_at) VALUES ($1, gen_random_uuid(), 'x', now())",
			"INSERT INTO piles (user_id, id, name, kind, order_mode, sort_order, created_at, updated_at) VALUES ($1, 'main', 'Main', 'dong', 'default', 0, now(), now())",
			"INSERT INTO books (user_id, id, pile_id, title, status, added_at, updated_at, spine_color) VALUES ($1, 'b', 'main', 'สี่แผ่นดิน', 'dong', now(), now(), 4293309245)",
			"INSERT INTO goals (user_id, id, target_kind, target_value, due_on, created_at, updated_at) VALUES ($1, 'g', 'books', 30, '2027-06-01', now(), now())",
			"INSERT INTO status_events (user_id, id, book_id, to_status, occurred_at) VALUES ($1, 'e', 'b', 'dong', now())",
			"INSERT INTO explore_swipes (user_id, id, book_key, title, direction, swiped_at) VALUES ($1, 's', 'k', 'Dune', 'right', now())",
		} {
			if _, err := pool.Exec(t.Context(), statement, user); err != nil {
				t.Fatalf("%s: %v", statement, err)
			}
		}
		for _, table := range ownedTables {
			if count(table) != 1 {
				t.Fatalf("the test put no row in %s", table)
			}
		}
		if _, err := pool.Exec(t.Context(), "DELETE FROM users WHERE id = $1", user); err != nil {
			t.Fatal(err)
		}
		for _, table := range ownedTables {
			if left := count(table); left != 0 {
				t.Errorf("%s kept %d rows", table, left)
			}
		}
	})

	t.Run("synced tables share one version sequence", func(t *testing.T) {
		first := insertPile(t, pool, "main")
		if second := insertPile(t, pool, "main"); second <= first {
			t.Errorf("server_version went from %d to %d", first, second)
		}
		for _, table := range syncedTables {
			var fallback string
			if err := pool.QueryRow(t.Context(),
				"SELECT column_default FROM information_schema.columns WHERE table_name = $1 AND column_name = 'server_version'",
				table).Scan(&fallback); err != nil {
				t.Fatal(err)
			}
			if fallback != "nextval('server_version_seq'::regclass)" {
				t.Errorf("%s.server_version defaults to %s", table, fallback)
			}
		}
	})

	t.Run("every table with a user_id is known to these tests", func(t *testing.T) {
		rows, err := pool.Query(t.Context(),
			"SELECT table_name::text FROM information_schema.columns WHERE table_schema = 'public' AND column_name = 'user_id'")
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		want := slices.Sorted(slices.Values(ownedTables))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("tables with a user_id = %v, want %v", got, want)
		}
	})

	t.Run("only user_id is a foreign key", func(t *testing.T) {
		rows, err := pool.Query(t.Context(),
			"SELECT conrelid::regclass || ' ' || pg_get_constraintdef(oid) FROM pg_constraint WHERE contype = 'f' ORDER BY 1")
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, table := range ownedTables {
			want = append(want, table+" FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE")
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("foreign keys = %v, want %v", got, want)
		}
	})
}

func insertPile(t *testing.T, pool *pgxpool.Pool, id string) (version int64) {
	t.Helper()
	err := pool.QueryRow(t.Context(),
		`INSERT INTO piles (user_id, id, name, kind, order_mode, sort_order, created_at, updated_at)
		VALUES ($1, $2, 'Main', 'dong', 'default', 0, now(), now()) RETURNING server_version`,
		dbtest.NewUser(t.Context(), t, pool), id).Scan(&version)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

func tables(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.WithoutCancel(t.Context()),
		"SELECT tablename::text FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version' ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}
