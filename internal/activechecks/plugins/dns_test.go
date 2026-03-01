package plugins

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestDNSPlugin_Type(t *testing.T) {
	p := NewDNSPlugin()
	if p.Type() != "dns" {
		t.Fatalf("expected 'dns', got %q", p.Type())
	}
}

func TestDNSPlugin_ResolveGoogleDNS(t *testing.T) {
	p := NewDNSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"record_type":"A","resolver":"8.8.8.8"}`
	result, err := p.Execute(ctx, "dns.google", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v: %s", result.Status, result.Message)
	}
	if result.Details["DNSRCode"] != "NOERROR" {
		t.Fatalf("expected NOERROR, got %v", result.Details["DNSRCode"])
	}
}

func TestDNSPlugin_NXDOMAIN(t *testing.T) {
	p := NewDNSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"record_type":"A","resolver":"8.8.8.8"}`
	result, err := p.Execute(ctx, "this-domain-does-not-exist-vigil-test.example", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for NXDOMAIN, got %v: %s", result.Status, result.Message)
	}
}

func TestDNSPlugin_ExpectedValueMatch(t *testing.T) {
	p := NewDNSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// dns.google resolves to 8.8.8.8 and 8.8.4.4
	cfg := `{"record_type":"A","resolver":"8.8.8.8","expected_value":"8.8.8.8"}`
	result, err := p.Execute(ctx, "dns.google", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v: %s", result.Status, result.Message)
	}
}

func TestDNSPlugin_ExpectedValueMismatch(t *testing.T) {
	p := NewDNSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"record_type":"A","resolver":"8.8.8.8","expected_value":"1.1.1.1"}`
	result, err := p.Execute(ctx, "dns.google", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for value mismatch, got %v: %s", result.Status, result.Message)
	}
}

func TestDNSPlugin_ValidateInvalidRecordType(t *testing.T) {
	p := NewDNSPlugin()
	err := p.Validate(json.RawMessage(`{"record_type":"INVALID"}`))
	if err == nil {
		t.Fatal("expected validation error for invalid record type")
	}
}

func TestDNSPlugin_DefaultConfig(t *testing.T) {
	p := NewDNSPlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
}
