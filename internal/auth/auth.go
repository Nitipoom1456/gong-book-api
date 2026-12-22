package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
)

var ErrInvalidToken = errors.New("invalid token")

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (userID uuid.UUID, err error)
}

type RejectAll struct{}

func (RejectAll) Authenticate(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, ErrInvalidToken
}

type userIDKey struct{}

func UserID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	return id, ok
}

func Require(authenticator Authenticator, logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok {
			unauthorized(c, "Send an access token in the Authorization header.")
			return
		}
		userID, err := authenticator.Authenticate(ctx, token)
		if errors.Is(err, ErrInvalidToken) {
			unauthorized(c, "The access token is not valid.")
			return
		}
		if err != nil {
			logger.ErrorContext(ctx, "authenticate", slog.Any("error", err))
			httpx.Abort(c, http.StatusInternalServerError, httpx.TypeBlank, "")
			return
		}
		c.Request = c.Request.WithContext(context.WithValue(ctx, userIDKey{}, userID))
	}
}

func bearerToken(header string) (string, bool) {
	scheme, token, _ := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	return token, strings.EqualFold(scheme, "Bearer") && token != ""
}

func unauthorized(c *gin.Context, detail string) {
	c.Header("WWW-Authenticate", "Bearer")
	httpx.Abort(c, http.StatusUnauthorized, httpx.TypeBlank, detail)
}
