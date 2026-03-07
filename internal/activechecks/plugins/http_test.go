package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestHTTPPlugin_Type(t *testing.T) {
	p := NewHTTPPlugin()
	if p.Type() != "http" {
		t.Fatalf("expected 'http', got %q", p.Type())
	}
}

func TestHTTPPlugin_200OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, srv.URL, json.RawMessage(`{"method":"GET"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v", result.Status)
	}
	if result.Details["Status"] != 200 {
		t.Fatalf("expected status 200, got %v", result.Details["Status"])
	}
}

func TestHTTPPlugin_500Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("internal error"))
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, srv.URL, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown, got %v", result.Status)
	}
}

func TestHTTPPlugin_404Degraded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, srv.URL, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDegraded {
		t.Fatalf("expected StatusDegraded, got %v", result.Status)
	}
}

func TestHTTPPlugin_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	result, err := p.Execute(ctx, srv.URL, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown on timeout, got %v", result.Status)
	}
}

func TestHTTPPlugin_CustomHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom") != "test-value" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"method":"GET","headers":{"X-Custom":"test-value"}}`
	result, err := p.Execute(ctx, srv.URL, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v", result.Status)
	}
}

func TestHTTPPlugin_POSTWithBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		w.WriteHeader(201)
	}))
	defer srv.Close()

	p := NewHTTPPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"method":"POST","body":"hello"}`
	result, err := p.Execute(ctx, srv.URL, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v", result.Status)
	}
}

func TestHTTPPlugin_ValidateInvalidMethod(t *testing.T) {
	p := NewHTTPPlugin()
	err := p.Validate(json.RawMessage(`{"method":"INVALID"}`))
	if err == nil {
		t.Fatal("expected validation error for invalid method")
	}
}

func TestHTTPPlugin_DefaultConfig(t *testing.T) {
	p := NewHTTPPlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
}

func TestHTTP4Plugin_Type(t *testing.T) {
	p := NewHTTP4Plugin()
	if p.Type() != "http4" {
		t.Fatalf("expected 'http4', got %q", p.Type())
	}
}

func TestHTTP6Plugin_Type(t *testing.T) {
	p := NewHTTP6Plugin()
	if p.Type() != "http6" {
		t.Fatalf("expected 'http6', got %q", p.Type())
	}
}

func TestHTTP4Plugin_200OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	p := NewHTTP4Plugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, srv.URL, json.RawMessage(`{"method":"GET"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v", result.Status)
	}
}
