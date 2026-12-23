package sync

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) Handler {
	return Handler{pool}
}

func (h Handler) PushBooks(ctx context.Context, request api.PushBooksRequestObject) (api.PushBooksResponseObject, error) {
	pushed, err := push(ctx, h.pool, *request.Body, bookParams, (*dbgen.Queries).PushBooks)
	return api.PushBooks200JSONResponse{PushedJSONResponse: pushed}, err
}

func (h Handler) PullBooks(ctx context.Context, request api.PullBooksRequestObject) (api.PullBooksResponseObject, error) {
	page, err := pull(ctx, h.pool, request.Params.Cursor, request.Params.Limit, request.Params.Full,
		func(queries *dbgen.Queries, ctx context.Context, params pullParams) ([]dbgen.Book, error) {
			return queries.PullBooks(ctx, dbgen.PullBooksParams(params))
		}, bookItem)
	return api.PullBooks200JSONResponse(page), err
}

func (h Handler) PushPiles(ctx context.Context, request api.PushPilesRequestObject) (api.PushPilesResponseObject, error) {
	pushed, err := push(ctx, h.pool, *request.Body, pileParams, (*dbgen.Queries).PushPiles)
	return api.PushPiles200JSONResponse{PushedJSONResponse: pushed}, err
}

func (h Handler) PullPiles(ctx context.Context, request api.PullPilesRequestObject) (api.PullPilesResponseObject, error) {
	page, err := pull(ctx, h.pool, request.Params.Cursor, request.Params.Limit, request.Params.Full,
		func(queries *dbgen.Queries, ctx context.Context, params pullParams) ([]dbgen.Pile, error) {
			return queries.PullPiles(ctx, dbgen.PullPilesParams(params))
		}, pileItem)
	return api.PullPiles200JSONResponse(page), err
}

func (h Handler) PushGoals(ctx context.Context, request api.PushGoalsRequestObject) (api.PushGoalsResponseObject, error) {
	pushed, err := push(ctx, h.pool, *request.Body, goalParams, (*dbgen.Queries).PushGoals)
	return api.PushGoals200JSONResponse{PushedJSONResponse: pushed}, err
}

func (h Handler) PullGoals(ctx context.Context, request api.PullGoalsRequestObject) (api.PullGoalsResponseObject, error) {
	page, err := pull(ctx, h.pool, request.Params.Cursor, request.Params.Limit, request.Params.Full,
		func(queries *dbgen.Queries, ctx context.Context, params pullParams) ([]dbgen.Goal, error) {
			return queries.PullGoals(ctx, dbgen.PullGoalsParams(params))
		}, goalItem)
	return api.PullGoals200JSONResponse(page), err
}

func (h Handler) PushStatusEvents(ctx context.Context, request api.PushStatusEventsRequestObject) (api.PushStatusEventsResponseObject, error) {
	pushed, err := push(ctx, h.pool, *request.Body, statusEventParams, (*dbgen.Queries).PushStatusEvents)
	return api.PushStatusEvents200JSONResponse{PushedJSONResponse: pushed}, err
}

func (h Handler) PullStatusEvents(ctx context.Context, request api.PullStatusEventsRequestObject) (api.PullStatusEventsResponseObject, error) {
	page, err := pull(ctx, h.pool, request.Params.Cursor, request.Params.Limit, request.Params.Full,
		func(queries *dbgen.Queries, ctx context.Context, params pullParams) ([]dbgen.StatusEvent, error) {
			return queries.PullStatusEvents(ctx, dbgen.PullStatusEventsParams(params))
		}, statusEventItem)
	return api.PullStatusEvents200JSONResponse(page), err
}

func (h Handler) PushExploreSwipes(ctx context.Context, request api.PushExploreSwipesRequestObject) (api.PushExploreSwipesResponseObject, error) {
	pushed, err := push(ctx, h.pool, *request.Body, exploreSwipeParams, (*dbgen.Queries).PushExploreSwipes)
	return api.PushExploreSwipes200JSONResponse{PushedJSONResponse: pushed}, err
}

func (h Handler) PullExploreSwipes(ctx context.Context, request api.PullExploreSwipesRequestObject) (api.PullExploreSwipesResponseObject, error) {
	page, err := pull(ctx, h.pool, request.Params.Cursor, request.Params.Limit, request.Params.Full,
		func(queries *dbgen.Queries, ctx context.Context, params pullParams) ([]dbgen.ExploreSwipe, error) {
			return queries.PullExploreSwipes(ctx, dbgen.PullExploreSwipesParams(params))
		}, exploreSwipeItem)
	return api.PullExploreSwipes200JSONResponse(page), err
}

func bookParams(userID uuid.UUID, b api.Book) dbgen.PushBooksParams {
	return dbgen.PushBooksParams{
		UserID: userID, ID: b.ID, PileID: b.PileID, Title: b.Title, Authors: b.Authors, Categories: b.Categories,
		Status: string(b.Status), Isbn: b.Isbn, GoogleBooksID: b.GoogleBooksID, PageCount: b.PageCount,
		CoverUrl: b.CoverURL, PricePaid: b.PricePaid, PurchasedAt: b.PurchasedAt, AddedAt: b.AddedAt,
		StartedAt: b.StartedAt, FinishedAt: b.FinishedAt, PastReads: inMilliseconds(b.PastReads), Rating: b.Rating,
		Note: b.Note, SortOrder: b.SortOrder, HeightMm: b.HeightMm, WidthMm: b.WidthMm, ThicknessMm: b.ThicknessMm,
		SizeClass: b.SizeClass, SpineColor: b.SpineColor, SpinePhotoKey: b.SpinePhotoKey,
		CoverPhotoKey: b.CoverPhotoKey, SpineFinish: b.SpineFinish, UpdatedAt: b.UpdatedAt, DeletedAt: b.DeletedAt,
	}
}

func bookItem(b dbgen.Book) (api.Book, int64) {
	return api.Book{
		ID: b.ID, PileID: b.PileID, Title: b.Title, Authors: b.Authors, Categories: b.Categories,
		Status: api.BookStatus(b.Status), Isbn: b.Isbn, GoogleBooksID: b.GoogleBooksID, PageCount: b.PageCount,
		CoverURL: b.CoverUrl, PricePaid: b.PricePaid, PurchasedAt: b.PurchasedAt, AddedAt: b.AddedAt,
		StartedAt: b.StartedAt, FinishedAt: b.FinishedAt, PastReads: b.PastReads, Rating: b.Rating,
		Note: b.Note, SortOrder: b.SortOrder, HeightMm: b.HeightMm, WidthMm: b.WidthMm, ThicknessMm: b.ThicknessMm,
		SizeClass: b.SizeClass, SpineColor: b.SpineColor, SpinePhotoKey: b.SpinePhotoKey,
		CoverPhotoKey: b.CoverPhotoKey, SpineFinish: b.SpineFinish, UpdatedAt: b.UpdatedAt, DeletedAt: b.DeletedAt,
	}, b.ServerVersion
}

func inMilliseconds(reads []api.BookRead) []api.BookRead {
	if reads == nil {
		return nil
	}
	rounded := make([]api.BookRead, len(reads))
	for i, read := range reads {
		rounded[i] = api.BookRead{
			StartedAt:  utcMilliseconds(read.StartedAt),
			FinishedAt: *utcMilliseconds(&read.FinishedAt),
			ReturnedAt: utcMilliseconds(read.ReturnedAt),
		}
	}
	return rounded
}

func utcMilliseconds(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	rounded := at.UTC().Round(time.Millisecond)
	return &rounded
}

func pileParams(userID uuid.UUID, p api.Pile) dbgen.PushPilesParams {
	return dbgen.PushPilesParams{
		UserID: userID, ID: p.ID, Name: p.Name, Kind: string(p.Kind), OrderMode: string(p.OrderMode),
		SortOrder: p.SortOrder, SpineFinish: p.SpineFinish, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, DeletedAt: p.DeletedAt,
	}
}

func pileItem(p dbgen.Pile) (api.Pile, int64) {
	return api.Pile{
		ID: p.ID, Name: p.Name, Kind: api.PileKind(p.Kind), OrderMode: api.PileOrderMode(p.OrderMode),
		SortOrder: p.SortOrder, SpineFinish: p.SpineFinish, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, DeletedAt: p.DeletedAt,
	}, p.ServerVersion
}

func goalParams(userID uuid.UUID, g api.Goal) dbgen.PushGoalsParams {
	return dbgen.PushGoalsParams{
		UserID: userID, ID: g.ID, TargetKind: string(g.TargetKind), TargetValue: g.TargetValue,
		DueOn: pgtype.Date{Time: g.DueOn.Time, Valid: true}, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, DeletedAt: g.DeletedAt,
	}
}

func goalItem(g dbgen.Goal) (api.Goal, int64) {
	return api.Goal{
		ID: g.ID, TargetKind: api.GoalTargetKind(g.TargetKind), TargetValue: g.TargetValue,
		DueOn: openapi_types.Date{Time: g.DueOn.Time}, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, DeletedAt: g.DeletedAt,
	}, g.ServerVersion
}

func statusEventParams(userID uuid.UUID, e api.StatusEvent) dbgen.PushStatusEventsParams {
	return dbgen.PushStatusEventsParams{
		UserID: userID, ID: e.ID, BookID: e.BookID, FromStatus: (*string)(e.FromStatus), ToStatus: string(e.ToStatus),
		OccurredAt: e.OccurredAt,
	}
}

func statusEventItem(e dbgen.StatusEvent) (api.StatusEvent, int64) {
	return api.StatusEvent{
		ID: e.ID, BookID: e.BookID, FromStatus: (*api.BookStatus)(e.FromStatus), ToStatus: api.BookStatus(e.ToStatus),
		OccurredAt: e.OccurredAt,
	}, e.ServerVersion
}

func exploreSwipeParams(userID uuid.UUID, s api.ExploreSwipe) dbgen.PushExploreSwipesParams {
	return dbgen.PushExploreSwipesParams{
		UserID: userID, ID: s.ID, BookKey: s.BookKey, Title: s.Title, Authors: s.Authors, Direction: string(s.Direction),
		Reason: s.Reason, SwipedAt: s.SwipedAt, DeletedAt: s.DeletedAt,
	}
}

func exploreSwipeItem(s dbgen.ExploreSwipe) (api.ExploreSwipe, int64) {
	return api.ExploreSwipe{
		ID: s.ID, BookKey: s.BookKey, Title: s.Title, Authors: s.Authors, Direction: api.SwipeDirection(s.Direction),
		Reason: s.Reason, SwipedAt: s.SwipedAt, DeletedAt: s.DeletedAt,
	}, s.ServerVersion
}
