package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	probing "github.com/prometheus-community/pro-bing"
)

type PingConfig struct {
	Count      int  `json:"count"`
	IntervalMs int  `json:"interval_ms"`
	Privileged bool `json:"privileged"`
}

type PingPlugin struct{}

func NewPingPlugin() *PingPlugin { return &PingPlugin{} }

func (p *PingPlugin) Type() string { return "ping" }

func (p *PingPlugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return nil
	}
	var cfg PingConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid Ping config: %w", err)
	}
	if cfg.Count < 0 {
		return fmt.Errorf("count must be >= 0")
	}
	if cfg.IntervalMs < 0 {
		return fmt.Errorf("interval_ms must be >= 0")
	}
	return nil
}

func (p *PingPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"count":4,"interval_ms":500,"privileged":false}`)
}

func (p *PingPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	var cfg PingConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid Ping config: %w", err)
		}
	}
	if cfg.Count <= 0 {
		cfg.Count = 4
	}
	if cfg.IntervalMs <= 0 {
		cfg.IntervalMs = 500
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	pinger, err := probing.NewPinger(target)
	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Failed to create pinger: %v", err)
		result.Error = err
		return result, nil
	}

	pinger.Count = cfg.Count
	pinger.Interval = time.Duration(cfg.IntervalMs) * time.Millisecond
	pinger.SetPrivileged(cfg.Privileged)

	// Set timeout from context
	if deadline, ok := ctx.Deadline(); ok {
		pinger.Timeout = time.Until(deadline)
	} else {
		pinger.Timeout = 10 * time.Second
	}

	start := time.Now()
	err = pinger.RunWithContext(ctx)
	latency := time.Since(start)

	stats := pinger.Statistics()

	result.Latency = stats.AvgRtt

	packetLoss := stats.PacketLoss
	avgLatency := int(stats.AvgRtt.Milliseconds())

	result.Details["PacketLoss"] = packetLoss
	result.Details["Latency"] = avgLatency
	result.Details["ResponseTime"] = avgLatency
	result.Details["TotalDuration"] = int(latency.Milliseconds())
	result.Details["PacketsSent"] = stats.PacketsSent
	result.Details["PacketsRecv"] = stats.PacketsRecv

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Ping failed: %v", err)
		result.Error = err
		return result, nil
	}

	// Determine status based on packet loss
	switch {
	case packetLoss >= 100:
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("100%% packet loss to %s", target)
	case packetLoss > 0:
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("%.0f%% packet loss to %s (avg %dms)", packetLoss, target, avgLatency)
	default:
		result.Status = activechecks.StatusUp
		result.Message = fmt.Sprintf("Ping %s: %d packets, 0%% loss, avg %dms", target, stats.PacketsSent, avgLatency)
	}

	return result, nil
}
