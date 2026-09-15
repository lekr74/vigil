package plugins

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

type ExchangeConfig struct {
	Username           string `json:"username"`
	Password           string `json:"password"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
}

type ExchangePlugin struct {
	ipVersion string // "", "4", or "6"
}

func NewExchangePlugin() *ExchangePlugin  { return &ExchangePlugin{} }
func NewExchange4Plugin() *ExchangePlugin { return &ExchangePlugin{ipVersion: "4"} }
func NewExchange6Plugin() *ExchangePlugin { return &ExchangePlugin{ipVersion: "6"} }

func (p *ExchangePlugin) Type() string {
	if p.ipVersion != "" {
		return "exchange" + p.ipVersion
	}
	return "exchange"
}

func (p *ExchangePlugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return fmt.Errorf("exchange config is required (username and password)")
	}
	var cfg ExchangeConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid exchange config: %w", err)
	}
	if cfg.Username == "" {
		return fmt.Errorf("username is required")
	}
	if cfg.Password == "" {
		return fmt.Errorf("password is required")
	}
	return nil
}

func (p *ExchangePlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"username":"","password":"","timeout_seconds":60,"insecure_skip_verify":true}`)
}

func (p *ExchangePlugin) Meta() activechecks.PluginMeta {
	displayName := "Exchange"
	placeholder := "mail.example.com"
	if p.ipVersion != "" {
		displayName += " (IPv" + p.ipVersion + ")"
	}
	return activechecks.PluginMeta{
		DisplayName:   displayName,
		Placeholder:   placeholder,
		ConditionHint: "Status == 200 && ResponseTime < 1000",
	}
}

func (p *ExchangePlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	var cfg ExchangeConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid exchange config: %w", err)
		}
	}
	if cfg.Username == "" || cfg.Password == "" {
		return nil, fmt.Errorf("exchange: username and password are required")
	}
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 60
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	jar, _ := cookiejar.New(nil)
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify,
			ServerName:         target,
		},
	}
	defer transport.CloseIdleConnections()
	if p.ipVersion != "" {
		network := "tcp" + p.ipVersion
		transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: time.Duration(cfg.TimeoutSeconds) * time.Second}).DialContext(ctx, network, addr)
		}
	}
	client := &http.Client{
		Jar:       jar,
		Transport: transport,
		Timeout:   time.Duration(cfg.TimeoutSeconds) * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// A 307/308 redirect can replay the credential POST. Keep every
			// request on the original HTTPS origin, including auth and logoff.
			if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				return fmt.Errorf("OWA redirect outside target origin is not allowed")
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 OWA redirects")
			}
			return nil
		},
	}

	owaURL := fmt.Sprintf("https://%s/owa/", target)

	// Ensure OWA session is closed after the check to prevent MAPI session leaks.
	// Exchange opens a MAPI session on login; without explicit logoff, sessions
	// accumulate and eventually hit TooManyObjectsOpenedException.
	authAttempted := false
	defer func() {
		if authAttempted {
			logoffOWA(client, target)
		}
	}()

	// Step 1: GET /owa/
	start := time.Now()
	statusCode, body, path, err := fetchOWA(ctx, client, owaURL)
	latency := time.Since(start)
	result.Latency = latency
	result.Details["ResponseTime"] = int(latency.Milliseconds())
	result.Details["Connected"] = err == nil

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Failed to access OWA: %v", err)
		result.Error = err
		result.Details["Status"] = 0
		result.Details["Body"] = ""
		return result, nil
	}

	bodyLower := strings.ToLower(body)

	// Step 2: If login form detected, authenticate
	if needsOWAAuthentication(statusCode, path, bodyLower) {
		// The server may create a session before a redirect or response fails.
		// Always attempt cleanup once authentication starts, including on error.
		authAttempted = true
		if err := authenticateOWA(ctx, client, target, cfg.Username, cfg.Password); err != nil {
			result.Status = activechecks.StatusDown
			result.Message = err.Error()
			result.Details["Status"] = statusCode
			result.Details["Body"] = truncate(body, 1<<20)
			return result, nil
		}

		// Re-fetch OWA after authentication
		statusCode, body, path, err = fetchOWA(ctx, client, owaURL)
		if err != nil {
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("Failed to access OWA after login: %v", err)
			result.Error = err
			result.Details["Status"] = 0
			result.Details["Body"] = ""
			return result, nil
		}
		bodyLower = strings.ToLower(body)

		// Update latency to include auth round-trip
		latency = time.Since(start)
		result.Latency = latency
		result.Details["ResponseTime"] = int(latency.Milliseconds())
	}

	result.Details["Status"] = statusCode
	result.Details["Body"] = truncate(body, 1<<20)

	// Step 3: Analyze response
	// Check for error pages in body
	if strings.Contains(bodyLower, "http error 503") || strings.Contains(bodyLower, "503 service unavailable") {
		result.Status = activechecks.StatusDown
		result.Message = "Service Unavailable (503)"
		return result, nil
	}
	if strings.Contains(bodyLower, "http error 500") || strings.Contains(bodyLower, "internal server error") {
		result.Status = activechecks.StatusDown
		result.Message = "Internal Server Error (500)"
		return result, nil
	}
	if strings.Contains(bodyLower, "http error 502") || strings.Contains(bodyLower, "bad gateway") {
		result.Status = activechecks.StatusDown
		result.Message = "Bad Gateway (502)"
		return result, nil
	}

	// Check HTTP status code
	switch {
	case statusCode == 200 || statusCode == 302:
		if needsOWAAuthentication(statusCode, path, bodyLower) {
			result.Status = activechecks.StatusDown
			result.Message = "Authentication failed - invalid credentials"
			return result, nil
		}
		result.Status = activechecks.StatusUp
		result.Message = fmt.Sprintf("OWA accessible (HTTP %d)", statusCode)
	case statusCode >= 500:
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Server error (HTTP %d)", statusCode)
	case statusCode == 401 || statusCode == 403 || statusCode == 440:
		result.Status = activechecks.StatusDown
		result.Message = "Authentication failed"
	default:
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("Unexpected response (HTTP %d)", statusCode)
	}

	return result, nil
}

func fetchOWA(ctx context.Context, client *http.Client, url string) (int, string, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, "", "", err
	}
	req.Header.Set("User-Agent", "Vigil-Exchange-Monitor/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, "", "", err
	}

	path := ""
	if resp.Request != nil && resp.Request.URL != nil {
		path = resp.Request.URL.Path
	}

	return resp.StatusCode, string(body), path, nil
}

func authenticateOWA(ctx context.Context, client *http.Client, host, username, password string) error {
	// GET login page to obtain cookies
	loginURL := fmt.Sprintf("https://%s/owa/auth/logon.aspx", host)
	req, err := http.NewRequestWithContext(ctx, "GET", loginURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create login request: %v", err)
	}
	req.Header.Set("User-Agent", "Vigil-Exchange-Monitor/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to reach login page: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("login page returned status %d", resp.StatusCode)
	}

	// POST credentials
	authURL := fmt.Sprintf("https://%s/owa/auth.owa", host)
	formData := url.Values{
		"destination":    {fmt.Sprintf("https://%s/owa/", host)},
		"flags":          {"4"},
		"forcedownlevel": {"0"},
		"username":       {username},
		"password":       {password},
		"isUtf8":         {"1"},
	}.Encode()

	req, err = http.NewRequestWithContext(ctx, "POST", authURL, strings.NewReader(formData))
	if err != nil {
		return fmt.Errorf("failed to create auth request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Vigil-Exchange-Monitor/1.0")

	resp, err = client.Do(req)
	if err != nil {
		return fmt.Errorf("authentication failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("authentication returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("failed to read authentication response: %v", err)
	}
	path := ""
	if resp.Request != nil && resp.Request.URL != nil {
		path = resp.Request.URL.Path
	}
	if needsOWAAuthentication(resp.StatusCode, path, strings.ToLower(string(body))) {
		return fmt.Errorf("authentication failed - login page returned after submitting credentials")
	}

	return nil
}

// logoffOWA explicitly ends the OWA/MAPI session to free server-side resources.
func logoffOWA(client *http.Client, host string) {
	// Cleanup must survive a cancelled check, but must not hold a worker for
	// another full check timeout if Exchange is unavailable.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	logoffURL := fmt.Sprintf("https://%s/owa/logoff.owa", host)
	req, err := http.NewRequestWithContext(ctx, "GET", logoffURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "Vigil-Exchange-Monitor/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}

func needsOWAAuthentication(statusCode int, path string, bodyLower string) bool {
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == 440 {
		return true
	}

	if path != "" {
		lowerPath := strings.ToLower(path)
		if strings.Contains(lowerPath, "/auth/logon") ||
			strings.Contains(lowerPath, "logon.aspx") ||
			strings.Contains(lowerPath, "/auth/error") {
			return true
		}
	}

	loginMarkers := []string{
		`form id="logonform"`,
		`id="logonform"`,
		`id="passwordtextbox"`,
		`name="password"`,
		`action="/owa/auth.owa"`,
		`action='/owa/auth.owa'`,
		`logonerror`,
		`session has expired`,
		`invalid user name or password`,
		`use your domain\user name`,
		`type your user name`,
		`placeholder="domain\user`,
	}

	for _, marker := range loginMarkers {
		if strings.Contains(bodyLower, marker) {
			return true
		}
	}

	return false
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
