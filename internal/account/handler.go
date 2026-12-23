package account

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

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
	userID, signIns, err := h.signIns(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse{UserJSONResponse: api.UserJSONResponse(auth.Describe(userID, signIns))}, nil
}

func (h Handler) DeleteMe(ctx context.Context, _ api.DeleteMeRequestObject) (api.DeleteMeResponseObject, error) {
	userID, signIns, err := h.signIns(ctx)
	if err != nil {
		return nil, err
	}
	if h.photos != nil {
		if err := h.photos.DeleteFilesOf(ctx, userID); err != nil {
			return nil, err
		}
	}
	if err := h.revokeApple(ctx, signIns); err != nil {
		h.logger.ErrorContext(ctx, "apple kept the sign-in of a deleted account", slog.Any("error", err))
	}
	if err := h.queries.DeleteUser(ctx, userID); err != nil {
		return nil, err
	}
	return api.DeleteMe204Response{}, nil
}

func (h Handler) signIns(ctx context.Context) (uuid.UUID, []dbgen.SignIn, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return uuid.Nil, nil, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	signIns, err := h.queries.ListSignIns(ctx, userID)
	if err == nil && len(signIns) == 0 {
		err = httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
	}
	return userID, signIns, err
}

func (h Handler) revokeApple(ctx context.Context, signIns []dbgen.SignIn) error {
	for _, signIn := range signIns {
		if signIn.AppleClientID == nil || signIn.AppleRefreshToken == nil {
			continue
		}
		if h.apple == nil {
			return auth.ErrProviderOff
		}
		return h.apple.Revoke(ctx, *signIn.AppleClientID, *signIn.AppleRefreshToken)
	}
	return nil
}
