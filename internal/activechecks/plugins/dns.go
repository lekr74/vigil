package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/miekg/dns"
)

type DNSConfig struct {
	RecordType    string `json:"record_type"`
	Resolver      string `json:"resolver"`
	ExpectedValue string `json:"expected_value"`
}

type DNSPlugin struct{}

func NewDNSPlugin() *DNSPlugin { return &DNSPlugin{} }

func (p *DNSPlugin) Type() string { return "dns" }

func (p *DNSPlugin) Validate(config json.RawMessage) error {
	if len(config) == 0 {
		return nil
	}
	var cfg DNSConfig
	if err := json.Unmarshal(config, &cfg); err != nil {
		return fmt.Errorf("invalid DNS config: %w", err)
	}
	if cfg.RecordType != "" {
		switch strings.ToUpper(cfg.RecordType) {
		case "A", "AAAA", "MX", "CNAME", "TXT", "NS", "SOA", "PTR":
		default:
			return fmt.Errorf("unsupported DNS record type: %s", cfg.RecordType)
		}
	}
	return nil
}

func (p *DNSPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"record_type":"A","resolver":"","expected_value":""}`)
}

func (p *DNSPlugin) Meta() activechecks.PluginMeta {
	return activechecks.PluginMeta{
		DisplayName:   "DNS",
		Placeholder:   "example.com",
		ConditionHint: `DNSRCode == "NOERROR"`,
	}
}

func (p *DNSPlugin) Execute(ctx context.Context, target string, rawConfig json.RawMessage) (*activechecks.CheckResult, error) {
	var cfg DNSConfig
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("invalid DNS config: %w", err)
		}
	}
	if cfg.Resolver != "" {
		resolverHost := cfg.Resolver
		if h, _, err := net.SplitHostPort(resolverHost); err == nil {
			resolverHost = h
		}
		if err := activechecks.IsAllowedTarget(resolverHost); err != nil {
			return nil, fmt.Errorf("resolver %s: SSRF blocked: %w", cfg.Resolver, err)
		}
	}

	recordType := strings.ToUpper(cfg.RecordType)
	if recordType == "" {
		recordType = "A"
	}

	qtype, ok := dns.StringToType[recordType]
	if !ok {
		return nil, fmt.Errorf("unsupported DNS record type: %s", recordType)
	}

	// Ensure target has trailing dot for FQDN
	fqdn := dns.Fqdn(target)

	// Determine resolver
	resolver := cfg.Resolver
	if resolver == "" {
		// Use system resolver
		conf, err := dns.ClientConfigFromFile("/etc/resolv.conf")
		if err != nil || len(conf.Servers) == 0 {
			resolver = "8.8.8.8"
		} else {
			resolver = conf.Servers[0]
		}
	}
	// Ensure resolver has port
	if _, _, err := net.SplitHostPort(resolver); err != nil {
		resolver = net.JoinHostPort(resolver, "53")
	}

	result := &activechecks.CheckResult{
		Timestamp: time.Now(),
		Details:   make(map[string]any),
	}

	msg := new(dns.Msg)
	msg.SetQuestion(fqdn, qtype)
	msg.RecursionDesired = true

	client := new(dns.Client)
	// Set timeout from context
	if deadline, ok := ctx.Deadline(); ok {
		client.Timeout = time.Until(deadline)
	} else {
		client.Timeout = 10 * time.Second
	}

	start := time.Now()
	resp, _, err := client.ExchangeContext(ctx, msg, resolver)
	latency := time.Since(start)
	result.Latency = latency
	result.Details["ResponseTime"] = int(latency.Milliseconds())

	if err != nil {
		result.Status = activechecks.StatusDown
		result.Message = fmt.Sprintf("DNS query failed: %v", err)
		result.Error = err
		result.Details["DNSRCode"] = ""
		result.Details["DNSAnswer"] = ""
		return result, nil
	}

	rcode := dns.RcodeToString[resp.Rcode]
	result.Details["DNSRCode"] = rcode

	// Extract answer
	var answers []string
	for _, rr := range resp.Answer {
		switch v := rr.(type) {
		case *dns.A:
			answers = append(answers, v.A.String())
		case *dns.AAAA:
			answers = append(answers, v.AAAA.String())
		case *dns.MX:
			answers = append(answers, v.Mx)
		case *dns.CNAME:
			answers = append(answers, v.Target)
		case *dns.TXT:
			answers = append(answers, strings.Join(v.Txt, " "))
		case *dns.NS:
			answers = append(answers, v.Ns)
		case *dns.PTR:
			answers = append(answers, v.Ptr)
		default:
			answers = append(answers, rr.String())
		}
	}

	answerStr := ""
	if len(answers) > 0 {
		answerStr = answers[0]
	}
	result.Details["DNSAnswer"] = answerStr

	// Determine status
	if resp.Rcode != dns.RcodeSuccess {
		if resp.Rcode == dns.RcodeNameError { // NXDOMAIN
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("DNS NXDOMAIN for %s", target)
		} else {
			result.Status = activechecks.StatusDegraded
			result.Message = fmt.Sprintf("DNS %s for %s", rcode, target)
		}
		return result, nil
	}

	if len(answers) == 0 {
		result.Status = activechecks.StatusDegraded
		result.Message = fmt.Sprintf("DNS NOERROR but no %s records for %s", recordType, target)
		return result, nil
	}

	// Check expected value
	if cfg.ExpectedValue != "" {
		found := false
		for _, a := range answers {
			if a == cfg.ExpectedValue {
				found = true
				break
			}
		}
		if !found {
			result.Status = activechecks.StatusDown
			result.Message = fmt.Sprintf("DNS answer %q doesn't match expected %q", answerStr, cfg.ExpectedValue)
			return result, nil
		}
	}

	result.Status = activechecks.StatusUp
	result.Message = fmt.Sprintf("DNS %s %s → %s", recordType, target, answerStr)
	return result, nil
}
