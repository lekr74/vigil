package plugins

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

type TLSConfig struct {
	WarningDays    int    `json:"warning_days"`
	CriticalDays   int    `json:"critical_days"`
	CheckChain     bool   `json:"check_chain"`
	ExpectedIssuer string `json:"expected_issuer"`
}

type TLSPlugin struct{}

func NewTLSPlugin() *TLSPlugin { return &TLSPlugin{} }

func (p *TLSPlugin) Type() string { return "tls" }

func (p *TLSPlugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return nil
	}
	var cfg TLSConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid TLS config: %w", err)
	}
	if cfg.WarningDays < 0 {
		return fmt.Errorf("warning_days must be >= 0")
	}
	if cfg.CriticalDays < 0 {
		return fmt.Errorf("critical_days must be >= 0")
	}
	return nil
}

func (p *TLSPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"warning_days":30,"critical_days":7,"check_chain":true,"expected_issuer":""}`)
}

func (p *TLSPlugin) Meta() activechecks.PluginMeta {
	return activechecks.PluginMeta{
		DisplayName:   "TLS",
		Placeholder:   "host:443",
		ConditionHint: "CertificateExpirationHours > 168",
	}
}

func (p *TLSPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	var cfg TLSConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid TLS config: %w", err)
		}
	}
	if cfg.WarningDays == 0 {
		cfg.WarningDays = 30
	}
	if cfg.CriticalDays == 0 {
		cfg.CriticalDays = 7
	}

	// SSRF check
	ssrfHost := target
	if h, _, err := net.SplitHostPort(target); err == nil {
		ssrfHost = h
	}
	if err := activechecks.IsAllowedTarget(ssrfHost); err != nil {
		return nil, fmt.Errorf("SSRF blocked: %w", err)
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	// Parse host:port
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		// If no port, assume 443
		host = target
		target = net.JoinHostPort(target, "443")
	}

	// Determine timeout
	var timeout time.Duration
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	} else {
		timeout = 10 * time.Second
	}

	dialer := &net.Dialer{Timeout: timeout}
	if !cfg.CheckChain {
		slog.Warn("active check: TLS chain verification disabled", "target", target)
	}

	tlsConf := &tls.Config{
		ServerName:         host,
		InsecureSkipVerify: !cfg.CheckChain,
	}

	start := time.Now()
	conn, err := tls.DialWithDialer(dialer, "tcp", target, tlsConf)
	latency := time.Since(start)
	result.Latency = latency
	result.Details["ResponseTime"] = int(latency.Milliseconds())
	result.Details["Connected"] = err == nil

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("TLS connection failed: %v", err)
		result.Error = err
		result.Details["CertificateExpirationHours"] = float64(0)
		result.Details["CertificateIssuer"] = ""
		return result, nil
	}
	defer conn.Close()

	// Get peer certificate
	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		result.Status = activechecks.StatusDown
		result.Message = "No certificate presented"
		return result, nil
	}

	cert := state.PeerCertificates[0]
	expiresIn := time.Until(cert.NotAfter)
	expirationHours := expiresIn.Hours()

	issuer := cert.Issuer.CommonName
	if issuer == "" && len(cert.Issuer.Organization) > 0 {
		issuer = cert.Issuer.Organization[0]
	}

	result.Details["CertificateExpirationHours"] = expirationHours
	result.Details["CertificateIssuer"] = issuer
	result.Details["CertificateSubject"] = cert.Subject.CommonName
	result.Details["CertificateNotAfter"] = cert.NotAfter.Format(time.RFC3339)

	// Check expected issuer
	if cfg.ExpectedIssuer != "" && issuer != cfg.ExpectedIssuer {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Certificate issuer %q doesn't match expected %q", issuer, cfg.ExpectedIssuer)
		return result, nil
	}

	// Check expiration
	criticalHours := float64(cfg.CriticalDays * 24)
	warningHours := float64(cfg.WarningDays * 24)

	if expirationHours <= 0 {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Certificate expired %s ago", cert.NotAfter.Format("2006-01-02"))
	} else if expirationHours <= criticalHours {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("Certificate expires in %.0f hours (critical: %d days)", expirationHours, cfg.CriticalDays)
	} else if expirationHours <= warningHours {
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("Certificate expires in %.0f hours (warning: %d days)", expirationHours, cfg.WarningDays)
	} else {
		result.Status = activechecks.StatusUp
		result.Message = fmt.Sprintf("Certificate valid, expires %s (%.0f days remaining)", cert.NotAfter.Format("2006-01-02"), expirationHours/24)
	}

	return result, nil
}
