package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/asrinfopro/vigil/internal/sentinel"

	// Register all active check plugins
	_ "github.com/asrinfopro/vigil/internal/activechecks/plugins"
)

func main() {
	configPath := flag.String("config", "sentinel-config.yaml", "path to sentinel config file")
	setupListen := flag.String("setup-listen", ":8080", "listen address for setup web server")
	flag.Parse()

	slog.Info("vigil-sentinel starting", "config", *configPath)

	cfg, err := sentinel.LoadConfig(*configPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	activechecks.AllowPrivateTargets = cfg.Sentinel.AllowPrivateTargets

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle signals for graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		slog.Info("received signal, shutting down", "signal", sig)
		cancel()
	}()

	// If token is missing, start setup web server for registration
	if cfg.NeedsSetup() {
		slog.Info("no token configured — starting setup server", "listen", *setupListen)
		cfg, err = sentinel.RunSetup(ctx, *configPath, cfg, *setupListen)
		if err != nil {
			slog.Error("setup failed", "error", err)
			os.Exit(1)
		}
		slog.Info("setup complete, starting sentinel")
	}

	runner := sentinel.NewRunner(cfg)
	if err := runner.Run(ctx); err != nil {
		slog.Error("sentinel runner failed", "error", err)
		os.Exit(1)
	}

	slog.Info("vigil-sentinel stopped")
}
