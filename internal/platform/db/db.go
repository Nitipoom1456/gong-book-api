package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Nitipoom1456/gong-book-api/migrations"
)

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, url)
}

func Migrate(ctx context.Context, url string) error {
	return withMigrations(url, func(provider *goose.Provider) error {
		_, err := provider.Up(ctx)
		return err
	})
}

func withMigrations(url string, run func(*goose.Provider) error) (err error) {
	connection, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connection.Close()) }()
	provider, err := goose.NewProvider(goose.DialectPostgres, connection, migrations.FS)
	if err != nil {
		return err
	}
	return run(provider)
}
