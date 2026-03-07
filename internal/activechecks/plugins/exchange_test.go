package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestExchangePlugin_Type(t *testing.T) {
	p := NewExchangePlugin()
	if p.Type() != "exchange" {
		t.Fatalf("expected 'exchange', got %q", p.Type())
	}
}

func TestExchangePlugin_DefaultConfig(t *testing.T) {
	p := NewExchangePlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
	var ec ExchangeConfig
	if err := json.Unmarshal(cfg, &ec); err != nil {
		t.Fatalf("default config is not valid JSON: %v", err)
	}
	if ec.TimeoutSeconds != 60 {
		t.Fatalf("expected timeout_seconds=60, got %d", ec.TimeoutSeconds)
	}
	if !ec.InsecureSkipVerify {
		t.Fatal("expected insecure_skip_verify=true by default")
	}
}

func TestExchangePlugin_ValidateEmpty(t *testing.T) {
	p := NewExchangePlugin()
	err := p.Validate(json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected validation error for empty config")
	}
}

func TestExchangePlugin_ValidateMissingUsername(t *testing.T) {
	p := NewExchangePlugin()
	err := p.Validate(json.RawMessage(`{"password":"pass"}`))
	if err == nil {
		t.Fatal("expected validation error for missing username")
	}
}

func TestExchangePlugin_ValidateMissingPassword(t *testing.T) {
	p := NewExchangePlugin()
	err := p.Validate(json.RawMessage(`{"username":"user"}`))
	if err == nil {
		t.Fatal("expected validation error for missing password")
	}
}

func TestExchangePlugin_ValidateOK(t *testing.T) {
	p := NewExchangePlugin()
	err := p.Validate(json.RawMessage(`{"username":"user@domain.com","password":"pass"}`))
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

// newOWAMock creates a mock OWA server that simulates Exchange authentication.
// It returns the test server and its host:port (without scheme).
func newOWAMock(t *testing.T, validUser, validPass string) *httptest.Server {
	t.Helper()
	const authCookieName = "cadata"

	mux := http.NewServeMux()

	// /owa/ — if authenticated, show webmail; otherwise redirect to login
	mux.HandleFunc("/owa/", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(authCookieName)
		if err == nil && cookie.Value == "authenticated" {
			w.WriteHeader(200)
			w.Write([]byte(`<html><body>Outlook Web App - Inbox</body></html>`))
			return
		}
		// Show login form
		w.WriteHeader(200)
		w.Write([]byte(`<html><body><form id="logonform" action="/owa/auth.owa"><input name="password"></form></body></html>`))
	})

	// /owa/auth/logon.aspx — login page
	mux.HandleFunc("/owa/auth/logon.aspx", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`<html><body>Login Page</body></html>`))
	})

	// /owa/auth.owa — authentication endpoint
	mux.HandleFunc("/owa/auth.owa", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		r.ParseForm()
		user := r.FormValue("username")
		pass := r.FormValue("password")
		if user == validUser && pass == validPass {
			http.SetCookie(w, &http.Cookie{
				Name:  authCookieName,
				Value: "authenticated",
				Path:  "/",
			})
			http.Redirect(w, r, "/owa/", http.StatusFound)
			return
		}
		// Auth failed — return login form again
		w.WriteHeader(200)
		w.Write([]byte(`<html><body><form id="logonform"><span>invalid user name or password</span></form></body></html>`))
	})

	return httptest.NewTLSServer(mux)
}

func TestExchangePlugin_AuthSuccess(t *testing.T) {
	srv := newOWAMock(t, "admin@test.com", "secret123")
	defer srv.Close()

	// Extract host:port from TLS server URL (https://127.0.0.1:PORT)
	host := strings.TrimPrefix(srv.URL, "https://")

	p := NewExchangePlugin()
	cfg := fmt.Sprintf(`{"username":"admin@test.com","password":"secret123","timeout_seconds":10,"insecure_skip_verify":true}`)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, host, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v (message: %s)", result.Status, result.Message)
	}
	if result.Details["Connected"] != true {
		t.Fatal("expected Connected=true")
	}
}

func TestExchangePlugin_AuthFailure(t *testing.T) {
	srv := newOWAMock(t, "admin@test.com", "secret123")
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "https://")

	p := NewExchangePlugin()
	cfg := `{"username":"admin@test.com","password":"wrong","timeout_seconds":10,"insecure_skip_verify":true}`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, host, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for bad credentials, got %v", result.Status)
	}
}

func TestExchangePlugin_ServerDown(t *testing.T) {
	p := NewExchangePlugin()
	cfg := `{"username":"user","password":"pass","timeout_seconds":2,"insecure_skip_verify":true}`

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, "127.0.0.1:1", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for unreachable server, got %v", result.Status)
	}
	if result.Details["Connected"] != false {
		t.Fatal("expected Connected=false")
	}
}

func TestExchangePlugin_Server500(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("Internal Server Error"))
	}))
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "https://")

	p := NewExchangePlugin()
	cfg := `{"username":"user","password":"pass","timeout_seconds":10,"insecure_skip_verify":true}`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, host, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for 500, got %v (message: %s)", result.Status, result.Message)
	}
}

func TestExchangePlugin_Server503InBody(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`<html><body>HTTP Error 503. The service is unavailable.</body></html>`))
	}))
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "https://")

	p := NewExchangePlugin()
	cfg := `{"username":"user","password":"pass","timeout_seconds":10,"insecure_skip_verify":true}`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	result, err := p.Execute(ctx, host, json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for 503 in body, got %v", result.Status)
	}
	if !strings.Contains(result.Message, "503") {
		t.Fatalf("expected message to mention 503, got %q", result.Message)
	}
}

func TestExchangePlugin_MissingCredentials(t *testing.T) {
	p := NewExchangePlugin()
	ctx := context.Background()

	_, err := p.Execute(ctx, "example.com", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("expected error for missing credentials")
	}
}

func TestExchange4Plugin_Type(t *testing.T) {
	p := NewExchange4Plugin()
	if p.Type() != "exchange4" {
		t.Fatalf("expected 'exchange4', got %q", p.Type())
	}
}

func TestExchange6Plugin_Type(t *testing.T) {
	p := NewExchange6Plugin()
	if p.Type() != "exchange6" {
		t.Fatalf("expected 'exchange6', got %q", p.Type())
	}
}

func TestExchangePlugin_NeedsOWAAuthentication(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		path       string
		body       string
		expected   bool
	}{
		{"401 status", 401, "", "", true},
		{"403 status", 403, "", "", true},
		{"440 status", 440, "", "", true},
		{"login path", 200, "/owa/auth/logon.aspx", "", true},
		{"logon form", 200, "/owa/", `<form id="logonform">`, true},
		{"password field", 200, "/owa/", `<input name="password">`, true},
		{"session expired", 200, "/owa/", "session has expired", true},
		{"normal OWA", 200, "/owa/", "Outlook Web App - Inbox", false},
		{"200 empty", 200, "/", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := needsOWAAuthentication(tt.statusCode, tt.path, strings.ToLower(tt.body))
			if got != tt.expected {
				t.Fatalf("needsOWAAuthentication(%d, %q, %q) = %v, want %v",
					tt.statusCode, tt.path, tt.body, got, tt.expected)
			}
		})
	}
}
