package plugins

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"golang.org/x/net/proxy"
)

var newSOCKS5Dialer = func(network, address string, auth *proxy.Auth, forward proxy.Dialer) (proxy.Dialer, error) {
	return proxy.SOCKS5(network, address, auth, forward)
}

// SOCKS5Config holds the configuration for the SOCKS5 proxy check.
type SOCKS5Config struct {
	// Username for SOCKS5 authentication.
	Username string `json:"username"`
	// Password for SOCKS5 authentication.
	Password string `json:"password"`
	// TestURL is the URL fetched through the proxy to validate connectivity.
	// Defaults to "https://ipv4.icanhazip.com".
	TestURL string `json:"test_url"`
	// ExpectedIP is the expected public IP returned through the proxy.
	// If set, the check returns "down" on mismatch.
	// If empty, any successful response is considered "up".
	ExpectedIP string `json:"expected_ip"`
	// TimeoutSeconds overrides the default 15s timeout.
	TimeoutSeconds int `json:"timeout_seconds"`
	// InsecureSkipVerify disables TLS verification for the test URL.
	InsecureSkipVerify bool `json:"insecure_skip_verify"`
}

type SOCKS5Plugin struct{}

func NewSOCKS5Plugin() *SOCKS5Plugin {
	return &SOCKS5Plugin{}
}

func (p *SOCKS5Plugin) Type() string { return "socks5" }

func (p *SOCKS5Plugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return fmt.Errorf("socks5 config is required (username and password)")
	}
	var cfg SOCKS5Config
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid socks5 config: %w", err)
	}
	if cfg.Username == "" {
		return fmt.Errorf("username is required")
	}
	if cfg.Password == "" {
		return fmt.Errorf("password is required")
	}
	if cfg.TimeoutSeconds < 0 {
		return fmt.Errorf("timeout_seconds must be >= 0")
	}
	if cfg.TestURL != "" {
		if _, err := socks5TestURLHost(cfg.TestURL); err != nil {
			return err
		}
	}
	return nil
}

func (p *SOCKS5Plugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"username":"","password":"","test_url":"https://ipv4.icanhazip.com","expected_ip":"","timeout_seconds":15,"insecure_skip_verify":false}`)
}

func (p *SOCKS5Plugin) Meta() activechecks.PluginMeta {
	return activechecks.PluginMeta{
		DisplayName:   "SOCKS5 Proxy",
		Placeholder:   "154.41.95.130:30052",
		ConditionHint: "Connected == true && ResponseTime < 5000",
	}
}

func socks5TestURLHost(rawURL string) (string, error) {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid test_url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("test_url must use http or https")
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("test_url must include a hostname")
	}
	return host, nil
}

func (p *SOCKS5Plugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	// target format: host:port (e.g. "154.41.95.130:30052")
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host = target
	}
	if err := activechecks.IsAllowedTarget(host); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	var cfg SOCKS5Config
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid socks5 config: %w", err)
		}
	}
	if cfg.Username == "" || cfg.Password == "" {
		return nil, fmt.Errorf("socks5: username and password are required")
	}

	timeout := 15 * time.Second
	if cfg.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}

	testURL := cfg.TestURL
	if testURL == "" {
		testURL = "https://ipv4.icanhazip.com"
	}
	testHost, err := socks5TestURLHost(testURL)
	if err != nil {
		return nil, err
	}
	if err := activechecks.IsAllowedTarget(testHost); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	// Create SOCKS5 dialer with auth
	auth := &proxy.Auth{
		User:     cfg.Username,
		Password: cfg.Password,
	}
	dialer, err := newSOCKS5Dialer("tcp", target, auth, proxy.Direct)
	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Failed to create SOCKS5 dialer: %v", err)
		result.Error = err
		result.Details["Connected"] = false
		result.Details["ResponseTime"] = 0
		return result, nil
	}
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("socks5 dialer does not support context")
	}

	// Build HTTP client that routes through the SOCKS5 proxy
	transport := &http.Transport{
		DialContext: contextDialer.DialContext,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify,
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	req, err := http.NewRequestWithContext(ctx, "GET", testURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", "Vigil-SOCKS5-Monitor/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)
	result.Latency = latency
	result.Details["ResponseTime"] = int(latency.Milliseconds())

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Proxy request failed: %v", err)
		result.Error = err
		result.Details["Connected"] = false
		return result, nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16)) // 64KB max
	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Failed to read response: %v", err)
		result.Error = err
		result.Details["Connected"] = true
		return result, nil
	}

	publicIP := strings.TrimSpace(string(body))
	result.Details["Connected"] = true
	result.Details["Status"] = resp.StatusCode
	result.Details["PublicIP"] = publicIP
	result.Details["Body"] = publicIP

	// Evaluate result
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Test URL returned HTTP %d", resp.StatusCode)
		return result, nil
	}

	if cfg.ExpectedIP != "" {
		if publicIP == cfg.ExpectedIP {
			result.Status = activechecks.StatusUp
			result.Message = fmt.Sprintf("Proxy OK — IP %s matches expected", publicIP)
		} else {
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("IP mismatch: got %s, expected %s", publicIP, cfg.ExpectedIP)
		}
	} else {
		if publicIP == "" {
			result.Status = activechecks.StatusDegraded
			result.Message = "Proxy connected but returned empty response"
		} else {
			result.Status = activechecks.StatusUp
			result.Message = fmt.Sprintf("Proxy OK — public IP: %s", publicIP)
		}
	}

	return result, nil
}
