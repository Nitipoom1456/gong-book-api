package dbtest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/db"
)

func EmptyURL(t *testing.T) string {
	t.Helper()
	container, err := postgres.Run(t.Context(), "postgres:17-alpine", postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatal(err)
	}
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := EmptyURL(t)
	if err := db.Migrate(t.Context(), url); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func NewUser(ctx context.Context, t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(ctx, `WITH person AS (INSERT INTO users (id) VALUES ($1) RETURNING id)
		INSERT INTO sign_ins (user_id, provider, subject) SELECT id, 'google', id::text FROM person`, id); err != nil {
		t.Fatal(err)
	}
	return id
}
