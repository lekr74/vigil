package plugins

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestPingPlugin_Type(t *testing.T) {
	p := NewPingPlugin()
	if p.Type() != "ping" {
		t.Fatalf("expected 'ping', got %q", p.Type())
	}
}

func TestPingPlugin_Localhost(t *testing.T) {
	p := NewPingPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := `{"count":2,"interval_ms":100,"privileged":false}`
	result, err := p.Execute(ctx, "127.0.0.1", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Error != nil {
		t.Skipf("ping may require permissions: %v", result.Error)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp for localhost ping, got %v: %s", result.Status, result.Message)
	}
	if result.Details["PacketLoss"].(float64) != 0 {
		t.Fatalf("expected 0%% packet loss, got %v%%", result.Details["PacketLoss"])
	}
}

func TestPingPlugin_ValidateConfig(t *testing.T) {
	p := NewPingPlugin()
	err := p.Validate(json.RawMessage(`{"count":4,"interval_ms":500}`))
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func TestPingPlugin_ValidateInvalidConfig(t *testing.T) {
	p := NewPingPlugin()
	err := p.Validate(json.RawMessage(`{"count":-1}`))
	if err == nil {
		t.Fatal("expected validation error for negative count")
	}
}

func TestPingPlugin_DefaultConfig(t *testing.T) {
	p := NewPingPlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
}

func TestPing4Plugin_Type(t *testing.T) {
	p := NewPing4Plugin()
	if p.Type() != "ping4" {
		t.Fatalf("expected 'ping4', got %q", p.Type())
	}
}

func TestPing6Plugin_Type(t *testing.T) {
	p := NewPing6Plugin()
	if p.Type() != "ping6" {
		t.Fatalf("expected 'ping6', got %q", p.Type())
	}
}

func TestPing4Plugin_Localhost(t *testing.T) {
	p := NewPing4Plugin()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := `{"count":2}`
	result, err := p.Execute(ctx, "127.0.0.1", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Error != nil {
		t.Skipf("ping may require permissions: %v", result.Error)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp for ping4 localhost, got %v: %s", result.Status, result.Message)
	}
}
