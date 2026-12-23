package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const signInAgain = "Sign in again."

type Handler struct {
	sessions *Sessions
	logger   *slog.Logger
}

func NewHandler(sessions *Sessions, logger *slog.Logger) Handler {
	return Handler{sessions, logger}
}

func (h Handler) SignInWithApple(ctx context.Context, request api.SignInWithAppleRequestObject) (api.SignInWithAppleResponseObject, error) {
	session, err := h.sessions.SignInWithApple(ctx, request.Body.IDToken, request.Body.AuthorizationCode, request.Body.Nonce)
	if err != nil {
		return nil, h.failure(ctx, err)
	}
	return api.SignInWithApple200JSONResponse{SessionJSONResponse: response(session)}, nil
}

func (h Handler) SignInWithGoogle(ctx context.Context, request api.SignInWithGoogleRequestObject) (api.SignInWithGoogleResponseObject, error) {
	session, err := h.sessions.SignInWithGoogle(ctx, request.Body.IDToken, request.Body.Nonce)
	if err != nil {
		return nil, h.failure(ctx, err)
	}
	return api.SignInWithGoogle200JSONResponse{SessionJSONResponse: response(session)}, nil
}

func (h Handler) RefreshSession(ctx context.Context, request api.RefreshSessionRequestObject) (api.RefreshSessionResponseObject, error) {
	session, err := h.sessions.Refresh(ctx, request.Body.RefreshToken)
	if err != nil {
		return nil, h.failure(ctx, err)
	}
	return api.RefreshSession200JSONResponse{SessionJSONResponse: response(session)}, nil
}

func (h Handler) SignOut(ctx context.Context, request api.SignOutRequestObject) (api.SignOutResponseObject, error) {
	if err := h.sessions.SignOut(ctx, request.Body.RefreshToken); err != nil {
		return nil, err
	}
	return api.SignOut204Response{}, nil
}

func (h Handler) LinkApple(ctx context.Context, request api.LinkAppleRequestObject) (api.LinkAppleResponseObject, error) {
	userID, ok := UserID(ctx)
	if !ok {
		return nil, httpx.Fail(http.StatusUnauthorized, signInAgain)
	}
	user, err := h.sessions.LinkApple(ctx, userID, request.Body.IDToken, request.Body.AuthorizationCode, request.Body.Nonce)
	if err != nil {
		return nil, h.linkFailure(ctx, err)
	}
	return api.LinkApple200JSONResponse{UserJSONResponse: api.UserJSONResponse(user)}, nil
}

func (h Handler) LinkGoogle(ctx context.Context, request api.LinkGoogleRequestObject) (api.LinkGoogleResponseObject, error) {
	userID, ok := UserID(ctx)
	if !ok {
		return nil, httpx.Fail(http.StatusUnauthorized, signInAgain)
	}
	user, err := h.sessions.LinkGoogle(ctx, userID, request.Body.IDToken, request.Body.Nonce)
	if err != nil {
		return nil, h.linkFailure(ctx, err)
	}
	return api.LinkGoogle200JSONResponse{UserJSONResponse: api.UserJSONResponse(user)}, nil
}

func (h Handler) linkFailure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, ErrInvalidToken):
		h.logger.InfoContext(ctx, "link refused", slog.Any("reason", err))
		return httpx.Fail(http.StatusUnprocessableEntity, "The sign-in service's answer is not valid. Try again.")
	case errors.Is(err, ErrUnknownUser):
		return httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
	case errors.Is(err, ErrSignInTaken):
		return httpx.FailAs(http.StatusConflict, "sign-ins/taken", "This sign-in has an account of its own. Keep the account you want, delete the other one, then link from the one you kept.")
	case errors.Is(err, ErrAlreadyLinked):
		return httpx.FailAs(http.StatusConflict, "sign-ins/already-linked", "This account has another sign-in from the same provider.")
	default:
		return h.failure(ctx, err)
	}
}

func (h Handler) failure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, ErrInvalidToken):
		h.logger.InfoContext(ctx, "sign-in refused", slog.Any("reason", err))
		return httpx.Fail(http.StatusUnauthorized, signInAgain)
	case errors.Is(err, ErrProviderOff):
		return httpx.Fail(http.StatusServiceUnavailable, "This way of signing in is not set up on the server.")
	case errors.Is(err, ErrProviderUnavailable):
		h.logger.ErrorContext(ctx, "provider failed", slog.Any("error", err))
		return httpx.Fail(http.StatusBadGateway, "The sign-in service did not answer.")
	default:
		return err
	}
}

func response(session Session) api.SessionJSONResponse {
	return api.SessionJSONResponse{
		AccessToken:  session.AccessToken,
		ExpiresIn:    int(AccessTokenLifetime.Seconds()),
		RefreshToken: session.RefreshToken,
		User:         session.User,
	}
}
