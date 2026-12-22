package db

import (
	"context"

	"github.com/pressly/goose/v3"
)

func MigrateDown(ctx context.Context, url string) error {
	return withMigrations(url, func(provider *goose.Provider) error {
		_, err := provider.DownTo(ctx, 0)
		return err
	})
}
