package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/asrinfopro/vigil/internal/api"
	"github.com/asrinfopro/vigil/internal/checker"
	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/housekeeping"
	"github.com/asrinfopro/vigil/internal/metrics"
	_ "github.com/asrinfopro/vigil/internal/providers" // register provider factories
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	slog.Info("vigil starting", "config", *configPath)

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	database, err := db.Open(cfg.Database.Path)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	m := metrics.New(database)
	m.Refresh()

	// Start checker (provider scheduler)
	chk := checker.New(database, m)

	srv := &api.Server{
		DB:      database,
		Config:  cfg,
		Metrics: m,
		Checker: chk,
	}

	router := api.NewRouter(srv)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start housekeeping pruner
	pruner := housekeeping.NewPruner(database, cfg.Housekeeping.AuditRetentionDays, cfg.Housekeeping.PruneInterval)
	go pruner.Start(ctx)

	// Start provider checker
	go chk.Start(ctx)

	// Start metrics server on separate port
	metricsSrv := &http.Server{
		Addr:    cfg.Server.MetricsListen,
		Handler: m.Handler(),
	}
	go func() {
		slog.Info("metrics server starting", "addr", cfg.Server.MetricsListen)
		if err := metricsSrv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("metrics server error", "error", err)
		}
	}()

	// Start main HTTP server
	mainSrv := &http.Server{
		Addr:    cfg.Server.Listen,
		Handler: router,
	}

	go func() {
		slog.Info("main server starting", "addr", cfg.Server.Listen)
		if err := mainSrv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("main server error", "error", err)
		}
	}()

	// Wait for shutdown signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	slog.Info("shutdown signal received", "signal", sig)

	cancel()
	mainSrv.Shutdown(context.Background())
	metricsSrv.Shutdown(context.Background())

	slog.Info("vigil stopped")
}
