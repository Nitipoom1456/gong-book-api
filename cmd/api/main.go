package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Nitipoom1456/gong-book-api/internal/api"
	"github.com/Nitipoom1456/gong-book-api/internal/auth"
	"github.com/Nitipoom1456/gong-book-api/internal/entitlements"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/config"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/db"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/log"
	"github.com/Nitipoom1456/gong-book-api/internal/platform/telemetry"
	"github.com/Nitipoom1456/gong-book-api/internal/purge"
	"github.com/Nitipoom1456/gong-book-api/internal/server"
	"github.com/Nitipoom1456/gong-book-api/internal/uploads"
)

var (
	version = "dev"
	commit  = "unknown"
)

const shutdownTimeout = 10 * time.Second

func main() {
	logger := log.New(os.Stdout)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.Error("stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	settings, err := config.Load()
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		return serve(ctx, logger, settings)
	case len(args) == 1 && args[0] == "migrate":
		return db.Migrate(ctx, settings.DatabaseURL)
	case len(args) == 1 && args[0] == "purge":
		return runPurge(ctx, logger, settings)
	default:
		return fmt.Errorf("unknown arguments %q, want none, migrate or purge", args)
	}
}

func runPurge(ctx context.Context, logger *slog.Logger, settings config.Config) error {
	photos, err := uploads.NewStorage(settings.Storage)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return purge.Run(ctx, pool, photos, logger, time.Now())
}

func serve(ctx context.Context, logger *slog.Logger, settings config.Config) (err error) {
	stopTelemetry, err := telemetry.Start(ctx, settings.OTLPEndpoint, version)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, settings.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	accessTokens, err := auth.NewAccessTokens(settings.JWTSecret)
	if err != nil {
		return err
	}
	apple, err := auth.NewApple(settings.Apple, auth.LiveProviders)
	if err != nil {
		return err
	}
	photos, err := uploads.NewStorage(settings.Storage)
	if err != nil {
		return err
	}
	purchases, err := entitlements.NewRevenueCat(settings.RevenueCat, pool, entitlements.LiveRevenueCat)
	if err != nil {
		return err
	}
	google := auth.NewGoogle(settings.GoogleClientIDs, auth.LiveProviders)

	gin.SetMode(gin.ReleaseMode)
	engine, err := server.New(server.Dependencies{
		Config:        settings,
		Logger:        logger,
		Pool:          pool,
		Authenticator: accessTokens,
		Sessions:      auth.NewSessions(pool, accessTokens, apple, google),
		Apple:         apple,
		Photos:        photos,
		Purchases:     purchases,
		Version:       api.Version{Version: version, Commit: commit},
	})
	if err != nil {
		return err
	}
	httpServer := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(int(settings.Port))),
		Handler:           engine,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	logger.Info("listening",
		slog.String("address", httpServer.Addr),
		slog.String("environment", string(settings.Environment)),
		slog.String("version", version),
		slog.Bool("devRoutes", settings.DevRoutes()),
		slog.Bool("signInWithApple", apple != nil),
		slog.Bool("signInWithGoogle", google != nil),
		slog.Bool("photoUploads", photos != nil),
		slog.Bool("purchases", purchases != nil),
	)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	deadline, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return errors.Join(httpServer.Shutdown(deadline), stopTelemetry(deadline))
}
