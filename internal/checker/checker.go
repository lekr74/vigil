package checker

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/metrics"
	"github.com/asrinfopro/vigil/internal/providers"
)

// Checker runs provider checks on a schedule.
type Checker struct {
	db            *sql.DB
	metrics       *metrics.Metrics
	encryptionKey string

	mu      sync.Mutex
	lastRun map[int64]time.Time // serviceID → last run time
}

// New creates a new Checker.
func New(database *sql.DB, m *metrics.Metrics, encryptionKey string) *Checker {
	return &Checker{
		db:            database,
		metrics:       m,
		encryptionKey: encryptionKey,
		lastRun:       make(map[int64]time.Time),
	}
}

// Start runs the checker loop in the background. It ticks every 30 seconds
// and runs any provider service whose check_interval has elapsed.
func (c *Checker) Start(ctx context.Context) {
	slog.Info("checker: started")

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("checker: stopped")
			return
		case <-ticker.C:
			c.tick(ctx)
		}
	}
}

func (c *Checker) tick(ctx context.Context) {
	services, err := db.ListEnabledProviderServices(c.db)
	if err != nil {
		slog.Error("checker: list services failed", "error", err)
		return
	}

	now := time.Now()
	for _, svc := range services {
		c.mu.Lock()
		last := c.lastRun[svc.ID]
		c.mu.Unlock()

		interval := time.Duration(svc.CheckInterval) * time.Second
		if interval <= 0 {
			interval = 300 * time.Second
		}

		if now.Sub(last) >= interval {
			c.runProvider(ctx, svc)
		}
	}
}

// RunAll triggers all enabled provider services immediately.
func (c *Checker) RunAll(ctx context.Context) {
	services, err := db.ListEnabledProviderServices(c.db)
	if err != nil {
		slog.Error("checker: run all: list services failed", "error", err)
		return
	}
	for _, svc := range services {
		c.runProvider(ctx, svc)
	}
}

// RunService triggers a single provider service by ID.
func (c *Checker) RunService(ctx context.Context, serviceID int64) error {
	svc, err := db.GetServiceDefinition(c.db, serviceID)
	if err != nil {
		return err
	}
	if svc == nil {
		return nil
	}
	c.runProvider(ctx, *svc)
	return nil
}

func (c *Checker) runProvider(ctx context.Context, svc db.ServiceDefinition) {
	start := time.Now()
	logger := slog.With("service", svc.Name, "type", svc.Type)

	factory := providers.Get(svc.Type)
	if factory == nil {
		logger.Warn("checker: no provider registered for type")
		return
	}

	// Decrypt config if encrypted
	configJSON, err := crypto.DecryptIfNeeded(svc.Config, c.encryptionKey)
	if err != nil {
		logger.Error("checker: decrypt config failed", "error", err)
		return
	}

	provider, err := factory(svc.Name, configJSON)
	if err != nil {
		logger.Error("checker: create provider failed", "error", err)
		c.metrics.CheckErrorsTotal.WithLabelValues(svc.Name).Inc()
		return
	}

	if err := provider.Validate(); err != nil {
		logger.Error("checker: validate provider failed", "error", err)
		c.metrics.CheckErrorsTotal.WithLabelValues(svc.Name).Inc()
		return
	}

	results, err := provider.Collect(ctx)
	if err != nil {
		logger.Error("checker: collect failed", "error", err)
		c.metrics.CheckErrorsTotal.WithLabelValues(svc.Name).Inc()
		return
	}

	cr, matchedIDs := Correlate(c.db, svc.ID, results)

	// Mark hosts not returned by the provider as absent
	absent, err := db.MarkHostsAbsentForService(c.db, svc.ID, matchedIDs, time.Now())
	if err != nil {
		logger.Error("checker: mark absent failed", "error", err)
	}

	duration := time.Since(start)

	c.mu.Lock()
	c.lastRun[svc.ID] = time.Now()
	c.mu.Unlock()

	// Update metrics
	c.metrics.CheckDuration.WithLabelValues(svc.Name).Set(duration.Seconds())
	c.metrics.CheckLastRun.WithLabelValues(svc.Name).Set(float64(time.Now().Unix()))
	c.metrics.Refresh()

	logger.Info("checker: run complete",
		"matched", cr.Matched,
		"discovered", cr.Discovered,
		"absent", absent,
		"results", len(results),
		"duration", duration,
	)

	// Audit log
	details, _ := json.Marshal(map[string]any{
		"matched":    cr.Matched,
		"discovered": cr.Discovered,
		"absent":     absent,
		"duration_s": duration.Seconds(),
	})
	db.CreateAuditLog(c.db, &db.AuditLogEntry{
		Username: "system",
		Action:   "check_run",
		Target:   svc.Name,
		Details:  string(details),
	})
}
