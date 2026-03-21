package plugins

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

type HTTPConfig struct {
	Method             string            `json:"method"`
	Headers            map[string]string `json:"headers"`
	Body               string            `json:"body"`
	FollowRedirects    bool              `json:"follow_redirects"`
	InsecureSkipVerify bool              `json:"insecure_skip_verify"`
}

type HTTPPlugin struct {
	ipVersion string // "", "4", or "6"
}

func NewHTTPPlugin() *HTTPPlugin  { return &HTTPPlugin{} }
func NewHTTP4Plugin() *HTTPPlugin { return &HTTPPlugin{ipVersion: "4"} }
func NewHTTP6Plugin() *HTTPPlugin { return &HTTPPlugin{ipVersion: "6"} }

func (p *HTTPPlugin) Type() string {
	if p.ipVersion != "" {
		return "http" + p.ipVersion
	}
	return "http"
}

func (p *HTTPPlugin) Validate(config json.RawMessage) error {
	var cfg HTTPConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return fmt.Errorf("invalid HTTP config: %w", err)
		}
	}
	if cfg.Method != "" {
		method := strings.ToUpper(cfg.Method)
		switch method {
		case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		default:
			return fmt.Errorf("unsupported HTTP method: %s", cfg.Method)
		}
	}
	return nil
}

func httpHost(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	return u.Hostname()
}

func (p *HTTPPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"method":"GET","headers":{},"body":"","follow_redirects":true,"insecure_skip_verify":false}`)
}

func (p *HTTPPlugin) Meta() activechecks.PluginMeta {
	displayName := "HTTP"
	placeholder := "https://example.com/health"
	if p.ipVersion != "" {
		displayName += " (IPv" + p.ipVersion + ")"
	}
	return activechecks.PluginMeta{
		DisplayName:   displayName,
		Placeholder:   placeholder,
		ConditionHint: "Status == 200 && ResponseTime < 500",
	}
}

func (p *HTTPPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	if err := activechecks.IsAllowedTarget(httpHost(target)); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	var cfg HTTPConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid HTTP config: %w", err)
		}
	}

	method := strings.ToUpper(cfg.Method)
	if method == "" {
		method = "GET"
	}

	var bodyReader io.Reader
	if cfg.Body != "" {
		bodyReader = strings.NewReader(cfg.Body)
	}

	req, err := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	forbiddenHeaders := map[string]bool{
		"host": true, "authorization": true, "cookie": true,
		"x-forwarded-for": true, "x-real-ip": true,
	}
	for k, v := range cfg.Headers {
		if forbiddenHeaders[strings.ToLower(k)] {
			continue
		}
		req.Header.Set(k, v)
	}

	if cfg.InsecureSkipVerify {
		slog.Warn("active check: TLS verification disabled", "target", target)
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify,
		},
	}
	if p.ipVersion != "" {
		network := "tcp" + p.ipVersion
		transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, network, addr)
		}
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}
	if !cfg.FollowRedirects {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}

	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Latency:   latency,
		Details:   make(map[string]any),
	}

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Request failed: %v", err)
		result.Error = err
		return result, nil
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1MB max
	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Failed to read body: %v", err)
		result.Error = err
		return result, nil
	}

	result.Details["Status"] = resp.StatusCode
	result.Details["ResponseTime"] = int(latency.Milliseconds())
	result.Details["Body"] = string(bodyBytes)

	// Default status based on HTTP code
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		result.Status = activechecks.StatusUp
		result.Message = fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	case resp.StatusCode >= 500:
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	default:
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	return result, nil
}
