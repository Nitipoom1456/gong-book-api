package httpx

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
)

const TypeBlank = "about:blank"

func NewProblem(ctx context.Context, status int, kind, detail string) api.Problem {
	problem := api.Problem{
		Type:      kind,
		Title:     http.StatusText(status),
		Status:    status,
		RequestID: log.RequestID(ctx),
	}
	if detail != "" {
		problem.Detail = &detail
	}
	return problem
}

func Abort(c *gin.Context, status int, kind, detail string) {
	c.Header("Content-Type", "application/problem+json")
	c.AbortWithStatusJSON(status, NewProblem(c.Request.Context(), status, kind, detail))
}
