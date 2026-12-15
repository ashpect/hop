package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	// Embed the IANA tzdata so timezone validation (PUT /me) and the future
	// time-of-day policy evaluation work even on hosts with no zoneinfo files.
	_ "time/tzdata"

	"github.com/conscience-ai/netlayer/internal/app/config"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/rules"
	"github.com/conscience-ai/netlayer/internal/server"
)

func main() {
	// Load configuration
	config, err := config.LoadConfig()
	if err != nil {
		slog.Error("loading config", "err", err)
		os.Exit(1)
	}

	// Logging: one slog handler for the whole process, leveled via LOG_LEVEL
	// (debug|info|warn|error, default info). slog.SetDefault also routes the
	// legacy log package through this handler, so nothing prints around it.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: config.LogLevel,
	})))

	// Loud-but-non-fatal boot warnings for dev-grade secrets. Fine locally;
	// a hosted broker must set these (see sample.env).
	if !config.Cipher.Active() {
		slog.Warn("ENCRYPTION_KEY not set — daemon secrets and agent inbound tokens are stored in plaintext (fine for local dev; set it on a hosted broker)")
	}
	if config.ClerkIssuer == "" {
		slog.Warn("CLERK_ISSUER not set — sign in with Google via Clerk is disabled; /api/v1/auth/clerk* answer 501 (password login is unaffected)")
	}
	// Its own handler, so LOG_LEVEL cannot hide it: a RULES_ENABLED or
	// ALLOW_PRIVATE_ENDPOINTS value the server did not take shows at boot.
	slog.New(slog.NewTextHandler(os.Stderr, nil)).Info("settings", "rules_enabled", config.RulesEnabled, "allow_private_endpoints", config.AllowPrivateEndpoints)

	// The rule conversation's traces go to Phoenix when
	// OTEL_EXPORTER_OTLP_TRACES_ENDPOINT is its full /v1/traces address.
	stopTracing := rules.StartTracing(config.TracesEndpoint)

	// Initialize database
	dsn := config.GetDSN()
	database, err := db.InitDB(dsn)
	if err != nil {
		slog.Error("initializing database", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := database.Close(); err != nil {
			slog.Error("closing db", "err", err)
		}
	}()

	// Seed the builtin resource taxonomy and backfill every user's builtin
	// resource instances. All three calls are idempotent — safe on every boot.
	if err := database.PopulateDefaultResources(); err != nil {
		slog.Error("seeding resource types", "err", err)
		os.Exit(1)
	}
	if err := database.PopulateDefaultPermissions(); err != nil {
		slog.Error("seeding resource permissions", "err", err)
		os.Exit(1)
	}
	if err := database.PopulateDefaultUserResources(); err != nil {
		slog.Error("backfilling user resources", "err", err)
		os.Exit(1)
	}

	// Create and start server
	srv := server.New(config, database)
	srv.Start()

	// Graceful shutdown
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	<-stop // block until signal
	slog.Info("shutdown signal received")

	// Shutdown server, give 10 seconds to complete
	if err := srv.Shutdown(10 * time.Second); err != nil {
		slog.Error("graceful shutdown failed", "err", err)
	} else {
		slog.Info("server shutdown completed")
	}

	// The spans still queued get about one second: a collector that is down
	// or hanging must not hold up the exit.
	flushCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	if err := stopTracing(flushCtx); err != nil {
		slog.Warn("tracing: spans lost at shutdown", "err", err)
	}
	cancel()

	// TODO : cleanup remaining tasks here
}
