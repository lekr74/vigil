package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// Exercise the executable boundary with real fping stderr formats; no network
// access or ICMP privileges are required by these regression tests.
func TestPingPluginFpingOutput(t *testing.T) {
	for _, tc := range []struct {
		name, target, output string
		exit                 int
		status               activechecks.CheckStatus
		loss                 float64
		received             int
	}{
		{"IPv4", "192.0.2.1", "192.0.2.1 : 0.101 0.202 0.303 0.404", 0, activechecks.StatusUp, 0, 4},
		{"FQDN", "mail.example.test", "mail.example.test : 1.0 2.0 3.0 4.0", 0, activechecks.StatusUp, 0, 4},
		{"IPv6", "2001:db8::1", "2001:db8::1 : 0.101 0.202 0.303 0.404", 0, activechecks.StatusUp, 0, 4},
		{"IPv6 loopback", "::1", "::1 : 0.096 0.104 0.090 0.103", 0, activechecks.StatusUp, 0, 4},
		{"partial loss", "2001:db8::1", "2001:db8::1 : 1.0 - 3.0 -", 1, activechecks.StatusDegraded, 50, 2},
		{"total loss", "mail.example.test", "mail.example.test : - - - -", 1, activechecks.StatusDown, 100, 0},
		{"diagnostic and valid summary", "mail.example.test", "ICMP Host Unreachable from 192.0.2.2 for ICMP Echo sent to mail.example.test\nmail.example.test : 1.0 - 3.0 -", 1, activechecks.StatusDegraded, 50, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeFping(t, tc.output, tc.exit, false)
			result, err := NewPing6Plugin().Execute(context.Background(), tc.target, json.RawMessage(`{"count":4}`))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != tc.status || result.Error != nil || result.Details["PacketLoss"] != tc.loss || result.Details["PacketsSent"] != 4 || result.Details["PacketsRecv"] != tc.received {
				t.Fatalf("unexpected parsed result: %+v / %+v", result, result.Details)
			}
		})
	}
}

func TestPingPluginToolFailuresRemainDown(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		exit         int
		want         string
	}{
		{"permission", "fping: can't create socket (must run as root?) : Operation not permitted", 4, "Operation not permitted"},
		{"resolver", "mail.example.test: Name or service not known", 2, "Name or service not known"},
		{"invalid option", "fping: invalid option -- z", 3, "invalid option"},
		{"system error despite samples", "::1 : 1.0 2.0 3.0 4.0", 4, "fping failed"},
		{"exit one without packet loss", "::1 : 1.0 2.0 3.0 4.0", 1, "fping failed"},
		{"empty output", "", 0, "no valid packet summary"},
		{"malformed", "::1 : 1.0 broken 3.0 4.0", 0, "no valid packet summary"},
		{"non-finite", "::1 : 1.0 NaN 3.0 4.0", 0, "no valid packet summary"},
		{"incomplete", "::1 : 1.0 2.0", 0, "incomplete packet summary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeFping(t, tc.output, tc.exit, false)
			result, err := NewPingPlugin().Execute(context.Background(), "::1", json.RawMessage(`{"count":4}`))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != activechecks.StatusDown || result.Error == nil || !strings.Contains(result.Message, tc.want) {
				t.Fatalf("tool failure hidden: %+v", result)
			}
			if strings.Contains(result.Message, "100% packet loss") {
				t.Fatal("tool failure presented as network packet loss")
			}
		})
	}
}

func TestPingPluginMissingFping(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	result, err := NewPingPlugin().Execute(context.Background(), "192.0.2.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != activechecks.StatusDown || result.Error == nil || !strings.Contains(result.Message, "fping not found") {
		t.Fatalf("missing tool hidden: %+v", result)
	}
}

func TestPingPluginContextFailureDespitePartialSuccess(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		name := "deadline"
		if cancelled {
			name = "cancelled"
		}
		t.Run(name, func(t *testing.T) {
			fakeFping(t, "::1 : 1.0 2.0 3.0 4.0", 0, true)
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			if cancelled {
				cancel()
			}
			result, err := NewPingPlugin().Execute(ctx, "::1", json.RawMessage(`{"count":4}`))
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != activechecks.StatusDown || !errors.Is(result.Error, ctx.Err()) || !strings.Contains(result.Message, "fping interrupted") {
				t.Fatalf("context failure hidden by samples: %+v", result)
			}
		})
	}
}

func fakeFping(t *testing.T, output string, exit int, wait bool) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' '" + strings.ReplaceAll(output, "'", "'\\''") + "' >&2\n"
	if wait {
		script += "exec /bin/sleep 10\n"
	} else {
		script += fmt.Sprintf("exit %d\n", exit)
	}
	if err := os.WriteFile(filepath.Join(dir, "fping"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}
