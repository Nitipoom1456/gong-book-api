package entitlements

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const TypeRequired = "entitlements/required"

func RequirePaid(store *Store, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		userID, ok := auth.UserID(ctx)
		if !ok {
			httpx.Abort(c, http.StatusUnauthorized, httpx.TypeBlank, "")
			return
		}
		paid, err := store.IsPaid(ctx, userID)
		if err != nil {
			logger.ErrorContext(ctx, "read entitlement", slog.Any("error", err))
			httpx.Abort(c, http.StatusInternalServerError, httpx.TypeBlank, "")
			return
		}
		if !paid {
			httpx.Abort(c, http.StatusForbidden, TypeRequired, "This needs the lifetime purchase.")
		}
	}
}
