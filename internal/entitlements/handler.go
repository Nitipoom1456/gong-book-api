package entitlements

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const purchasesOff = "Purchases are not set up on this server."

type Handler struct {
	purchases *RevenueCat
	logger    *slog.Logger
}

func NewHandler(purchases *RevenueCat, logger *slog.Logger) Handler {
	return Handler{purchases, logger}
}

func (h Handler) RefreshEntitlements(ctx context.Context, _ api.RefreshEntitlementsRequestObject) (api.RefreshEntitlementsResponseObject, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, httpx.Fail(http.StatusUnauthorized, "Sign in again.")
	}
	if h.purchases == nil {
		return nil, httpx.Fail(http.StatusServiceUnavailable, purchasesOff)
	}
	paid, err := h.purchases.Refresh(ctx, userID)
	switch {
	case errors.Is(err, ErrUnknownUser):
		return nil, httpx.Fail(http.StatusUnauthorized, "This account was deleted.")
	case errors.Is(err, ErrRevenueCat):
		h.logger.ErrorContext(ctx, "refresh entitlements", slog.Any("error", err))
		return nil, httpx.Fail(http.StatusBadGateway, "The purchase could not be checked. Try again.")
	case err != nil:
		return nil, err
	}
	return api.RefreshEntitlements200JSONResponse{Lifetime: paid}, nil
}
