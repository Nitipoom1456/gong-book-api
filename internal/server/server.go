package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"github.com/Nitipoom1456/gong-book-api/internal/account"
	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/bookstores"
	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/httpx"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/telemetry"
	"github.com/Nitipoom1456/gong-book-api/internal/sync"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

const (
	authAttemptEvery = 2 * time.Second
	authBurst        = 10
	storeCheckEvery  = 5 * time.Second
	storeCheckBurst  = 5
	configEvery      = 100 * time.Millisecond
	configBurst      = 100
	smallBodyLimit   = 64 << 10
	syncBodyLimit    = 8 << 20
	readinessTimeout = 2 * time.Second
)

type Dependencies struct {
	Config        config.Config
	Logger        *slog.Logger
	Pool          *pgxpool.Pool
	Authenticator auth.Authenticator
	Sessions      *auth.Sessions
	Apple         *auth.Apple
	Photos        *uploads.Storage
	Purchases     *entitlements.RevenueCat
	Version       api.Version
}

func New(d Dependencies) (*gin.Engine, error) {
	engine := gin.New()
	engine.ContextWithFallback = true
	engine.HandleMethodNotAllowed = true
	if err := engine.SetTrustedProxies(d.Config.TrustedProxies); err != nil {
		return nil, err
	}
	engine.NoRoute(abortWith(http.StatusNotFound))
	engine.NoMethod(abortWith(http.StatusMethodNotAllowed))

	store := entitlements.NewStore(d.Pool)
	paid := entitlements.RequirePaid(store, d.Logger)
	engine.Use(
		otelgin.Middleware(telemetry.ServiceName),
		httpx.RequestID(),
		httpx.LogRequests(d.Logger),
		httpx.Recover(d.Logger),
		under(httpx.LimitByIP(authAttemptEvery, authBurst), "/v1/auth/", "/v1/me/sign-ins/"),
		under(httpx.LimitByIP(storeCheckEvery, storeCheckBurst), "/v1/me/entitlements/"),
		under(httpx.LimitByIP(configEvery, configBurst), "/v1/config/"),
		under(httpx.LimitBody(smallBodyLimit), "/v1/auth/", "/v1/me/sign-ins/", "/v1/uploads/", entitlements.WebhookPath),
		under(httpx.NoStore, "/v1/auth/", "/v1/uploads/", "/v1/config/"),
		except(auth.Require(d.Authenticator, d.Logger), "/v1/auth/", "/v1/config/", entitlements.WebhookPath),
		under(paid, "/v1/sync/", "/v1/uploads/"),
		under(httpx.LimitBody(syncBodyLimit), "/v1/sync/"),
	)

	routes := handlers{
		system{d.Pool, d.Version},
		auth.NewHandler(d.Sessions, d.Logger),
		account.NewHandler(d.Pool, d.Apple, d.Photos, d.Logger),
		sync.NewHandler(d.Pool),
		uploads.NewHandler(d.Photos),
		entitlements.NewHandler(d.Purchases, d.Logger),
		bookstores.NewHandler(d.Pool),
	}
	api.RegisterHandlersWithOptions(engine,
		api.NewStrictHandlerWithOptions(routes, nil, strictOptions(d.Logger)),
		api.GinServerOptions{ErrorHandler: func(c *gin.Context, err error, status int) {
			httpx.Abort(c, status, httpx.TypeBlank, err.Error())
		}},
	)
	engine.POST(auth.AppleCallbackPath, auth.AppleCallback(d.Config.AndroidPackage))
	engine.POST(entitlements.WebhookPath, entitlements.Webhook(d.Purchases, d.Logger))
	if d.Config.DevRoutes() {
		entitlements.RegisterDevRoutes(engine, store, d.Config.DevToken, d.Logger)
	}
	return engine, nil
}

func under(guard gin.HandlerFunc, prefixes ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if hasPrefix(c.FullPath(), prefixes) {
			guard(c)
		}
	}
}

func except(guard gin.HandlerFunc, prefixes ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.HasPrefix(c.FullPath(), "/v1/") && !hasPrefix(c.FullPath(), prefixes) {
			guard(c)
		}
	}
}

func hasPrefix(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func abortWith(status int) gin.HandlerFunc {
	return func(c *gin.Context) { httpx.Abort(c, status, httpx.TypeBlank, "") }
}

func strictOptions(logger *slog.Logger) api.StrictGinServerOptions {
	failed := func(c *gin.Context, err error) {
		if failure, ok := errors.AsType[*httpx.Failure](err); ok {
			httpx.Abort(c, failure.Status, failure.Kind, failure.Detail)
			return
		}
		logger.ErrorContext(c.Request.Context(), "handler failed", slog.Any("error", err))
		httpx.Abort(c, http.StatusInternalServerError, httpx.TypeBlank, "")
	}
	return api.StrictGinServerOptions{
		RequestErrorHandlerFunc: func(c *gin.Context, err error) {
			status := http.StatusBadRequest
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				status = http.StatusRequestEntityTooLarge
			}
			httpx.Abort(c, status, httpx.TypeBlank, err.Error())
		},
		HandlerErrorFunc:         failed,
		ResponseErrorHandlerFunc: failed,
	}
}

type (
	authRoutes      = auth.Handler
	accountRoutes   = account.Handler
	syncRoutes      = sync.Handler
	uploadRoutes    = uploads.Handler
	purchaseRoutes  = entitlements.Handler
	bookstoreRoutes = bookstores.Handler
)

type handlers struct {
	system
	authRoutes
	accountRoutes
	syncRoutes
	uploadRoutes
	purchaseRoutes
	bookstoreRoutes
}

type system struct {
	pool    *pgxpool.Pool
	version api.Version
}

var ok = api.StatusJSONResponse{Status: api.Ok}

func (system) GetHealth(context.Context, api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	return api.GetHealth200JSONResponse{StatusJSONResponse: ok}, nil
}

func (s system) GetReadiness(ctx context.Context, _ api.GetReadinessRequestObject) (api.GetReadinessResponseObject, error) {
	ping, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()
	if err := s.pool.Ping(ping); err != nil {
		problem := httpx.NewProblem(ctx, http.StatusServiceUnavailable, httpx.TypeBlank, "The database is not reachable.")
		return api.GetReadiness503ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: api.ProblemApplicationProblemPlusJSONResponse(problem),
		}, nil
	}
	return api.GetReadiness200JSONResponse{StatusJSONResponse: ok}, nil
}

func (s system) GetVersion(context.Context, api.GetVersionRequestObject) (api.GetVersionResponseObject, error) {
	return api.GetVersion200JSONResponse(s.version), nil
}
