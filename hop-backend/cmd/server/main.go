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
	"github.com/conscience-ai/netlayer/internal/app/fakemodel"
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

	// Its own handler, so LOG_LEVEL cannot hide it: a RULES_ENABLED value the
	// server did not take, a fake model, or Google sign in and its stand-in,
	// show at boot.
	boot := slog.New(slog.NewTextHandler(os.Stderr, nil))
	boot.Info("settings", "rules_enabled", config.RulesEnabled, "ask_budget_per_week", config.AskBudget,
		"google_sign_in", config.GoogleOn())
	if !config.GoogleOn() && (config.GoogleClientID != "" || config.GoogleClientSecret != "") {
		boot.Warn("Google sign in is off: GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET are both needed")
	}
	if config.FakeGoogle != "" {
		boot.Warn("Google sign in goes to a stand-in Google, for tests only", "fake_google", config.FakeGoogle)
	}
	if config.FakeModel != "" {
		// A script that cannot be read or parsed stops the server here.
		if _, err := fakemodel.Load(config.FakeModel); err != nil {
			slog.Error("loading the fake model", "err", err)
			os.Exit(1)
		}
		boot.Info("settings", "fake_model", config.FakeModel)
	}
	if config.AppDir != "" {
		boot.Info("settings", "app", config.AppDir)
	} else {
		boot.Info("settings", "app", "not served: no APP_DIR, and no folder app next to the server")
	}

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
