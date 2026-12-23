package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const (
	maxPush          = 500
	maxPull          = 1000
	defaultPull      = 200
	classBadData     = "22"
	classBrokenRules = "23"
)

type sent interface {
	Exec(each func(row int, err error))
}

func push[Row, Params any, Sent sent](
	ctx context.Context,
	pool *pgxpool.Pool,
	rows []Row,
	params func(uuid.UUID, Row) Params,
	send func(*dbgen.Queries, context.Context, []Params) Sent,
) (pushed api.PushedJSONResponse, err error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return pushed, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	if len(rows) > maxPush {
		return pushed, httpx.Fail(http.StatusBadRequest, fmt.Sprintf("Send at most %d rows at a time.", maxPush))
	}
	batch := make([]Params, len(rows))
	for i, row := range rows {
		batch[i] = params(userID, row)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := dbgen.New(tx)
		if _, err := queries.LockUser(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
		} else if err != nil {
			return err
		}
		if err := firstFailure(send(queries, ctx, batch)); err != nil {
			return err
		}
		pushed.ServerVersion, err = queries.LatestVersion(ctx, userID)
		return err
	})
	return pushed, err
}

func firstFailure(batch sent) (first error) {
	batch.Exec(func(row int, err error) {
		if err == nil || first != nil {
			return
		}
		first = err
		if refused, ok := errors.AsType[*pgconn.PgError](err); ok && blamesTheRow(refused) {
			first = httpx.Fail(http.StatusBadRequest, fmt.Sprintf("Row %d was refused: %s", row, refused.Message))
		}
	})
	return first
}

func blamesTheRow(err *pgconn.PgError) bool {
	class := err.Code[:2]
	return class == classBadData || class == classBrokenRules
}

type page[Item any] struct {
	HasMore    bool
	Items      []Item
	NextCursor int64
}

const TypeCursorExpired = "sync/cursor-expired"

type pullParams struct {
	UserID uuid.UUID
	After  int64
	Rows   int32
}

func pull[Row, Item any](
	ctx context.Context,
	pool *pgxpool.Pool,
	cursor *api.PullCursor,
	limit *api.PullLimit,
	full *api.PullFull,
	read func(*dbgen.Queries, context.Context, pullParams) ([]Row, error),
	item func(Row) (Item, int64),
) (page[Item], error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return page[Item]{}, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	after, size := valueOr(cursor, 0), valueOr(limit, defaultPull)
	if after < 0 || size < 1 || size > maxPull {
		return page[Item]{}, httpx.Fail(http.StatusBadRequest,
			fmt.Sprintf("The cursor starts at 0 and the limit is 1 to %d.", maxPull))
	}
	params := pullParams{UserID: userID, After: after, Rows: int32(size) + 1}
	var rows []Row
	var purgedBefore, latest int64
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, pool, snapshot, func(tx pgx.Tx) (err error) {
		queries := dbgen.New(tx)
		if purgedBefore, err = queries.PurgedBefore(ctx, userID); errors.Is(err, pgx.ErrNoRows) {
			return httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
		} else if err != nil {
			return err
		}
		if after > 0 && after < purgedBefore && !valueOr(full, false) {
			return httpx.FailAs(http.StatusGone, TypeCursorExpired, "Pull everything again from cursor 0.")
		}
		if latest, err = queries.LatestVersion(ctx, userID); err != nil {
			return err
		}
		rows, err = read(queries, ctx, params)
		return err
	})
	if err != nil {
		return page[Item]{}, err
	}
	answer := page[Item]{HasMore: len(rows) > size, NextCursor: after}
	rows = rows[:min(len(rows), size)]
	answer.Items = make([]Item, len(rows))
	for i, row := range rows {
		answer.Items[i], answer.NextCursor = item(row)
	}
	if !answer.HasMore {
		answer.NextCursor = max(answer.NextCursor, latest, purgedBefore)
	}
	return answer, nil
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}
