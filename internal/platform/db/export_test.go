package db

import (
	"context"

	"github.com/pressly/goose/v3"
)

func MigrateDown(ctx context.Context, url string, version int64) error {
	return withMigrations(url, func(provider *goose.Provider) error {
		_, err := provider.DownTo(ctx, version)
		return err
	})
}

func MigrateUp(ctx context.Context, url string, version int64) error {
	return withMigrations(url, func(provider *goose.Provider) error {
		_, err := provider.UpTo(ctx, version)
		return err
	})
}
