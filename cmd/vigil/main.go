package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	_ "github.com/asrinfopro/vigil/internal/activechecks/plugins" // register active check plugins
	"github.com/asrinfopro/vigil/internal/api"
	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/checker"
	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/housekeeping"
	"github.com/asrinfopro/vigil/internal/metrics"
	"github.com/asrinfopro/vigil/internal/notifications"
	_ "github.com/asrinfopro/vigil/internal/providers" // register provider factories
	"github.com/asrinfopro/vigil/internal/store"
	"github.com/asrinfopro/vigil/internal/version"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	slog.Info("vigil starting", "version", version.Version, "commit", version.Commit, "config", *configPath)

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	activechecks.AllowPrivateTargets = cfg.AllowPrivateTargets

	var relational store.OpenedStore
	switch cfg.Database.EffectiveDriver() {
	case "sqlite":
		relational, err = store.OpenSQLite(cfg.Database.Path)
	case "postgres":
		relational, err = store.OpenPostgres(store.PostgresOptions{
			Host:         cfg.Database.Postgres.Host,
			Port:         cfg.Database.Postgres.Port,
			Database:     cfg.Database.Postgres.Database,
			Username:     cfg.Database.Postgres.Username,
			Password:     cfg.Database.Postgres.Password,
			SSLMode:      cfg.Database.Postgres.SSLMode,
			MaxOpenConns: cfg.Database.Postgres.MaxOpenConns,
			MaxIdleConns: cfg.Database.Postgres.MaxIdleConns,
		})
		if err == nil {
			slog.Info("postgres backend enabled")
		}
	default:
		slog.Error("unsupported relational backend", "driver", cfg.Database.EffectiveDriver())
		os.Exit(1)
	}
	if err != nil {
		slog.Error("failed to open store", "driver", cfg.Database.EffectiveDriver(), "error", err)
		os.Exit(1)
	}

	var st store.OpenedStore = relational
	switch cfg.TimeSeries.EffectiveDriver() {
	case "sqlite":
	case "influxdb":
		influxStore, openErr := store.OpenInfluxActiveChecks(store.InfluxActiveCheckOptions{
			URL:       cfg.TimeSeries.InfluxDB.URL,
			Token:     cfg.TimeSeries.InfluxDB.Token,
			Org:       cfg.TimeSeries.InfluxDB.Org,
			Bucket:    cfg.TimeSeries.InfluxDB.Bucket,
			UserAgent: "vigil",
		})
		if openErr != nil {
			_ = relational.Close()
			slog.Error("failed to open timeseries store", "driver", cfg.TimeSeries.EffectiveDriver(), "error", openErr)
			os.Exit(1)
		}
		st = store.NewCompositeStore(relational, influxStore)
		slog.Info("influxdb active-check history enabled", "bucket", cfg.TimeSeries.InfluxDB.Bucket)
	default:
		_ = relational.Close()
		slog.Error("unsupported timeseries backend", "driver", cfg.TimeSeries.EffectiveDriver())
		os.Exit(1)
	}
	defer st.Close()

	// Migrate unencrypted service configs if encryption_key is set
	if cfg.EncryptionKey != "" {
		migrateServiceConfigs(st, cfg.EncryptionKey)
	}

	// Ensure all hosts have expectations for all provider services
	if n, err := st.EnsureAllDefaultExpectations(); err != nil {
		slog.Error("migration: failed to ensure default expectations", "error", err)
	} else if n > 0 {
		slog.Info("migration: created default expectations", "count", n)
	}

	m := metrics.New(st)
	m.Refresh()

	// Start notification service
	notifier := notifications.New(st, cfg.EncryptionKey)

	// Start checker (provider scheduler)
	chk := checker.New(st, m, cfg.EncryptionKey, notifier)

	// Initialize OIDC auth (unless dev_mode)
	var oidcAuth *auth.OIDCAuth
	if !cfg.Auth.DevMode && cfg.Auth.OIDC.IssuerURL != "" {
		var err error
		oidcAuth, err = auth.NewOIDCAuth(context.Background(), cfg.Auth.OIDC)
		if err != nil {
			slog.Error("failed to initialize OIDC auth", "error", err)
			os.Exit(1)
		}
		oidcAuth.Store = st
		slog.Info("OIDC auth initialized", "issuer", cfg.Auth.OIDC.IssuerURL)
	} else {
		slog.Info("running in dev mode (no authentication)")
	}

	srv := &api.Server{
		Store:    st,
		Config:   cfg,
		Metrics:  m,
		Checker:  chk,
		OIDCAuth: oidcAuth,
		Notifier: notifier,
	}

	router := api.NewRouter(srv)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Exchange monitoring has a dedicated channel and persisted alert state.
	// It remains inactive until exchange_monitor_config is explicitly enabled.
	exchangeMonitor := notifications.NewExchangeMonitor(st, cfg.EncryptionKey)
	go exchangeMonitor.Start(ctx)

	// Start housekeeping pruner
	pruner := housekeeping.NewPruner(st, cfg.Housekeeping.AuditRetentionDays, cfg.Housekeeping.PruneInterval)
	go pruner.Start(ctx)

	// Start provider checker
	go chk.Start(ctx)

	// Start metrics server on separate port
	metricsSrv := &http.Server{
		Addr:         cfg.Server.MetricsListen,
		Handler:      m.Handler(),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}
	go func() {
		slog.Info("metrics server starting", "addr", cfg.Server.MetricsListen)
		if err := metricsSrv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("metrics server error", "error", err)
		}
	}()

	// Start main HTTP server
	mainSrv := &http.Server{
		Addr:         cfg.Server.Listen,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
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

// migrateServiceConfigs encrypts any service configs that are still in plaintext.
func migrateServiceConfigs(st store.RelationalStore, encryptionKey string) {
	services, err := st.ListServiceDefinitions("", nil)
	if err != nil {
		slog.Error("migration: failed to list services", "error", err)
		return
	}

	migrated := 0
	for _, svc := range services {
		if svc.Config == "" || crypto.IsEncrypted(svc.Config) {
			continue
		}
		encrypted, err := crypto.Encrypt(svc.Config, encryptionKey)
		if err != nil {
			slog.Error("migration: failed to encrypt config", "service", svc.Name, "error", err)
			continue
		}
		svc.Config = encrypted
		if err := st.UpdateServiceDefinition(&svc); err != nil {
			slog.Error("migration: failed to update service", "service", svc.Name, "error", err)
			continue
		}
		migrated++
	}

	if migrated > 0 {
		slog.Info("migration: encrypted service configs", "count", migrated)
	}
}
