package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

type TCPConfig struct {
	BannerCheck string `json:"banner_check"`
	SendData    string `json:"send_data"`
}

type TCPPlugin struct{}

func NewTCPPlugin() *TCPPlugin {
	return &TCPPlugin{}
}

func (p *TCPPlugin) Type() string { return "tcp" }

func (p *TCPPlugin) Validate(config json.RawMessage) error {
	if len(config) > 0 {
		var cfg TCPConfig
		if err := json.Unmarshal(config, &cfg); err != nil {
			return fmt.Errorf("invalid TCP config: %w", err)
		}
	}
	return nil
}

func (p *TCPPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"banner_check":"","send_data":""}`)
}

func (p *TCPPlugin) Meta() activechecks.PluginMeta {
	return activechecks.PluginMeta{
		DisplayName:   "TCP",
		Placeholder:   "host:port",
		ConditionHint: "Connected == true && ResponseTime < 100",
	}
}

func (p *TCPPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	host, _, _ := net.SplitHostPort(target)
	if host == "" {
		host = target
	}
	if err := activechecks.IsAllowedTarget(host); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	var cfg TCPConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid TCP config: %w", err)
		}
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	// Derive timeout from context deadline
	var timeout time.Duration
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	} else {
		timeout = 10 * time.Second
	}

	start := time.Now()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", target)
	latency := time.Since(start)
	result.Latency = latency

	result.Details["Connected"] = err == nil
	result.Details["ResponseTime"] = int(latency.Milliseconds())

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Connection failed: %v", err)
		result.Error = err
		return result, nil
	}
	defer conn.Close()

	// Set read/write deadline
	conn.SetDeadline(time.Now().Add(timeout))

	if cfg.SendData != "" {
		_, err := conn.Write([]byte(cfg.SendData))
		if err != nil {
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("Send failed: %v", err)
			result.Error = err
			return result, nil
		}
	}

	if cfg.BannerCheck != "" {
		scanner := bufio.NewScanner(conn)
		if scanner.Scan() {
			banner := scanner.Text()
			result.Details["Banner"] = banner
			if strings.Contains(banner, cfg.BannerCheck) {
				result.Status = activechecks.StatusUp
				result.Message = fmt.Sprintf("Banner matches: %s", banner)
			} else {
				result.Status = activechecks.StatusDown
				result.Message = fmt.Sprintf("Banner mismatch: got %q, expected to contain %q", banner, cfg.BannerCheck)
			}
		} else {
			result.Status = activechecks.StatusDown
			result.Message = "No banner received"
		}
		return result, nil
	}

	result.Status = activechecks.StatusUp
	result.Message = fmt.Sprintf("Connected to %s", target)
	return result, nil
}
