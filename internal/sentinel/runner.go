package sentinel

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/asrinfopro/vigil/internal/activechecks/conditions"
)

// Runner is the main sentinel loop that pulls config and executes checks.
type Runner struct {
	cfg    *Config
	client *Client

	mu        sync.Mutex
	checks    []RemoteCheck
	nextRunAt map[int64]time.Time // checkID → next run time

	ipv6mu  sync.RWMutex
	hasIPv6 bool
}

// NewRunner creates a new sentinel runner.
func NewRunner(cfg *Config) *Runner {
	return &Runner{
		cfg:       cfg,
		client:    NewClient(cfg.Vigil.URL, cfg.Vigil.Token),
		nextRunAt: make(map[int64]time.Time),
	}
}

// Run starts the sentinel. It blocks until the context is cancelled.
func (r *Runner) Run(ctx context.Context) error {
	slog.Info("sentinel: starting", "name", r.cfg.Sentinel.Name, "server", r.cfg.Vigil.URL)

	// Detect IPv6 connectivity at startup
	r.refreshIPv6()

	// Initial config fetch
	if err := r.pullConfig(); err != nil {
		slog.Error("sentinel: initial config fetch failed", "error", err)
		// Continue anyway, will retry on next tick
	}

	pollInterval := time.Duration(r.cfg.Sentinel.PollInterval) * time.Second
	configTicker := time.NewTicker(pollInterval)
	defer configTicker.Stop()

	checkTicker := time.NewTicker(10 * time.Second)
	defer checkTicker.Stop()

	ipv6Ticker := time.NewTicker(5 * time.Minute)
	defer ipv6Ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("sentinel: shutting down")
			return nil
		case <-configTicker.C:
			if err := r.pullConfig(); err != nil {
				slog.Error("sentinel: config fetch failed", "error", err)
			}
		case <-checkTicker.C:
			r.runDueChecks(ctx)
		case <-ipv6Ticker.C:
			r.refreshIPv6()
		}
	}
}

func (r *Runner) pullConfig() error {
	resp, err := r.client.FetchConfig(r.cfg.Sentinel.Name)
	if err != nil {
		return err
	}

	r.mu.Lock()
	r.checks = resp.Checks
	r.mu.Unlock()

	slog.Info("sentinel: config loaded", "checks", len(resp.Checks))
	return nil
}

func (r *Runner) runDueChecks(ctx context.Context) {
	r.mu.Lock()
	checks := make([]RemoteCheck, len(r.checks))
	copy(checks, r.checks)
	r.mu.Unlock()

	now := time.Now()
	for _, check := range checks {
		r.mu.Lock()
		next := r.nextRunAt[check.ID]
		r.mu.Unlock()

		if now.Before(next) {
			continue
		}

		go r.executeCheck(ctx, check)

		// Schedule next run
		interval := time.Duration(check.CheckInterval) * time.Second
		if interval < 10*time.Second {
			interval = 10 * time.Second
		}
		r.mu.Lock()
		r.nextRunAt[check.ID] = now.Add(interval)
		r.mu.Unlock()
	}
}

func (r *Runner) refreshIPv6() {
	has := checkIPv6Connectivity()
	r.ipv6mu.Lock()
	changed := r.hasIPv6 != has
	r.hasIPv6 = has
	r.ipv6mu.Unlock()
	if changed {
		slog.Info("sentinel: IPv6 connectivity changed", "has_ipv6", has)
	} else {
		slog.Debug("sentinel: IPv6 connectivity check", "has_ipv6", has)
	}
}

func (r *Runner) executeCheck(ctx context.Context, check RemoteCheck) {
	logger := slog.With("check_id", check.ID, "plugin", check.PluginType, "target", check.Target)

	// Skip IPv6 checks if sentinel has no IPv6 connectivity
	if activechecks.IsIPv6Plugin(check.PluginType) {
		r.ipv6mu.RLock()
		hasIPv6 := r.hasIPv6
		r.ipv6mu.RUnlock()

		if !hasIPv6 {
			logger.Debug("sentinel: skipping IPv6 check (no connectivity)")
			skipped := "skipped"
			zero := 0
			met := true
			payload := CheckResultPayload{
				CheckID:       check.ID,
				Status:        skipped,
				LatencyMs:     &zero,
				Message:       "sentinel has no IPv6 connectivity",
				ConditionsMet: &met,
			}
			if err := r.client.PushResults(r.cfg.Sentinel.Name, []CheckResultPayload{payload}, WithIPv6Status(false)); err != nil {
				logger.Error("sentinel: failed to push skipped result", "error", err)
			}
			return
		}
	}

	plugin, ok := activechecks.Get(check.PluginType)
	if !ok {
		logger.Error("sentinel: unknown plugin type")
		return
	}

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
			logger.Warn("sentinel: condition evaluation failed", "error", err)
			conditionsMet = false
		}
		if !conditionsMet {
			result.Status = activechecks.StatusDown
		}
	}

	latencyMs := int(result.Latency.Milliseconds())
	detailsJSON, _ := json.Marshal(result.Details)

	payload := CheckResultPayload{
		CheckID:       check.ID,
		Status:        string(result.Status),
		LatencyMs:     &latencyMs,
		Message:       result.Message,
		Details:       detailsJSON,
		ConditionsMet: &conditionsMet,
	}

	r.ipv6mu.RLock()
	ipv6Status := r.hasIPv6
	r.ipv6mu.RUnlock()

	if err := r.client.PushResults(r.cfg.Sentinel.Name, []CheckResultPayload{payload}, WithIPv6Status(ipv6Status)); err != nil {
		logger.Error("sentinel: failed to push result", "error", err)
		return
	}

	logger.Info("sentinel: check complete", "status", result.Status, "latency_ms", latencyMs)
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
