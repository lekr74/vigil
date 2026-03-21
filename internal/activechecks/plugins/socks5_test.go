package plugins

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestSOCKS5Plugin_Type(t *testing.T) {
	p := NewSOCKS5Plugin()
	if p.Type() != "socks5" {
		t.Fatalf("expected 'socks5', got %q", p.Type())
	}
}

func TestSOCKS5Plugin_ValidateEmpty(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected validation error for empty config")
	}
}

func TestSOCKS5Plugin_ValidateMissingUsername(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{"username":"","password":"pass"}`))
	if err == nil {
		t.Fatal("expected validation error for missing username")
	}
}

func TestSOCKS5Plugin_ValidateMissingPassword(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{"username":"user","password":""}`))
	if err == nil {
		t.Fatal("expected validation error for missing password")
	}
}

func TestSOCKS5Plugin_ValidateOK(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{"username":"user","password":"pass"}`))
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestSOCKS5Plugin_ValidateNegativeTimeout(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{"username":"u","password":"p","timeout_seconds":-1}`))
	if err == nil {
		t.Fatal("expected validation error for negative timeout")
	}
}

func TestSOCKS5Plugin_DefaultConfig(t *testing.T) {
	p := NewSOCKS5Plugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
	var parsed SOCKS5Config
	if err := json.Unmarshal(cfg, &parsed); err != nil {
		t.Fatalf("default config is not valid JSON: %v", err)
	}
	if parsed.TestURL != "https://ipv4.icanhazip.com" {
		t.Fatalf("expected default test_url, got %q", parsed.TestURL)
	}
	if parsed.TimeoutSeconds != 15 {
		t.Fatalf("expected default timeout 15, got %d", parsed.TimeoutSeconds)
	}
}

func TestSOCKS5Plugin_ExecuteUnreachable(t *testing.T) {
	p := NewSOCKS5Plugin()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Connect to a non-routable address — should fail with timeout/connection refused
	cfg := `{"username":"test","password":"test","timeout_seconds":2}`
	result, err := p.Execute(ctx, "192.0.2.1:1080", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("Execute should return result, not error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for unreachable proxy, got %v", result.Status)
	}
	if result.Details["Connected"] != false {
		t.Fatal("expected Connected=false")
	}
}

func TestSOCKS5Plugin_ExecuteMissingAuth(t *testing.T) {
	p := NewSOCKS5Plugin()
	ctx := context.Background()

	_, err := p.Execute(ctx, "127.0.0.1:1080", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected error for missing auth")
	}
}

func TestSOCKS5Plugin_ValidateInvalidJSON(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{not json}`))
	if err == nil {
		t.Fatal("expected validation error for invalid JSON")
	}
}

func TestSOCKS5Plugin_ExecuteInvalidConfig(t *testing.T) {
	p := NewSOCKS5Plugin()
	ctx := context.Background()

	_, err := p.Execute(ctx, "127.0.0.1:1080", json.RawMessage(`{not json}`))
	if err == nil {
		t.Fatal("expected error for invalid config JSON")
	}
}
