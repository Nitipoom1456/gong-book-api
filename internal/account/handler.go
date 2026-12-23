package account

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db/dbgen"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

type Handler struct {
	queries *dbgen.Queries
	apple   *auth.Apple
	photos  *uploads.Storage
	logger  *slog.Logger
}

func NewHandler(db dbgen.DBTX, apple *auth.Apple, photos *uploads.Storage, logger *slog.Logger) Handler {
	return Handler{dbgen.New(db), apple, photos, logger}
}

func (h Handler) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	user, err := h.user(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse{ID: user.ID, Provider: api.UserProvider(user.Provider)}, nil
}

func (h Handler) DeleteMe(ctx context.Context, _ api.DeleteMeRequestObject) (api.DeleteMeResponseObject, error) {
	user, err := h.user(ctx)
	if err != nil {
		return nil, err
	}
	if h.photos != nil {
		if err := h.photos.DeleteFilesOf(ctx, user.ID); err != nil {
			return nil, err
		}
	}
	if err := h.revokeApple(ctx, user); err != nil {
		h.logger.ErrorContext(ctx, "apple kept the sign-in of a deleted account", slog.Any("error", err))
	}
	if err := h.queries.DeleteUser(ctx, user.ID); err != nil {
		return nil, err
	}
	return api.DeleteMe204Response{}, nil
}

func (h Handler) user(ctx context.Context) (dbgen.User, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return dbgen.User{}, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	user, err := h.queries.GetUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.User{}, httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
	}
	return user, err
}

func (h Handler) revokeApple(ctx context.Context, user dbgen.User) error {
	if user.AppleClientID == nil || user.AppleRefreshToken == nil {
		return nil
	}
	if h.apple == nil {
		return auth.ErrProviderOff
	}
	return h.apple.Revoke(ctx, *user.AppleClientID, *user.AppleRefreshToken)
}
