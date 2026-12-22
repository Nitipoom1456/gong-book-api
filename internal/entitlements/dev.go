package entitlements

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

const DevHeader = "X-Dev-Token"

func RegisterDevRoutes(router gin.IRouter, store *Store, token string, logger *slog.Logger) {
	routes := router.Group("/dev/entitlements", requireDevToken(token))
	routes.POST("/:userId", change(store.Grant, logger))
	routes.DELETE("/:userId", change(store.Revoke, logger))
}

func requireDevToken(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader(DevHeader)), []byte(token)) != 1 {
			httpx.Abort(c, http.StatusUnauthorized, httpx.TypeBlank, "")
		}
	}
}

func change(apply func(context.Context, uuid.UUID) error, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, err := uuid.Parse(c.Param("userId"))
		if err != nil {
			httpx.Abort(c, http.StatusBadRequest, httpx.TypeBlank, "The user id is not a UUID.")
			return
		}
		err = apply(c.Request.Context(), userID)
		if errors.Is(err, ErrUnknownUser) {
			httpx.Abort(c, http.StatusNotFound, httpx.TypeBlank, "There is no such user.")
			return
		}
		if err != nil {
			logger.ErrorContext(c.Request.Context(), "change entitlement", slog.Any("error", err))
			httpx.Abort(c, http.StatusInternalServerError, httpx.TypeBlank, "")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
