package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"golang.org/x/net/proxy"
)

type fakeSOCKS5Dialer struct {
	dial        func(network, address string) (net.Conn, error)
	dialContext func(ctx context.Context, network, address string) (net.Conn, error)
}

func (d fakeSOCKS5Dialer) Dial(network, address string) (net.Conn, error) {
	if d.dial == nil {
		return nil, errors.New("unexpected Dial call")
	}
	return d.dial(network, address)
}

func (d fakeSOCKS5Dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if d.dialContext == nil {
		return nil, errors.New("unexpected DialContext call")
	}
	return d.dialContext(ctx, network, address)
}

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

func TestSOCKS5Plugin_ValidateInvalidTestURL(t *testing.T) {
	p := NewSOCKS5Plugin()
	err := p.Validate(json.RawMessage(`{"username":"u","password":"p","test_url":"not a url"}`))
	if err == nil {
		t.Fatal("expected validation error for invalid test_url")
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

func TestSOCKS5Plugin_ExecuteBlockedTestURL(t *testing.T) {
	old := activechecks.AllowPrivateTargets
	activechecks.AllowPrivateTargets = false
	defer func() { activechecks.AllowPrivateTargets = old }()

	p := NewSOCKS5Plugin()
	_, err := p.Execute(context.Background(), "198.51.100.10:1080", json.RawMessage(`{"username":"u","password":"p","test_url":"http://127.0.0.1/private"}`))
	if err == nil {
		t.Fatal("expected SSRF validation error for private test_url")
	}
	if !strings.Contains(err.Error(), "SSRF blocked") {
		t.Fatalf("expected SSRF error, got %v", err)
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

func TestSOCKS5Plugin_ExecuteSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("203.0.113.10\n"))
	}))
	defer srv.Close()

	oldFactory := newSOCKS5Dialer
	newSOCKS5Dialer = func(network, address string, auth *proxy.Auth, forward proxy.Dialer) (proxy.Dialer, error) {
		return fakeSOCKS5Dialer{
			dial: func(network, address string) (net.Conn, error) {
				return nil, errors.New("Execute should use DialContext")
			},
			dialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, address)
			},
		}, nil
	}
	defer func() { newSOCKS5Dialer = oldFactory }()

	p := NewSOCKS5Plugin()
	cfg := `{"username":"user","password":"pass","test_url":"` + srv.URL + `","expected_ip":"203.0.113.10","timeout_seconds":2}`
	result, err := p.Execute(context.Background(), "198.51.100.10:1080", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v (%s)", result.Status, result.Message)
	}
	if result.Details["PublicIP"] != "203.0.113.10" {
		t.Fatalf("expected PublicIP to be recorded, got %v", result.Details["PublicIP"])
	}
}

func TestSOCKS5Plugin_ExecuteRespectsContextCancellation(t *testing.T) {
	oldFactory := newSOCKS5Dialer
	newSOCKS5Dialer = func(network, address string, auth *proxy.Auth, forward proxy.Dialer) (proxy.Dialer, error) {
		return fakeSOCKS5Dialer{
			dial: func(network, address string) (net.Conn, error) {
				return nil, errors.New("Execute should use DialContext")
			},
			dialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}, nil
	}
	defer func() { newSOCKS5Dialer = oldFactory }()

	p := NewSOCKS5Plugin()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	result, err := p.Execute(ctx, "198.51.100.10:1080", json.RawMessage(`{"username":"user","password":"pass","test_url":"https://example.com","timeout_seconds":5}`))
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown on cancellation, got %v", result.Status)
	}
	if result.Details["Connected"] != false {
		t.Fatalf("expected Connected=false, got %v", result.Details["Connected"])
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected cancellation to be honored quickly, elapsed=%s", elapsed)
	}
}
