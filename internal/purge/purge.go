package purge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

const (
	day                = 24 * time.Hour
	keepRows           = 180 * day
	keepUnusedPhotos   = 30 * day
	keepPhotosOfNobody = day
	rowsPerTransaction = 1000
)

type params struct {
	UserID uuid.UUID
	Before time.Time
	Rows   int32
}

var tables = []struct {
	name  string
	purge func(*dbgen.Queries, context.Context, params) ([]int64, error)
}{
	{"books", func(q *dbgen.Queries, ctx context.Context, p params) ([]int64, error) {
		return q.PurgeBooks(ctx, dbgen.PurgeBooksParams(p))
	}},
	{"piles", func(q *dbgen.Queries, ctx context.Context, p params) ([]int64, error) {
		return q.PurgePiles(ctx, dbgen.PurgePilesParams(p))
	}},
	{"goals", func(q *dbgen.Queries, ctx context.Context, p params) ([]int64, error) {
		return q.PurgeGoals(ctx, dbgen.PurgeGoalsParams(p))
	}},
	{"exploreSwipes", func(q *dbgen.Queries, ctx context.Context, p params) ([]int64, error) {
		return q.PurgeExploreSwipes(ctx, dbgen.PurgeExploreSwipesParams(p))
	}},
	{"statusEvents", func(q *dbgen.Queries, ctx context.Context, p params) ([]int64, error) {
		return q.PurgeStatusEvents(ctx, dbgen.PurgeStatusEventsParams(p))
	}},
}

func Run(ctx context.Context, pool *pgxpool.Pool, photos *uploads.Storage, logger *slog.Logger, now time.Time) error {
	users, err := dbgen.New(pool).ListUsers(ctx)
	if err != nil {
		return fmt.Errorf("list the users: %w", err)
	}
	rows, rowsErr := purgeRows(ctx, pool, users, now)
	deleted := 0
	var photosErr error
	if photos != nil {
		deleted, photosErr = purgePhotos(ctx, dbgen.New(pool), photos, users, now)
	}
	attributes := []any{slog.Int("users", len(users)), slog.Int("photos", deleted)}
	for _, table := range tables {
		attributes = append(attributes, slog.Int(table.name, rows[table.name]))
	}
	logger.InfoContext(ctx, "purged", attributes...)
	return errors.Join(rowsErr, photosErr)
}

func purgeRows(ctx context.Context, pool *pgxpool.Pool, users []uuid.UUID, now time.Time) (map[string]int, error) {
	purged := map[string]int{}
	var failures []error
	for _, user := range users {
		for _, table := range tables {
			for more := true; more; {
				var versions []int64
				err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
					queries := dbgen.New(tx)
					if _, err := queries.LockUser(ctx, user); err != nil {
						return err
					}
					versions, err = table.purge(queries, ctx, params{user, now.Add(-keepRows), rowsPerTransaction})
					if err != nil || len(versions) == 0 {
						return err
					}
					return queries.RaisePurgedBefore(ctx, dbgen.RaisePurgedBeforeParams{UserID: user, Version: slices.Max(versions)})
				})
				switch {
				case errors.Is(err, pgx.ErrNoRows):
				case err != nil:
					failures = append(failures, fmt.Errorf("purge the %s of %s: %w", table.name, user, err))
				default:
					purged[table.name] += len(versions)
				}
				more = err == nil && len(versions) == rowsPerTransaction
			}
		}
	}
	return purged, errors.Join(failures...)
}

func purgePhotos(ctx context.Context, queries *dbgen.Queries, photos *uploads.Storage, users []uuid.UUID, now time.Time) (deleted int, err error) {
	known := make(map[uuid.UUID]bool, len(users))
	for _, user := range users {
		known[user] = true
	}
	var failures []error
	for folder, err := range photos.Folders(ctx) {
		if err != nil {
			failures = append(failures, err)
			break
		}
		inUse, err := queries.PhotosInUse(ctx, folder.Owner)
		if err != nil {
			failures = append(failures, fmt.Errorf("find the photos in use: %w", err))
			continue
		}
		keep := keepUnusedPhotos
		if !known[folder.Owner] {
			keep = keepPhotosOfNobody
		}
		var unused []string
		for _, file := range folder.Files {
			if file.UploadedAt.Before(now.Add(-keep)) && !slices.Contains(inUse, file.Key) {
				unused = append(unused, file.Key)
			}
		}
		if err := photos.Delete(ctx, unused); err != nil {
			failures = append(failures, err)
			continue
		}
		deleted += len(unused)
	}
	return deleted, errors.Join(failures...)
}
