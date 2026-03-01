package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestTCPPlugin_Type(t *testing.T) {
	p := NewTCPPlugin()
	if p.Type() != "tcp" {
		t.Fatalf("expected 'tcp', got %q", p.Type())
	}
}

func TestTCPPlugin_OpenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, _ := ln.Accept()
		if conn != nil {
			conn.Close()
		}
	}()

	p := NewTCPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v: %s", result.Status, result.Message)
	}
}

func TestTCPPlugin_ClosedPort(t *testing.T) {
	// Use a port that's almost certainly not listening
	p := NewTCPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, "127.0.0.1:1", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown, got %v", result.Status)
	}
}

func TestTCPPlugin_BannerMatch(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprintln(conn, "SSH-2.0-OpenSSH_8.9")
	}()

	p := NewTCPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"banner_check":"SSH-2.0"}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp (banner match), got %v: %s", result.Status, result.Message)
	}
}

func TestTCPPlugin_BannerMismatch(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprintln(conn, "HTTP/1.1 200 OK")
	}()

	p := NewTCPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"banner_check":"SSH-2.0"}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown (banner mismatch), got %v", result.Status)
	}
}

func TestTCPPlugin_Timeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer ln.Close()

	// Accept but never respond (to test timeout)
	go func() {
		conn, _ := ln.Accept()
		if conn != nil {
			// Hold connection open
			time.Sleep(5 * time.Second)
			conn.Close()
		}
	}()

	p := NewTCPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	cfg := `{"banner_check":"SSH"}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should be down because banner was never received before timeout
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown on timeout, got %v: %s", result.Status, result.Message)
	}
}

func TestTCPPlugin_DefaultConfig(t *testing.T) {
	p := NewTCPPlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
}
