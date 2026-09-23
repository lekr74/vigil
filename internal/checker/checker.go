package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/asrinfopro/vigil/internal/activechecks/conditions"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/metrics"
	"github.com/asrinfopro/vigil/internal/notifications"
	"github.com/asrinfopro/vigil/internal/providers"
	"github.com/asrinfopro/vigil/internal/store"
	"golang.org/x/sync/semaphore"
)

// Checker runs provider checks on a schedule.
type Checker struct {
	store         store.Store
	metrics       *metrics.Metrics
	encryptionKey string
	notifier      *notifications.Notifier
	sem           *semaphore.Weighted

	mu      sync.Mutex
	lastRun map[int64]time.Time // serviceID → last run time
}

// New creates a new Checker.
func New(st store.Store, m *metrics.Metrics, encryptionKey string, notifier *notifications.Notifier) *Checker {
	return &Checker{
		store:         st,
		metrics:       m,
		encryptionKey: encryptionKey,
		notifier:      notifier,
		sem:           semaphore.NewWeighted(50),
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
	services, err := c.store.ListEnabledProviderServices()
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

	// Run due active checks
	c.runActiveChecks(ctx)
}

// RunAll triggers all enabled provider services and active checks immediately.
func (c *Checker) RunAll(ctx context.Context) {
	services, err := c.store.ListEnabledProviderServices()
	if err != nil {
		slog.Error("checker: run all: list services failed", "error", err)
		return
	}
	for _, svc := range services {
		c.runProvider(ctx, svc)
	}
	// Also run all due active checks
	c.runActiveChecks(ctx)
}

// RunService triggers a single provider service by ID.
func (c *Checker) RunService(ctx context.Context, serviceID int64) error {
	svc, err := c.store.GetServiceDefinition(serviceID)
	if err != nil {
		return err
	}
	if svc == nil {
		return nil
	}
	c.runProvider(ctx, *svc)
	return nil
}

func (c *Checker) runProvider(ctx context.Context, svc store.ServiceDefinition) {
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

	cr, matchedIDs := Correlate(c.store, svc.ID, results)

	// Mark hosts not returned by the provider as absent
	absent, err := c.store.MarkHostsAbsentForService(svc.ID, matchedIDs, time.Now())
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
	if err := c.store.CreateAuditLog(&store.AuditLogEntry{
		Username: "system",
		Action:   "check_run",
		Target:   svc.Name,
		Details:  string(details),
	}); err != nil {
		logger.Error("checker: create audit log failed", "error", err)
	}
}

// ---------------------------------------------------------------------------
// Active checks
// ---------------------------------------------------------------------------

func (c *Checker) runActiveChecks(ctx context.Context) {
	checks, err := c.store.ListDueActiveChecks()
	if err != nil {
		slog.Error("checker: list due active checks failed", "error", err)
		return
	}

	for _, check := range checks {
		if !c.sem.TryAcquire(1) {
			slog.Warn("checker: max concurrent checks reached, skipping", "check_id", check.ID)
			continue
		}
		go func(check store.ActiveCheck) {
			defer c.sem.Release(1)
			c.executeActiveCheck(ctx, check)
		}(check)
	}
}

func (c *Checker) executeActiveCheck(ctx context.Context, check store.ActiveCheck) {
	logger := slog.With("check_id", check.ID, "plugin", check.PluginType, "target", check.Target)

	plugin, ok := activechecks.Get(check.PluginType)
	if !ok {
		logger.Error("checker: unknown plugin type")
		return
	}

	// Decrypt config if encrypted
	configJSON, err := crypto.DecryptIfNeeded(string(check.Config), c.encryptionKey)
	if err != nil {
		logger.Error("checker: decrypt active check config failed", "error", err)
		return
	}
	check.Config = json.RawMessage(configJSON)

	checkCtx, cancel := context.WithTimeout(ctx, time.Duration(check.Timeout)*time.Second)
	defer cancel()

	result, err := plugin.Execute(checkCtx, check.Target, check.Config)
	if err != nil {
		result = &activechecks.CheckResult{
			Status:    activechecks.StatusDown,
			Message:   err.Error(),
			Timestamp: time.Now(),
			Details:   make(map[string]any),
		}
	}

	// Evaluate conditions
	conditionsMet := true
	if check.Conditions != "" {
		evalCtx := buildEvalContext(result)
		conditionsMet, err = conditions.Evaluate(check.Conditions, evalCtx)
		if err != nil {
			logger.Warn("checker: condition evaluation failed", "error", err)
			conditionsMet = false
		}
		if !conditionsMet {
			result.Status = activechecks.StatusDown
		}
	}

	// Build details JSON
	detailsJSON, _ := json.Marshal(result.Details)

	// Store result
	latencyMs := int(result.Latency.Milliseconds())
	acResult := &store.ActiveCheckResult{
		CheckID:       check.ID,
		Status:        string(result.Status),
		LatencyMs:     &latencyMs,
		Message:       result.Message,
		Details:       detailsJSON,
		ConditionsMet: &conditionsMet,
	}
	if err := c.store.InsertActiveCheckResult(acResult); err != nil {
		logger.Error("checker: insert active check result failed", "error", err)
	}

	// Notify on status transitions
	if c.notifier != nil {
		c.notifier.Process(check, *acResult, check.Hostname)
	}

	// Update next_run_at
	if err := c.store.UpdateNextRunAt(check.ID, check.CheckInterval); err != nil {
		logger.Error("checker: update next_run_at failed", "error", err)
	}

	// Update check_latest for host/service pair (only if service is set)
	if check.ServiceID != nil {
		present := result.Status == activechecks.StatusUp
		if err := c.store.UpsertCheckLatest(check.HostID, *check.ServiceID, present, result.Message); err != nil {
			logger.Error("checker: upsert check_latest failed", "error", err)
		}
	}

	// Refresh metrics
	c.metrics.Refresh()

	logger.Info("checker: active check complete",
		"status", result.Status,
		"latency_ms", latencyMs,
	)
}

func buildEvalContext(result *activechecks.CheckResult) *conditions.EvalContext {
	ctx := &conditions.EvalContext{
		ResponseTime: int(result.Latency.Milliseconds()),
	}

	if v, ok := result.Details["Status"]; ok {
		if n, ok := v.(int); ok {
			ctx.Status = n
		}
	}
	if v, ok := result.Details["Body"]; ok {
		if s, ok := v.(string); ok {
			ctx.Body = s
		}
	}
	if valid, ok := result.Details["AutodiscoverValid"].(bool); ok {
		ctx.AutodiscoverValid = valid
	}
	if v, ok := result.Details["Connected"]; ok {
		if b, ok := v.(bool); ok {
			ctx.Connected = b
		}
	}
	if v, ok := result.Details["CertificateExpirationHours"]; ok {
		if f, ok := v.(float64); ok {
			ctx.CertificateExpirationHours = f
		}
	}
	if v, ok := result.Details["CertificateIssuer"]; ok {
		if s, ok := v.(string); ok {
			ctx.CertificateIssuer = s
		}
	}
	if v, ok := result.Details["PacketLoss"]; ok {
		if f, ok := v.(float64); ok {
			ctx.PacketLoss = f
		}
	}
	if v, ok := result.Details["Latency"]; ok {
		if n, ok := v.(int); ok {
			ctx.Latency = n
		}
	}
	if v, ok := result.Details["DNSRCode"]; ok {
		if s, ok := v.(string); ok {
			ctx.DNSRCode = s
		}
	}
	if v, ok := result.Details["DNSAnswer"]; ok {
		if s, ok := v.(string); ok {
			ctx.DNSAnswer = s
		}
	}

	return ctx
}

// RunActiveCheck triggers a single active check by ID immediately.
func (c *Checker) RunActiveCheck(ctx context.Context, checkID int64) error {
	check, err := c.store.GetActiveCheck(checkID)
	if err != nil {
		return err
	}
	if check == nil {
		return fmt.Errorf("active check not found")
	}
	c.executeActiveCheck(ctx, *check)
	return nil
}
